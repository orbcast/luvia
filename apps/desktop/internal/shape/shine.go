package shape

import (
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
)

// shineOverlay returns the translucent white overlay used to lift a picture's
// brightness above one without linking MyGo's runtime shader compiler.
func shineOverlay(k float32) float32 {
	if k <= 1.001 {
		return 0
	}
	return min(k-1, 1)
}

// Shine makes what is under r, inside o, brighter when k exceeds one.
func Shine(p *ui.Painter, o Outline, r ui.Rect, k float32) {
	a := shineOverlay(k)
	if a == 0 {
		return
	}
	Fill(p, o, r, design.Shine.Alpha(a))
}

// ShineCard makes what is under a rounded card brighter using Rounded's four
// tiny corner masks, avoiding both a full-card path mask and a shader pass.
func ShineCard(p *ui.Painter, r ui.Rect, radius, k float32) {
	a := shineOverlay(k)
	if a == 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	r = Whole(p, r)
	c := design.Shine.Alpha(a)
	Rounded(p, r, radius, func() { p.Fill(r, c, 0) })
}
