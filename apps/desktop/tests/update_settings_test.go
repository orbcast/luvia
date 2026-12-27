package tests

import (
	"testing"

	"github.com/egoist/mygo"

	"luvia/apps/desktop/internal/settings"
	"luvia/apps/desktop/locales"
)

// updateDeps is the settings page over a fixed update state, with the theme
// and language kept out of the test's way.
func updateDeps(version string) (settings.Deps, *updateState) {
	state := &updateState{version: version, checks: true}
	return settings.Deps{
		Theme:              func() mygo.ThemeSource { return mygo.ThemeSystem },
		SetTheme:           func(mygo.ThemeSource) {},
		Locale:             func() string { return "en" },
		SetLocale:          func(string) {},
		Version:            func() string { return state.version },
		AutomaticChecks:    func() bool { return state.checks },
		SetAutomaticChecks: func(on bool) { state.checks, state.writes = on, state.writes+1 },
		AvailableVersion:   func() string { return state.available },
	}, state
}

type updateState struct {
	version   string
	available string
	checks    bool
	writes    int
}

// TestSettingsShowsTheVersionInForce keeps the page honest about what the
// reader is running: the running version, and the newer one once a check
// found it.
func TestSettingsShowsTheVersionInForce(t *testing.T) {
	deps, state := updateDeps("0.2.0")
	page, tt := settingsPage(t, deps, 900, 800)
	tt.Frame()
	m := locales.In("en")
	if !tt.HasText(m.UpdateVersion("0.2.0")) {
		t.Fatalf("the running version is not shown: %v", tt.Texts())
	}
	if !tt.HasText(m.AutomaticChecks()) {
		t.Fatal("the automatic-check switch is missing")
	}

	// A check that found a newer version replaces the row's text, so the
	// page says what is available without opening the update window.
	state.available = "0.3.0"
	page.Refresh()
	tt.Frame()
	if !tt.HasText(m.UpdateAvailable("0.3.0")) {
		t.Fatalf("an available version is not shown: %v", tt.Texts())
	}
}

// TestSettingsLeavesTheUpdateGroupOutOfBuildsThatCannotUpdate keeps a
// development build from offering a switch that does nothing: the group is
// drawn only when the build can update itself.
func TestSettingsLeavesTheUpdateGroupOutOfBuildsThatCannotUpdate(t *testing.T) {
	deps, _ := updateDeps("0.2.0")
	deps.Version = nil
	deps.AutomaticChecks = nil
	deps.SetAutomaticChecks = nil
	deps.AvailableVersion = nil
	_, tt := settingsPage(t, deps, 900, 800)
	tt.Frame()
	if tt.HasText(locales.In("en").AutomaticChecks()) {
		t.Fatal("a build without updates offered the automatic-check switch")
	}
}

// TestSettingsSwitchIsWrittenBackOnlyWhenItChanges guards the preference
// file: a redraw must not rewrite the stored answer, only a flip may.
func TestSettingsSwitchIsWrittenBackOnlyWhenItChanges(t *testing.T) {
	deps, state := updateDeps("0.2.0")
	_, tt := settingsPage(t, deps, 900, 800)
	tt.Frame()
	tt.Frame()
	if state.writes != 0 {
		t.Fatalf("drawing the page wrote the preference %d times", state.writes)
	}
	// The switch names itself, so it is one target among the page's texts.
	if err := tt.Click(locales.In("en").AutomaticChecksSwitch()); err != nil {
		t.Fatalf("the switch could not be clicked: %v", err)
	}
	tt.Frame()
	if state.checks {
		t.Fatal("clicking the switch did not turn automatic checks off")
	}
	if state.writes != 1 {
		t.Fatalf("the flip was written %d times, want 1", state.writes)
	}
}

// TestSettingsHidesBlankVersionRow keeps non-packaged builds from rendering a
// trailing blank label while still showing an available update.
func TestSettingsHidesBlankVersionRow(t *testing.T) {
	deps, state := updateDeps("")
	page, tt := settingsPage(t, deps, 900, 800)
	tt.Frame()
	m := locales.In("en")
	if tt.HasText(m.UpdateVersion("")) {
		t.Fatalf("blank version row should be hidden: %v", tt.Texts())
	}
	if !tt.HasText(m.AutomaticChecks()) {
		t.Fatal("the automatic-check switch should remain visible")
	}
	state.available = "0.3.0"
	page.Refresh()
	tt.Frame()
	if !tt.HasText(m.UpdateAvailable("0.3.0")) {
		t.Fatalf("an available version should still be shown: %v", tt.Texts())
	}
}
