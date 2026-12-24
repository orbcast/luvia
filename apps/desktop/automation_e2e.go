//go:build e2e

package main

import (
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/plugins/automation"
)

// Test builds keep the user's data and cache out of it, and may play a video
// served by the machine they run on.
func init() {
	if path := os.Getenv("LUVIA_E2E_DATA_DIR"); path != "" {
		mygo.App.SetPath(mygo.PathUserData, path)
		mygo.App.SetPath(mygo.PathCache, filepath.Join(path, "cache"))
		videoOptions.AllowPrivate = true
	}
}
