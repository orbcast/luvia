//go:build !linux && !darwin

package player

import (
	"image"
	"time"

	"github.com/egoist/mygo/ui"
)

func captureFrame(*ui.VideoPlayer, time.Duration) image.Image { return nil }
