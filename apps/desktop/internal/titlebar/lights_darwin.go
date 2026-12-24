package titlebar

import "github.com/ebitengine/purego/objc"

// systemLight is how large macOS draws its lights.
const systemLight = 14

type size struct{ Width, Height float64 }

// GrowLights draws the system's lights of the window at handle, an NSWindow*,
// LightSize large. They stay the system's own: only their frames grow, and what
// they draw with them. macOS puts the size back as a window leaves full screen,
// so it is asked for again then.
func GrowLights(handle uintptr) {
	if handle == 0 {
		return
	}
	button := objc.RegisterName("standardWindowButton:")
	frame, bounds := objc.RegisterName("setFrameSize:"), objc.RegisterName("setBoundsSize:")
	redraw := objc.RegisterName("setNeedsDisplay:")
	for i := range uint(3) {
		b := objc.ID(handle).Send(button, i)
		if b == 0 {
			return
		}
		b.Send(frame, size{LightSize, LightSize})
		b.Send(bounds, size{systemLight, systemLight})
		b.Send(redraw, true)
	}
}
