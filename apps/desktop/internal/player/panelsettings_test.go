package player

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The two preferences share one file, so saving either has to keep the other:
// a viewer who picks a view and then adjusts the comment layer must not lose
// the view, and the reverse.
func TestPlayerFileKeepsBothPreferences(t *testing.T) {
	path := filepath.Join(t.TempDir(), "player.json")
	panels := map[string]PanelChoice{"tmdb:42": {View: PanelGrouped, Sort: PanelByKind}}
	if err := savePlayerState(path, DefaultSettings(), panels, playerPrefs{}); err != nil {
		t.Fatalf("save panels: %v", err)
	}

	// The comment layer writes next, and the panels are still there after it.
	p := OpenPrefs(path)
	p.settings.Area, p.settings.Size = areaTop, 22
	p.save()
	p.Flush()
	loaded, kept, _, ok := loadPlayerState(path)
	if !ok {
		t.Fatal("the file does not read back")
	}
	if loaded.Area != areaTop || loaded.Size != 22 {
		t.Fatalf("danmaku settings = %+v, want the ones just written", loaded)
	}
	if got := kept["tmdb:42"]; got != (PanelChoice{View: PanelGrouped, Sort: PanelByKind}) {
		t.Fatalf("panels after a danmaku save = %+v, want the choice kept", kept)
	}
}

// The comment layer's field names stay at the top of the document, which is what
// an older build reads: the panel choices are one more key beside them.
func TestPlayerFileKeepsDanmakuFieldsAtTheTop(t *testing.T) {
	path := filepath.Join(t.TempDir(), "player.json")
	settings := DefaultSettings()
	settings.Area = areaBottom
	if err := savePlayerState(path, settings, map[string]PanelChoice{"a:1": {View: PanelList}}, playerPrefs{}); err != nil {
		t.Fatalf("save: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["Area"]; !ok {
		t.Fatalf("the comment layer's fields are not at the top: %s", data)
	}
	if _, ok := fields["panels"]; !ok {
		t.Fatalf("the panel choices are not in the document: %s", data)
	}
}

// A viewer who only ever sets a view writes a document that still reads as the
// default comment layer, and a document with no panels writes none.
func TestPlayerFileWritesAPanelOnlyDocument(t *testing.T) {
	path := filepath.Join(t.TempDir(), "player.json")
	if err := savePlayerState(path, DefaultSettings(), map[string]PanelChoice{"a:1": {View: PanelGrid}}, playerPrefs{}); err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, _, _, ok := loadPlayerState(path); !ok {
		t.Fatal("a panel-only document does not read as settings")
	}

	empty := filepath.Join(t.TempDir(), "player.json")
	if err := savePlayerState(empty, DefaultSettings(), nil, playerPrefs{}); err != nil {
		t.Fatalf("save: %v", err)
	}
	data, err := os.ReadFile(empty)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["panels"]; ok {
		t.Fatalf("an empty choice map is written out: %s", data)
	}
}

// A file that is missing, empty or damaged reads as the defaults, because a
// preference is never worth keeping a viewer from playing.
func TestLoadPlayerFileFallsBackToTheDefaults(t *testing.T) {
	for _, body := range []string{"", "{not json", `{"panels": "wrong shape"}`} {
		path := filepath.Join(t.TempDir(), "player.json")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		settings, panels, _, ok := loadPlayerState(path)
		if ok || panels != nil || settings != DefaultSettings() {
			t.Fatalf("%q read as %+v %+v ok=%v, want the defaults", body, settings, panels, ok)
		}
	}
	if _, panels, _, ok := loadPlayerState(filepath.Join(t.TempDir(), "missing.json")); ok || panels != nil {
		t.Fatalf("a missing file read as ok=%v %+v", ok, panels)
	}
}

// A choice written by a newer build falls back to the reading instead of to no
// list at all.
func TestPanelChoiceClampsToKnownValues(t *testing.T) {
	if got := (PanelChoice{View: 9, Sort: 9}).clamp(); got != (PanelChoice{}) {
		t.Fatalf("out of range choice = %+v, want the defaults", got)
	}
	known := PanelChoice{View: PanelGrouped, Sort: PanelByKind}
	if got := known.clamp(); got != known {
		t.Fatalf("known choice = %+v, want it kept", got)
	}
}

// Saving replaces the file whole, leaving no half-written copy behind.
func TestSavePlayerFileLeavesNoTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "player.json")
	if err := savePlayerState(path, DefaultSettings(), map[string]PanelChoice{"a:1": {View: PanelFilter}}, playerPrefs{}); err != nil {
		t.Fatalf("save: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "player.json" {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Fatalf("left %v beside the settings file", names)
	}
}

// A file from another build or another hand is fitted back into what the
// controls offer.
func TestPrefsFitWhatTheyRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "player.json")
	if err := os.WriteFile(path, []byte(`{"Size":200,"Lanes":40,"Speed":0.1,"Opacity":0,"prefs":{"volume":7}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p, want := OpenPrefs(path), DefaultSettings()
	if got := p.settings; got.Size != want.Size || got.Lanes != want.Lanes || got.Speed != want.Speed || got.Opacity != want.Opacity {
		t.Fatalf("read as %+v", got)
	}
	if p.volume != 1 || !p.danmaku || p.muted {
		t.Fatalf("sound and comments read as %v, %v, %v", p.volume, p.muted, p.danmaku)
	}
}

// Changes made while a write runs become one more write, and the last one wins.
func TestPrefsKeepTheLastChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "player.json")
	p := OpenPrefs(path)
	for i := range 200 {
		p.volume = float64(i) / 200
		p.save()
	}
	p.Flush()
	if got := OpenPrefs(path).volume; got != 199.0/200 {
		t.Fatalf("the file holds %v", got)
	}
}
