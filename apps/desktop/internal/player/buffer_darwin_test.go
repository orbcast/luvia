package player

import (
	"testing"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/ui/video"
)

func TestTheSystemsPlayerIsToldHowFarToBuffer(t *testing.T) {
	v, err := video.OpenURL("http://127.0.0.1:1/none.m3u8")
	if err != nil {
		t.Skipf("no system player: %v", err)
	}
	defer v.Close()
	limitBuffer(v, playerAhead)
	got := objc.Send[float64](playerItem(v), objc.RegisterName("preferredForwardBufferDuration"))
	if got != playerAhead.Seconds() {
		t.Fatalf("the player buffers %v seconds, want %v", got, playerAhead.Seconds())
	}
}

func TestAPictureDecodedHereHasNoSystemBuffer(t *testing.T) {
	v := clip(t, 32, 18)
	limitBuffer(v, playerAhead)
	if playerItem(v) != 0 || frameRate(v) != 0 {
		t.Fatal("a decoder's video has no player of the system's")
	}
}
