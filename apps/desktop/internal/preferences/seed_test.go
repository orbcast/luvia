package preferences

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenPayloadRejectsForeignSalt(t *testing.T) {
	salt := SeedSalt()
	if len(salt) == 0 {
		t.Fatal("expected build salt")
	}
	path := filepath.Join(t.TempDir(), "kanju.seed")
	if err := WriteSeedFile(path, map[string]string{"KANJU_SECRET": "value"}, salt); err != nil {
		t.Fatalf("write seed: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read seed: %v", err)
	}
	other := append([]byte(nil), salt...)
	other[0] ^= 0xFF
	if _, err := openPayload(data, other); err == nil {
		t.Fatal("a seed sealed under another salt opened")
	}
}
