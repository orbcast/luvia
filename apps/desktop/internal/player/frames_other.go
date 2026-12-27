//go:build !darwin

package player

import "github.com/egoist/mygo/ui"

// frameRate is not told: the engines here free their own pictures.
func frameRate(*ui.VideoPlayer) float64 { return 0 }
