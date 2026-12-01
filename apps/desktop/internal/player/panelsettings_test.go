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
	if err := savePlayerFile(path, DefaultSettings(), panels); err != nil {
		t.Fatalf("save panels: %v", err)
	}

	// The comment layer writes next, and the panels are still there after it.
	settings := DefaultSettings()
	settings.Area = areaTop
	settings.Size = 22
	if err := SaveDanmakuSettings(path, settings); err != nil {
		t.Fatalf("save danmaku: %v", err)
	}
	loaded, ok := LoadDanmakuSettings(path)
	if !ok {
		t.Fatal("the file written by the panel reader does not read back")
	}
	if loaded.Area != areaTop || loaded.Size != 22 {
		t.Fatalf("danmaku settings = %+v, want the ones just written", loaded)
	}
	_, kept, ok := loadPlayerFile(path)
	if !ok {
		t.Fatal("the file does not read back")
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
	if err := savePlayerFile(path, settings, map[string]PanelChoice{"a:1": {View: PanelList}}); err != nil {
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
	if err := savePlayerFile(path, DefaultSettings(), map[string]PanelChoice{"a:1": {View: PanelGrid}}); err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, ok := LoadDanmakuSettings(path); !ok {
		t.Fatal("a panel-only document does not read as settings")
	}

	empty := filepath.Join(t.TempDir(), "player.json")
	if err := savePlayerFile(empty, DefaultSettings(), nil); err != nil {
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
		settings, panels, ok := loadPlayerFile(path)
		if ok || panels != nil || settings != DefaultSettings() {
			t.Fatalf("%q read as %+v %+v ok=%v, want the defaults", body, settings, panels, ok)
		}
	}
	if _, panels, ok := loadPlayerFile(filepath.Join(t.TempDir(), "missing.json")); ok || panels != nil {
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
	if err := savePlayerFile(path, DefaultSettings(), map[string]PanelChoice{"a:1": {View: PanelFilter}}); err != nil {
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
