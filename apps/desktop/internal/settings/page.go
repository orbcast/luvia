// Package settings is the Settings destination: one quiet column, names on the
// left and values on the right. It owns no preference; it reads and changes them
// through its Deps.
package settings

import (
	"maps"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/appshell"
	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/page"
	"luvia/apps/desktop/internal/room"
	"luvia/apps/desktop/internal/shape"
	"luvia/apps/desktop/locales"
)

// Deps are the preferences the page shows. The source, key and update parts are
// left out of the page where their functions are nil.
type Deps struct {
	Room      func() *room.Room
	Theme     func() mygo.ThemeSource
	SetTheme  func(mygo.ThemeSource)
	Locale    func() string
	SetLocale func(string)

	Sources   func() []string
	Source    func() string
	SetSource func(string)

	// SecretNames are the variables the rules ask for by name, Secrets the
	// values kept for them, and HasEnv whether the environment has one.
	SecretNames func() []string
	Secrets     func() map[string]string
	SetSecrets  func(map[string]string)
	HasEnv      func(string) bool

	Version            func() string
	AvailableVersion   func() string
	AutomaticChecks    func() bool
	SetAutomaticChecks func(bool)
}

// Page is the page's state.
type Page struct {
	deps   Deps
	scroll *ui.ScrollState
	// changed counts the preferences set from outside, as by the menu.
	changed *ui.Signal[int]
}

// New prepares the page.
func New(deps Deps) *Page {
	return &Page{deps: deps, scroll: ui.NewScrollState(), changed: ui.NewSignal(0)}
}

// Refresh reads the preferences again, after another place changed them.
func (p *Page) Refresh() { p.changed.Set(p.changed.Peek() + 1) }

// follow is a preference as it is now, read again after every change.
func follow[T any](p *Page, read func() T) func() T {
	return func() T {
		p.changed.Get()
		return read()
	}
}

// set changes a preference and has the page show it.
func set[T any](p *Page, change func(T)) func(T) {
	return func(v T) {
		change(v)
		p.Refresh()
	}
}

const columnWidth = 640

// View shows the page.
func (p *Page) View() {
	m, size := page.Messages(), ui.Current().Size()
	page.Screen(p.deps.Room(), p.scroll, nil, func() {
		ui.Column().Style(s.NoShrink(true), s.AlignSelf(s.Center), s.PaddingTop(design.PageTop), s.PaddingBottom(design.PageFoot),
			s.Width(func() float32 {
				w := size.Get().Width
				return min(columnWidth, w-2*design.PageGutter(w))
			})).Children(func() {
			ui.Text(func() string { return m().Settings() }).Role(ui.RoleHeading).Level(1).
				Style(design.Title(36, 48.4, design.Bold), s.MarginBottom(2), s.TextColor(design.Ink))
			p.looks(m)
			p.sources(m)
			if p.deps.AutomaticChecks != nil {
				p.updates(m)
			}
		})
	})
}

func (p *Page) looks(m func() locales.Messages) {
	c := ui.Current()
	group(func() string { return m().AppearanceAndLanguage() }, func() {
		row(func() string { return m().Appearance() }, func() {
			menu(func() string { return m().Appearance() }, follow(p, p.deps.Theme), set(p, p.deps.SetTheme),
				func() []controls.Option[mygo.ThemeSource] {
					return []controls.Option[mygo.ThemeSource]{{Value: mygo.ThemeSystem, Label: m().FollowSystem()},
						{Value: mygo.ThemeLight, Label: m().Light()}, {Value: mygo.ThemeDark, Label: m().Dark()}}
				})
		})
		row(func() string { return m().Language() }, func() {
			menu(func() string { return m().Language() }, follow(p, func() string {
				chosen := p.deps.Locale()
				if chosen == "" {
					chosen = c.Locale()
				}
				for _, tag := range appshell.LocaleTags() {
					if strings.HasPrefix(chosen, tag) {
						return tag
					}
				}
				return appshell.LocaleTags()[0]
			}), set(p, p.deps.SetLocale), func() []controls.Option[string] {
				var out []controls.Option[string]
				for _, tag := range appshell.LocaleTags() {
					out = append(out, controls.Option[string]{Value: tag, Label: appshell.LocaleName(m(), tag)})
				}
				return out
			})
		})
	})
}

// sources are the keys the rules ask for and the source in force. A choice of
// one source is no choice, so it is left out.
func (p *Page) sources(m func() locales.Messages) {
	var ids []string
	if p.deps.Sources != nil {
		ids = p.deps.Sources()
	}
	names := p.asked()
	if len(ids) < 2 && len(names) == 0 {
		return
	}
	title := func() string {
		if len(names) == 0 {
			return m().DataSource()
		}
		return m().DataSourceAndKeys()
	}
	body := func() {
		if len(names) > 0 {
			p.keys(m, names)
		}
		if len(ids) < 2 {
			return
		}
		row(func() string { return m().DataSource() }, func() {
			menu(func() string { return m().DataSource() }, follow(p, p.deps.Source), set(p, p.deps.SetSource),
				func() []controls.Option[string] {
					var out []controls.Option[string]
					for _, id := range ids {
						out = append(out, controls.Option[string]{Value: id, Label: id})
					}
					return out
				})
		})
	}
	if len(names) == 0 {
		// Avoid repeating the row label as a redundant heading when there is only
		// the data source picker.
		ui.Column().Role(ui.RoleGroup).Label(title).Style(s.MarginTop(40)).Children(body)
		return
	}
	group(title, body)
}

