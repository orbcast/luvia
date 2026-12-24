package player

import (
	"sync"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/ui"
)

// cmTime is a CMTime.
type cmTime struct {
	Value     int64
	Timescale int32
	Flags     uint32
	Epoch     int64
}

func cmTimeOf(d time.Duration) cmTime {
	return cmTime{Value: int64(d), Timescale: int32(time.Second), Flags: 1}
}

// seekSlack is how far past the place asked for a picture may land. Asked for
// the very place, AVPlayer loads a stream from two or three segments before it;
// with room for one frame it loads the one the place is in.
const seekSlack = 20 * time.Millisecond

var sendSeek = sync.OnceValue(func() (send func(objc.ID, objc.SEL, cmTime, cmTime, cmTime)) {
	lib, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		return nil
	}
	address, err := purego.Dlsym(lib, "objc_msgSend")
	if err != nil {
		return nil
	}
	purego.RegisterFunc(&send, address)
	return send
})

// seekNear sends a playing picture to at, landing within seekSlack. It reports
// false when that is left to the engine: MyGo shows the picture of a paused one
// only after a seek of its own.
func seekNear(v *ui.VideoPlayer, at time.Duration) bool {
	player := objc.ID(v.NativePlayer())
	if player == 0 || !v.Playing() || !ui.Untrack(v.Ready) || ui.Untrack(v.Ended) || sendSeek() == nil {
		return false
	}
	sendSeek()(player, objc.RegisterName("seekToTime:toleranceBefore:toleranceAfter:"), cmTimeOf(at), cmTimeOf(0), cmTimeOf(seekSlack))
	return true
}
