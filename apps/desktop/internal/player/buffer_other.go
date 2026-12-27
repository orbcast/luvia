//go:build !darwin

package player

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// limitBuffer leaves buffering to the engine.
func limitBuffer(*ui.VideoPlayer, time.Duration) {}
