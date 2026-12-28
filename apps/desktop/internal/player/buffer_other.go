//go:build !darwin && !linux

package player

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// limitBuffer leaves buffering to the engine.
func limitBuffer(*ui.VideoPlayer, time.Duration) {}

// bufferedSpans returns nil when the platform media framework has no wired
// buffer range reader.
func bufferedSpans(*ui.VideoPlayer, time.Duration) []bufferSpan { return nil }
