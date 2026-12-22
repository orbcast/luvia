//go:build prodseed

package tests

import (
	"testing"

	"luvia/apps/desktop/internal/preferences"
)

func TestProdSeedRefusesMissingSalt(t *testing.T) {
	if got := preferences.SeedSalt(); len(got) != 0 {
		t.Fatalf("prodseed without -X releaseSeedSalt returned %d-byte salt, want empty", len(got))
	}
}
