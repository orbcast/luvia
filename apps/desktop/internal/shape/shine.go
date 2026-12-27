package shape

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// shine multiplies what was painted under it, as CSS's brightness() does above
// one, which no color laid over a picture can.
var shine = shader.MustCompile(`package main

var Times float

func Fragment(dst vec4, pos vec2) vec4 {
	c := backdropAt(pos)
	return vec4(min(c.rgb*Times, vec3(1)), 1)
}
`)

// Shine makes what is under r, inside o, k times as bright.
func Shine(p *ui.Painter, o Outline, r ui.Rect, k float32) {
	if k <= 1.001 {
		return
	}
	var path ui.Path
	o(&path, r)
	p.ClipPath(&path, func() {
		shine.Draw(p, r, shader.Options{Uniforms: map[string]any{"Times": k}})
	})
}

// ShineCard makes what is under a rounded card k times as bright using
// Rounded's four tiny corner masks, avoiding a full-card path mask.
func ShineCard(p *ui.Painter, r ui.Rect, radius, k float32) {
	if k <= 1.001 || r.W <= 0 || r.H <= 0 {
		return
	}
	r = Whole(p, r)
	Rounded(p, r, radius, func() {
		shine.Draw(p, r, shader.Options{Uniforms: map[string]any{"Times": k}})
	})
}
