//go:build !darwin

package player

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// seekNear leaves seeking to the engine.
func seekNear(*ui.VideoPlayer, time.Duration) bool { return false }
