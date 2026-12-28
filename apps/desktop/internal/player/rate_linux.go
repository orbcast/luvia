//go:build linux

package player

import (
	"sync"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo/ui"
)

const (
	gstSeekFlagInstantRateChange int32 = 1 << 10
	gstSeekTypeNone              int32 = 0
)

var gstRate = sync.OnceValue(func() func(el uintptr, rate float64, format, flags, startType int32, start int64, stopType int32, stop int64) bool {
	lib, err := purego.Dlopen("libgstreamer-1.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil
	}
	var seek func(el uintptr, rate float64, format, flags, startType int32, start int64, stopType int32, stop int64) bool
	purego.RegisterLibFunc(&seek, lib, "gst_element_seek")
	return seek
})

// setRateInstant changes playback speed on a playing GStreamer pipeline without
// pausing, flushing, or re-decoding from the previous keyframe. It returns
// false when the engine is not ready or playing so the caller falls back to
// VideoPlayer.SetRate.
func setRateInstant(v *ui.VideoPlayer, r float64) bool {
	if v == nil || r <= 0 || !v.Playing() || !ui.Untrack(v.Ready) || ui.Untrack(v.Ended) {
		return false
	}
	elem := v.NativePlayer()
	if elem == 0 {
		return false
	}
	seek := gstRate()
	if seek == nil {
		return false
	}
	return seek(elem, r, gstFormatTime, gstSeekFlagInstantRateChange, gstSeekTypeNone, -1, gstSeekTypeNone, -1)
}
