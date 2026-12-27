package player

import (
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/ui"
)

// frameRate is how many pictures a second the engine shows of a video at its
// own pace, 0 while it does not know.
func frameRate(v *ui.VideoPlayer) float64 {
	tracks := playerItem(v).Send(objc.RegisterName("tracks"))
	most := float32(0)
	for i := range objc.Send[uint](tracks, objc.RegisterName("count")) {
		track := tracks.Send(objc.RegisterName("objectAtIndex:"), i)
		most = max(most, objc.Send[float32](track, objc.RegisterName("currentVideoFrameRate")))
	}
	return float64(most)
}
