package player

import (
	"time"
	"unsafe"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/ui"
)

// cmTimeRange mirrors CoreMedia's CMTimeRange layout (48 bytes).
type cmTimeRange struct {
	Start    cmTime
	Duration cmTime
}

func (t cmTime) duration() (time.Duration, bool) {
	// kCMTimeFlags_Valid = 1, kCMTimeFlags_HasBeenRounded = 2,
	// PositiveInfinity = 4, NegativeInfinity = 8, Indefinite = 16.
	if t.Flags&1 == 0 || t.Flags&(4|8|16) != 0 || t.Timescale <= 0 {
		return 0, false
	}
	secs := float64(t.Value) / float64(t.Timescale)
	return time.Duration(secs * float64(time.Second)), true
}

// limitBuffer has AVPlayer hold no more than ahead of the video in memory. Left
// to itself it takes all a proxy on this machine gives it, as fast as that
// comes, though the cache keeps the same bytes on disk.
func limitBuffer(v *ui.VideoPlayer, ahead time.Duration) {
	if item := playerItem(v); item != 0 {
		item.Send(objc.RegisterName("setPreferredForwardBufferDuration:"), ahead.Seconds())
	}
}

// bufferedSpans reads AVPlayerItem.loadedTimeRanges into normalized [0, 1] spans.
func bufferedSpans(v *ui.VideoPlayer, total time.Duration) []bufferSpan {
	if v == nil || total <= 0 {
		return nil
	}
	item := playerItem(v)
	if item == 0 {
		return nil
	}
	arr := item.Send(objc.RegisterName("loadedTimeRanges"))
	if arr == 0 {
		return nil
	}
	count := objc.Send[uint](arr, objc.RegisterName("count"))
	if count == 0 {
		return nil
	}
	atSel := objc.RegisterName("objectAtIndex:")
	getValSel := objc.RegisterName("getValue:size:")
	ranges := make([][2]time.Duration, 0, count)
	for i := range count {
		val := arr.Send(atSel, i)
		if val == 0 {
			continue
		}
		var tr cmTimeRange
		val.Send(getValSel, uintptr(unsafe.Pointer(&tr)), unsafe.Sizeof(tr))
		start, okS := tr.Start.duration()
		dur, okD := tr.Duration.duration()
		if !okS || !okD || dur <= 0 {
			continue
		}
		ranges = append(ranges, [2]time.Duration{start, start + dur})
	}
	return spansFromTimes(ranges, total)
}

// playerItem is the AVPlayerItem v plays, 0 for none.
func playerItem(v *ui.VideoPlayer) objc.ID {
	player := objc.ID(v.NativePlayer())
	if player == 0 {
		return 0
	}
	return player.Send(objc.RegisterName("currentItem"))
}
