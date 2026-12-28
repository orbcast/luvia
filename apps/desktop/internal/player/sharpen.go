package player

import (
	"log"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// casSource implements single-pass AMD FidelityFX CAS (Contrast Adaptive
// Sharpening) over the rendered video layer using MyGo's cross-platform GPU
// shader pipeline. This is post-scale adaptive sharpening, not AI or driver
// super-resolution (see docs/adr/0011-playback-layer-boundary.md).
const casSource = `package main

var Sharpness float

func LayerEffect(pos vec2) vec4 {
	step := 1.0 / max(pixelScale(), 1.0)
	lo := vec2(0.5 * step)
	hi := max(rectSize() - vec2(0.5 * step), lo)

	c := layerSample(clamp(pos, lo, hi))
	b := layerSample(clamp(pos + vec2(0, -step), lo, hi))
	d := layerSample(clamp(pos + vec2(-step, 0), lo, hi))
	f := layerSample(clamp(pos + vec2(step, 0), lo, hi))
	h := layerSample(clamp(pos + vec2(0, step), lo, hi))

	mn := min(min(min(b.rgb, d.rgb), min(f.rgb, h.rgb)), c.rgb)
	mx := max(max(max(b.rgb, d.rgb), max(f.rgb, h.rgb)), c.rgb)

	// Guard against division by zero on flat black regions.
	amp := sqrt(clamp(min(mn, 1.0 - mx) / max(mx, vec3(0.0001)), vec3(0), vec3(1)))
	peak := -1.0 / mix(8.0, 5.0, clamp(Sharpness, 0.0, 1.0))
	w := amp * peak

	out := (c.rgb + (b.rgb + d.rgb + f.rgb + h.rgb) * w) / (1.0 + 4.0 * w)
	return vec4(clamp(out, vec3(0), vec3(c.a)), c.a)
}
`

const defaultSharpness float32 = 0.65

var (
	sharpenOnce sync.Once
	sharpenFX   ui.ElementEffect
)

// getSharpenEffect compiles the CAS shader lazily once. On failure it logs once
// and returns nil so playback continues unaffected.
func getSharpenEffect() ui.ElementEffect {
	sharpenOnce.Do(func() {
		sh, err := shader.Compile(casSource)
		if err != nil {
			log.Printf("player_sharpen_compile_failed: %v", err)
			return
		}
		sharpenFX = sh.Effect(shader.Options{
			Uniforms: map[string]any{"Sharpness": defaultSharpness},
		})
	})
	return sharpenFX
}
