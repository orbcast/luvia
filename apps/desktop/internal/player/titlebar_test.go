package player

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestStageTopOffsets(t *testing.T) {
	bar := ui.TitleBar{Height: 38, Left: 72, Right: 112, Bottom: 38}

	left, right, dragH := stageTopOffsets(bar, false, false)
	if left != 72 || right != 112 || dragH != 38 {
		t.Fatalf("panel hidden = (%v, %v, %v), want (72, 112, 38)", left, right, dragH)
	}

	left, right, dragH = stageTopOffsets(bar, true, false)
	if left != 72 || right != 0 || dragH != 38 {
		t.Fatalf("panel open = (%v, %v, %v), want (72, 0, 38)", left, right, dragH)
	}

	left, right, dragH = stageTopOffsets(bar, false, true)
	if left != 0 || right != 0 || dragH != 0 {
		t.Fatalf("fullscreen = (%v, %v, %v), want (0, 0, 0)", left, right, dragH)
	}

	left, right, dragH = stageTopOffsets(ui.TitleBar{}, false, false)
	if left != 0 || right != 0 || dragH != stageLineTop {
		t.Fatalf("zero titlebar = (%v, %v, %v), want (0, 0, %v)", left, right, dragH, stageLineTop)
	}
}
