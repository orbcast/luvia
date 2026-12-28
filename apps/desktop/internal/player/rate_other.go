//go:build !linux

package player

import "github.com/egoist/mygo/ui"

func setRateInstant(*ui.VideoPlayer, float64) bool { return false }