// asked are the keys to show: those the environment does not already have, and
// those kept here whatever it has.
func (p *Page) asked() []string {
	if p.deps.SecretNames == nil || p.deps.Secrets == nil {
		return nil
	}
	kept, out := p.deps.Secrets(), []string(nil)
	for _, name := range p.deps.SecretNames() {
		if strings.TrimSpace(kept[name]) != "" || p.deps.HasEnv == nil || !p.deps.HasEnv(name) {
			out = append(out, name)
		}
	}
	return out
}

func (p *Page) keys(m func() locales.Messages, names []string) {
	ui.Column().Style(s.PaddingTop(14), s.PaddingBottom(4)).Children(func() {
		ui.Text(func() string { return m().AccessKeys() }).Style(design.Body(16, 24, design.Medium), s.TextColor(design.Ink))
		ui.Text(func() string { return m().AccessKeyHint() }).
			Style(design.Body(14, 21, design.Regular), s.TextColor(design.Ink.Alpha(0.65)), s.MarginTop(4))
	})
	kept := map[string]string{}
	for _, name := range names {
		kept[name] = p.deps.Secrets()[name]
	}
	typed := map[string]*ui.Signal[string]{}
	// A key is kept once its field is left, and all of them together.
	commit := func() {
		now := map[string]string{}
		for name, v := range typed {
			now[name] = strings.TrimSpace(v.Peek())
		}
		if maps.Equal(now, kept) || p.deps.SetSecrets == nil {
			return
		}
		kept = now
		out := maps.Clone(now)
		maps.DeleteFunc(out, func(_, v string) bool { return v == "" })
		p.deps.SetSecrets(out)
	}
	for _, name := range names {
		v := ui.NewSignal(kept[name])
		typed[name] = v
		line(func() {
			ui.Text(name).Style(design.Body(15, 22.5, design.Regular), s.TextColor(design.Ink.Alpha(0.8)), s.SingleLine(true))
			over, focused := ui.NewSignal(false), ui.NewSignal(false)
			// The surface is a box of its own: drawing on a field takes the
			// place of its text.
			box := ui.Box().OnHover(over.Set).Style(s.Width(240), s.Height(40), s.NoShrink(true))
			shape.Paint(box, shape.Round(12), shape.NewTone(func() s.Color {
				if over.Get() || focused.Get() {
					return design.VeilStrong
				}
				return design.Veil
			}, design.Fade(design.Quick)))
			box.Children(func() {
				field := ui.TextInputBase(v).Password(true)
				field.OnSubmit(commit)
				field.Label(name).Placeholder(func() string { return m().AccessKeyMissing() }).FocusRing(false).
					OnFocus(func(on bool) {
						focused.Set(on)
						if !on {
							commit()
						}
					}).Style(controls.Fill, s.PaddingX(16), design.Body(15, 22.5, design.Regular),
					s.TextColor(design.Ink), s.CaretColor(design.Ink), s.PlaceholderColor(design.Ink.Alpha(0.6)))
			})
		})
	}
	ui.OnCleanup(commit)
}

func (p *Page) updates(m func() locales.Messages) {
	group(func() string { return m().UpdateSettings() }, func() {
		if p.deps.Version != nil {
			versionText := func() string {
				p.changed.Get()
				if p.deps.AvailableVersion != nil {
					if newer := p.deps.AvailableVersion(); newer != "" {
						return m().UpdateAvailable(newer)
					}
				}
				if v := p.deps.Version(); v != "" {
					return m().UpdateVersion(v)
				}
				return ""
			}
			ui.Show(func() bool { return versionText() != "" }, func() {
				ui.Row().Style(s.Height(56), s.Align(s.Center)).Children(func() {
					ui.Text(versionText).Style(design.Body(16, 24, design.Regular), design.Digits, s.TextColor(design.Ink.Alpha(0.75)))
				})
			})
		}
		row(func() string { return m().AutomaticChecks() }, func() {
			on := ui.NewSignal(p.deps.AutomaticChecks())
			ui.Watch(follow(p, p.deps.AutomaticChecks), func(v, _ bool) { on.Set(v) })
			controls.Switch(on, func() string { return m().AutomaticChecksSwitch() }, p.deps.SetAutomaticChecks)
		})
	})
}

func group(name func() string, rows func()) {
	ui.Column().Role(ui.RoleGroup).Label(name).Style(s.MarginTop(40)).Children(func() {
		ui.Text(name).Role(ui.RoleHeading).Level(2).Style(design.Body(14, 21, design.Medium), s.TextColor(design.Ink.Alpha(0.6)))
		rows()
	})
}

func line(content func()) {
	ui.Row().Style(s.Height(56), s.Gap(16), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(content)
}

func row(name func() string, value func()) {
	line(func() {
		ui.Text(name).Style(design.Body(16, 24, design.Medium), s.TextColor(design.Ink))
		value()
	})
}

// menu is a word menu pulled out by its own padding, so its arrow ends on the
// column's edge.
func menu[T comparable](name func() string, value func() T, choose func(T), options func() []controls.Option[T]) {
	controls.WordMenu[T]{Label: name, Value: value, Choose: choose, Options: options}.View().Style(s.MarginRight(-14))
}
