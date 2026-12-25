package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/appshell"
	"luvia/apps/desktop/internal/appwindow"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/playintro"
	"luvia/apps/desktop/internal/preferences"
	"luvia/apps/desktop/internal/settings"
	"luvia/apps/desktop/internal/titlebar"
	"luvia/apps/desktop/locales"
)

func main() {
	configureLinuxVulkanSync()
	// Updates are signed by `mygo build` and verified with the public key in
	// mygo.json, so a release downloaded from anywhere else cannot be
	// installed.
	mygo.Use(updater.Plugin)
	var opened *application
	mygo.App.WhenReady(func() { opened = open() })
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
	if opened != nil {
		opened.close()
	}
}

// application is the running app: its local state, the window's shell, and the
// pages of the source in force.
type application struct {
	profile  profile
	userData string
	shell    *appshell.Shell
	window   *appwindow.Main
	player   *playerWindow
	intro    *playintro.Controller
	settings *settings.Page
	pages    *pageSet
	// buttons are the window buttons the app draws itself in the player.
	buttons mygo.WindowButtons
}

// path is a file of the user's data.
func (a *application) path(name string) string { return filepath.Join(a.userData, name) }

// open builds the app and its first window.
func open() *application {
	userData, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		log.Fatal(err)
	}
	cache, err := mygo.App.Path(mygo.PathCache)
	if err != nil {
		log.Fatal(err)
	}
	if err := design.RegisterFonts(); err != nil {
		log.Printf("fonts: %v", err)
	}
	a := &application{userData: userData, intro: playintro.New(), buttons: drawnButtons()}
	preferences.RestoreTheme(a.path("theme.json"), mygo.Theme.SetSource)
	// The app is made for Simplified Chinese readers, but MyGo falls back on
	// the language the catalogs are written in, English, whenever the system
	// speaks none of the app's languages. Choosing the language here, before
	// the window is built, keeps that fallback from ever showing, and MyGo
	// keeps the choice for the next launch.
	if chosen := preferences.LoadLocale(a.path("locale.json")); chosen != "" {
		mygo.App.SetLocale(chosen)
	} else if mygo.App.Locale() == "en" {
		mygo.App.SetLocale(appshell.DefaultLocale)
	}
	a.profile = openProfile(userData, cache, preferences.LoadSource(a.path("source.json")))
	a.shell = appshell.New(a.profile.images)
	a.window = appwindow.New(a.newWindow)
	a.player = newPlayerWindow(a.openPlayerWindow)
	actions := a.menuActions()
	a.settings = settings.New(a.settingsDeps(actions))
	a.useSource(sourceID(a.profile.source))

	rebuildMenu := func() { mygo.App.SetMenu(a.shell.Menu(locales.In(mygo.App.Locale()), actions)) }
	a.shell.SetOnSearch(func() { a.pages.search.RequestFocus() })
	a.shell.SetOnNavigate(func(appshell.Page) {
		a.shell.SyncMenu(mygo.App.Menu())
		a.window.Refresh()
		// The menu and its keys also work from the player's window, which the
		// destination would open behind.
		if a.player.Current() != nil {
			a.window.Open()
		}
	})
	rebuildMenu()
	mygo.App.OnLocaleChanged(func(string) { rebuildMenu() })
	if runtime.GOOS == "darwin" {
		mygo.App.OnWindowAllClosed(func() {})
	}
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.window.SetClosing(true)
		a.intro.Stop()
	})
	mygo.App.OnQuitCanceled(func() { a.window.SetClosing(false) })
	mygo.App.OnActivate(func(visible bool) {
		if !visible {
			a.window.Open()
		}
	})
	a.window.Open()
	return a
}

// newWindow opens the main window. macOS keeps its own traffic lights over the
// page; elsewhere the shell draws the buttons the desktop's title bars have, at
// the ends it has them, and none where it asks for none, as under a tiling
// compositor.
func (a *application) newWindow() appwindow.Window {
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: "Luvia", Width: design.WindowWidth, Height: design.WindowHeight,
		MinWidth: design.MinWidth, MinHeight: design.MinHeight,
		StateKey: "main", TitleBarStyle: mygo.TitleBarHidden, HideWindowButtons: !titlebar.Native(runtime.GOOS),
		TrafficLightPosition: &mygo.Point{X: titlebar.LightsX, Y: titlebar.LightsY},
		Content:              ui.View(a.shell.View),
	})
	// Set the window and its button layout before NativeHandle() can flush the
	// queued mount and run Shell.View().
	a.shell.SetWindow(w, drawnButtons())
	titlebar.GrowLights(w.NativeHandle())
	w.OnLeaveFullScreen(func() { titlebar.GrowLights(w.NativeHandle()) })
	return w
}

func (a *application) menuActions() appshell.MenuActions {
	return appshell.MenuActions{
		Theme: mygo.Theme.Source,
		SetTheme: func(source mygo.ThemeSource) {
			preferences.ChangeTheme(a.path("theme.json"), source, mygo.Theme.SetSource)
			a.settings.Refresh()
		},
		Locale: mygo.App.ChosenLocale,
		SetLocale: func(tag string) {
			mygo.App.SetLocale(tag)
			if err := preferences.SaveLocale(a.path("locale.json"), tag); err != nil {
				log.Printf("locale preference: %v", err)
			}
			a.settings.Refresh()
		},
	}
}

func (a *application) settingsDeps(actions appshell.MenuActions) settings.Deps {
	return settings.Deps{
		Room:  a.shell.Room,
		Theme: actions.Theme, SetTheme: actions.SetTheme,
		Locale: actions.Locale, SetLocale: actions.SetLocale,
		Sources: func() []string { return sourceIDs(a.profile.rules) },
		Source:  func() string { return sourceID(a.profile.source) },
		SetSource: func(id string) {
			if sourceID(a.profile.source) == id {
				return
			}
			a.useSource(id)
			if err := preferences.SaveSource(a.path("source.json"), id); err != nil {
				log.Printf("source preference: %v", err)
			}
		},
		// The update window is the plugin's; the page shows its state and the
		// switch of the background checks. A build that cannot update itself
		// reports none of this, and the page leaves the group out.
		Version:            func() string { return mygo.App.Version() },
		AutomaticChecks:    updater.AutomaticChecks,
		SetAutomaticChecks: updater.SetAutomaticChecks,
		AvailableVersion:   updater.AvailableVersion,
		SecretNames:        func() []string { return a.profile.secretNames },
		Secrets:            func() map[string]string { return preferences.LoadSecrets(a.userData) },
		HasEnv:             func(name string) bool { return strings.TrimSpace(os.Getenv(name)) != "" },
		SetSecrets: func(values map[string]string) {
			if err := preferences.SaveSecrets(a.userData, values); err != nil {
				log.Printf("secrets: %v", err)
				return
			}
			preferences.ApplyAllowedSecrets(values, a.profile.secretNames)
			// A newly supplied secret is what a failed request needed, so the
			// pages are built again rather than left on the error.
			a.useSource(sourceID(a.profile.source))
		},
	}
}

// useSource builds every page that reads a source over the one of this id.
func (a *application) useSource(id string) {
	a.pages.close()
	a.profile = chooseSource(a.profile, id)
	a.pages = newPageSet(a)
	a.shell.SetContent(a.pages.content())
}

// close leaves nothing unwritten.
func (a *application) close() {
	a.pages.close()
	a.profile.prefs.Flush()
	a.profile.shelf.Close()
	if a.profile.video != nil {
		_ = a.profile.video.Close()
	}
}
