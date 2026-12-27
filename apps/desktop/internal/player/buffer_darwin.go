package player

import (
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/ui"
)

// limitBuffer has AVPlayer hold no more than ahead of the video in memory. Left
// to itself it takes all a proxy on this machine gives it, as fast as that
// comes, though the cache keeps the same bytes on disk.
func limitBuffer(v *ui.VideoPlayer, ahead time.Duration) {
	if item := playerItem(v); item != 0 {
		item.Send(objc.RegisterName("setPreferredForwardBufferDuration:"), ahead.Seconds())
	}
}

// playerItem is the AVPlayerItem v plays, 0 for none.
func playerItem(v *ui.VideoPlayer) objc.ID {
	player := objc.ID(v.NativePlayer())
	if player == 0 {
		return 0
	}
	return player.Send(objc.RegisterName("currentItem"))
}
