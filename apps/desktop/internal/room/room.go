// Package room is what a page tells the window around it: the picture whose hue
// dyes the ground, and how far it has scrolled under the navigation.
package room

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/media"
)

// Room belongs to one window. Make it in the window's view.
type Room struct {
	images *media.Loader
	focus  *ui.Signal[string]
	scroll *ui.Signal[*ui.ScrollState]
	live   bool
	// ground is the page color in the light and the dark theme. They travel
	// apart, so a theme change swaps one for the other with everything else.
	ground [2]*ui.AnimatedColor
}

// New makes a room drawing its colors from images' pictures.
func New(images *media.Loader) *Room {
	r := &Room{images: images, focus: ui.NewSignal(""), scroll: ui.NewSignal[*ui.ScrollState](nil)}
	light, dark, _ := design.Ground.Pair()
	last := media.Room{Light: light, Dark: dark}
	hue := func() media.Room {
		url := r.focus.Get()
		if url == "" {
			return media.Room{Light: light, Dark: dark}
		}
		// A picture still loading leaves the ground as it is.
		if found := images.Room(url); found != (media.Room{}) {
			last = found
		}
		return last
	}
	a := design.Fade(design.RoomChange)
	r.ground = [2]*ui.AnimatedColor{
		ui.AnimateColorTo(func() s.Color { return hue().Light }, a),
		ui.AnimateColorTo(func() s.Color { return hue().Dark }, a),
	}
	return r
}

// Focus dyes the room by the picture at url; an empty url is the plain ground.
func (r *Room) Focus(url string) { r.focus.Set(url) }

// Ground is the page color as it shows now, for a drawing.
func (r *Room) Ground(p *ui.Painter) s.Color {
	if p.Theme().Dark {
		return r.ground[1].Peek()
	}
	return r.ground[0].Peek()
}

// Follow paints el again as the ground changes.
func (r *Room) Follow(el ui.Element) {
	for _, c := range r.ground {
		ui.Watch(c.Get, func(_, _ s.Color) { el.Repaint() })
	}
}

// Under names the scroll container that the view being made puts under the
// navigation.
func (r *Room) Under(st *ui.ScrollState) {
	ui.Watch(ui.NewSignal(st).Get, func(st, _ *ui.ScrollState) { r.scroll.Set(st) })
}

// Scrolled reports whether content has moved under the navigation.
func (r *Room) Scrolled() bool {
	st := r.scroll.Get()
	return st != nil && st.Y() > design.NavScrolled
}

// Wake marks the window as touched. Until then a page is drawn settled, without
// entrances.
func (r *Room) Wake() { r.live = true }

// Live reports whether the viewer has touched the window.
func (r *Room) Live() bool { return r.live }
