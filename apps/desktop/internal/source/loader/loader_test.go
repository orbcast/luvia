package loader

import (
	"os"
	"path/filepath"
	"testing"

	"luvia/apps/desktop/internal/source/engine"
)

func TestSetDefaultReturnsMarkedRule(t *testing.T) {
	dir := t.TempDir()
	writeRule := func(id string, extra string) {
		t.Helper()
		sub := filepath.Join(dir, id)
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		body := `{"schemaVersion":1,"id":"` + id + `","name":"` + id + `"` + extra + `,"baseURL":"https://` + id + `.test","home":{"steps":[{"op":"request","as":"r","path":"/h"}],"output":{"from":"r.s[*]","fields":{"id":"id","title":"title"},"cards":{"from":"c[*]","fields":{"id":"id","title":"title"}}}}}`
		if err := os.WriteFile(filepath.Join(sub, RuleFile), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeRule("alpha", "")
	writeRule("beta", "")
	set, err := Load(dir, engine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if diags := set.Diagnostics(); len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	if got, ok := set.Default(); ok || got != nil {
		t.Fatalf("Default() = (%v, %v), want (nil, false)", got, ok)
	}

	writeRule("gamma", `,"default":true`)
	set, err = Load(dir, engine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if diags := set.Diagnostics(); len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	got, ok := set.Default()
	if !ok || got.ID() != "gamma" {
		t.Fatalf("Default() = (%v, %v), want gamma", got, ok)
	}
}
