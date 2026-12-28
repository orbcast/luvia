package player

import (
	"slices"
	"sort"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/shape"
	"luvia/apps/desktop/internal/source"
)

// The layer's place in the picture: close to the top and bottom edges so
// "Top" truly hugs the top of the frame instead of sitting below the header.
const (
	layerTop, layerRest = 12, 24
	laneHeight          = 44
	// laneTail is how much farther than the picture is wide a comment goes in
	// one crossing, so that most have left by its end.
	laneTail = 420
	// pinnedStay bounds how long a top or bottom pinned comment holds its row.
	pinnedStay = 4 * time.Second
	// pinnedPad is around a pinned comment's words, on its pane.
	pinnedPadX, pinnedPadY = 16, 4
)

func laneStep(size float32) float32 {
	return max(laneHeight, size*1.5+2*pinnedPadY)
}

// area is the band of the layer a setting uses, as shares of its height.
var areas = [4]struct{ top, height float32 }{{0, 1}, {0, 0.5}, {0.25, 0.5}, {0.5, 0.5}}

// seat is one comment with its place in the layer: its row, and when it enters,
// which is the moment it was written at.
type seat struct {
	text  string
	color uint32
	kind  int
	row   int
	entry time.Duration
	// line is the text laid out, once it has been painted, and spans what it
	// was laid out from.
	line  *ui.TextLayout
	spans []ui.Span
}

// plan is everything the seats of an episode follow from.
type plan struct {
	settings Settings
	width    float32
	rows     int
	length   time.Duration
}

// seats gives each comment its row, in the order they enter. A row belongs to a
// scrolling comment until its tail is in, and to a pinned one while it stays; a
// comment that finds none free is left out rather than laid over another.
func seats(items []source.Danmaku, pl plan) []seat {
	if len(items) == 0 || pl.rows < 1 {
		return nil
	}
	if !timed(items) {
		return reviewSeats(items, pl)
	}
	set := pl.settings
	window := set.crossing()
	order := make([]int, len(items))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return int(items[a].At - items[b].At) })

	scroll, top, bottom := laneShare(set, pl.rows)
	free := make([]time.Duration, pl.rows)
	taken := make([]bool, pl.rows)
	cursor := 0
	// find takes the first free row from first, counting by step.
	find := func(first, count, step int, from, until time.Duration) int {
		for n := range count {
			if row := first + n*step; row >= 0 && row < pl.rows && (!taken[row] || from >= free[row]) {
				free[row], taken[row] = until, true
				return row
			}
		}
		return -1
	}
	// roll takes the next free scrolling row in turn, so sparse comments use
	// different rows instead of queueing in the top one.
	roll := func(from, until time.Duration) int {
		for n := range scroll {
			row := top + (cursor+n)%scroll
			if !taken[row] || from >= free[row] {
				free[row], taken[row] = until, true
				cursor = (cursor + n + 1) % scroll
				return row
			}
		}
		return -1
	}
	stay := min(window, pinnedStay)
	var out []seat
	for _, i := range order {
		kind := commentKind(items[i])
		if !set.allows(kind) {
			continue
		}
		entry := items[i].At
		row := -1
		switch kind {
		case kindScroll:
			occupy := clampF((textWidth(items[i].Text, set.Size)+64)/float64(pl.width+laneTail), 0.12, 0.9)
			row = roll(entry, entry+fraction(window, occupy))
		case kindTop:
			row = find(0, top, 1, entry, entry+stay)
		default:
			row = find(pl.rows-1, bottom, -1, entry, entry+stay)
		}
		if row >= 0 {
			out = append(out, seat{text: items[i].Text, color: items[i].Color, kind: kind, row: row, entry: entry})
		}
	}
	return out
}

// reviewSeats lays out reviews that carry no moment. They fan out over the
// rows of their band and spread across the episode, so a review list does not
// queue up in the same top row one after another.
func reviewSeats(items []source.Danmaku, pl plan) []seat {
	set := pl.settings
	scroll, top, bottom := laneShare(set, pl.rows)
	window := set.crossing()
	var out []seat
	group := func(kind, lanes, first int, stay time.Duration) {
		if lanes <= 0 {
			return
		}
		var picks []source.Danmaku
		for _, item := range items {
			if commentKind(item) == kind && set.allows(kind) {
				picks = append(picks, item)
			}
		}
		entries, laneOf := fan(len(picks), lanes, pl.length, stay)
		for i, entry := range entries {
			item := picks[i]
			out = append(out, seat{text: item.Text, color: item.Color, kind: kind, row: first + laneOf[i], entry: entry})
		}
	}
	group(kindScroll, scroll, top, window)
	group(kindTop, top, 0, min(window, pinnedStay))
	group(kindBottom, bottom, pl.rows-bottom, min(window, pinnedStay))
	slices.SortStableFunc(out, func(a, b seat) int { return int(a.entry - b.entry) })
	return out
}

// fan spreads count comments evenly over the episode across lanes parallel
// rows, each holding its row for stay. Same-row comments never overlap, and
// comments that cannot fit inside the episode are left out rather than shown
// after it ends.
func fan(count, lanes int, length, stay time.Duration) (entries []time.Duration, laneOf []int) {
	if count <= 0 || lanes <= 0 || stay <= 0 {
		return nil, nil
	}
	if length <= 0 {
		for i := range count {
			entries = append(entries, stay/2+time.Duration(i/lanes)*stay)
			laneOf = append(laneOf, i%lanes)
		}
		return entries, laneOf
	}
	if length <= stay {
		return []time.Duration{0}, []int{0}
	}
	first := min(stay/2, length/2)
	span := length - stay - first
	kept := 1
	if span > 0 {
		kept = min(count, 1+int(span*time.Duration(lanes)/stay))
	}
	if kept == 1 {
		return []time.Duration{max(0, (length-stay)/2)}, []int{0}
	}
	// The step never runs past the episode's end nor lets a row be reused
	// before its last comment has left. Near an exact fit the integer step
	// can miss one of the bounds by a nanosecond, so give up a comment.
	step := span / time.Duration(kept-1)
	for kept > 1 && time.Duration(lanes)*step < stay {
		kept--
		step = span / time.Duration(kept-1)
	}
	for i := range kept {
		entries = append(entries, first+time.Duration(i)*step)
		laneOf = append(laneOf, i%lanes)
	}
	return entries, laneOf
}

// laneShare is how many rows each kind of comment may use without leaving gaps:
// pinned top comments sit at the top edge, scrolling comments fill the rows
// right below them, and pinned bottom comments sit at the bottom edge.
func laneShare(set Settings, rows int) (scroll, top, bottom int) {
	if set.Top && rows >= 1 {
		top = 1
	}
	rest := rows - top
	if set.Bottom && rest >= 1 {
		bottom = min(2, max(1, rest/4))
	}
	rest -= bottom
	if set.Scroll {
		scroll = rest
		if scroll < 1 && rows >= 1 {
			switch {
			case bottom > 0:
				scroll, bottom = 1, bottom-1
			case top > 0:
				scroll, top = 1, 0
			}
		}
	}
	return scroll, top, bottom
}

// commentKind follows the mode reported by the source: 5 pins at the top, 4
// pins at the bottom, and 0/1 or any unknown mode scrolls.
func commentKind(item source.Danmaku) int {
	switch item.Mode {
	case 5:
		return kindTop
	case 4:
		return kindBottom
	default:
		return kindScroll
	}
}

// allows reports whether the settings let a kind through.
func (s Settings) allows(kind int) bool {
	switch kind {
	case kindTop:
		return s.Top
	case kindBottom:
		return s.Bottom
	}
	return s.Scroll
}

// textWidth is about how wide a comment is, to judge how long it holds a row.
func textWidth(text string, size float32) float64 {
	return float64(utf8.RuneCountInString(text)) * float64(size) * 0.95
}

// timed reports whether the comments carry moments. A list of reviews does not.
func timed(items []source.Danmaku) bool {
	return slices.ContainsFunc(items, func(c source.Danmaku) bool { return c.At > 0 })
}

// danmakuLayer paints the comments over the picture, on every frame while they
// move and none while they do not.
func (v *view) danmakuLayer() {
	band := func() (top, height float32) {
		room := max(v.size.Get().Height-layerRest, laneHeight)
		a := areas[v.settings.Get().Area]
		return layerTop + room*a.top, room * a.height
	}
	el := ui.Box().AccessHidden(true).PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Overflow(s.Clip),
		s.Top(func() float32 { top, _ := band(); return top }), s.Height(func() float32 { _, h := band(); return h }))
	planned := ui.NewMemoFunc(func() []seat {
		_, height := band()
		set := v.settings.Get()
		pl := plan{settings: set, width: v.size.Get().Width, rows: min(set.Lanes, int(height/laneStep(set.Size)))}
		items := v.comments.Get().items
		if !timed(items) {
			pl.length = v.duration()
		}
		return seats(items, pl)
	}, nil)
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		all := planned.Peek()
		if len(all) == 0 {
			return
		}
		var moving bool
		var at time.Duration
		ui.Untrack(func() bool { moving, at = v.advancing(), v.layerPosition(v.clock(p)); return moving })
		set := v.settings.Peek()
		window := set.crossing()
		pace := (r.W + laneTail) / float32(window.Seconds())
		first := sort.Search(len(all), func(i int) bool { return all[i].entry > at-2*window })
		for i := first; i < len(all) && all[i].entry <= at; i++ {
			all[i].paint(p, r, set, at-all[i].entry, window, pace)
		}
		if moving {
			p.AnimationFrame()
		}
	})
	ui.Effect(func() {
		planned.Get()
		v.advancing()
		v.scrubbing.Get()
		v.position()
		el.Repaint()
	})
}

func (c *seat) paint(p *ui.Painter, r ui.Rect, set Settings, since, window time.Duration, pace float32) {
	if c.kind != kindScroll && since >= min(window, pinnedStay) {
		return
	}
	if c.line == nil {
		weight := design.Medium
		if set.Bold {
			weight = design.Bold
		}
		look := design.Body(set.Size, set.Size*1.5, weight)
		c.spans = []ui.Span{{Text: c.text, Style: ui.TextShadow(0, 1, 3, design.Shade.Alpha(0.8*set.Opacity))}}
		c.line = p.ShapeRichText(c.spans, s.Of(look, s.NoWrap(true)), 0)
	}
	base := design.OnPicture
	if c.color != 0 {
		base = s.RGB(uint8(c.color>>16), uint8(c.color>>8), uint8(c.color))
	}
	ink, y := base.Alpha(set.Opacity), r.Y+float32(c.row)*laneStep(set.Size)
	if c.kind == kindScroll {
		if x := r.X + r.W - pace*float32(since.Seconds()); x > r.X-c.line.Width {
			p.TextSpans(c.line, c.spans, x, y, ink)
		}
		return
	}
	pill := ui.Rect{W: c.line.Width + 2*pinnedPadX, H: c.line.Height + 2*pinnedPadY, Y: y}
	pill.X = r.X + (r.W-pill.W)/2
	shape.Fill(p, shape.Pill(), pill, design.PictureInk.Alpha(0.45*set.Opacity))
	p.TextSpans(c.line, c.spans, pill.X+pinnedPadX, y+pinnedPadY, ink)
}

// why is the word on a layer that is on and has nothing to show.
func (v *view) why() string {
	m, c := v.m(), v.comments.Get()
	if !v.danmaku.Get() || len(c.items) > 0 || v.notice.Get() != noticeNone {
		return ""
	}
	switch c.why {
	case commentNoMatch:
		return m.DanmakuNoMatch()
	case commentNoEpisode:
		return m.DanmakuNoEpisode()
	case commentEmpty:
		return m.DanmakuEmpty()
	case commentFailed:
		return m.DanmakuFailed()
	case commentUnsupported:
		return m.DanmakuUnsupported()
	case commentLoading:
		return m.DanmakuLoading()
	default:
		return ""
	}
}

// danmakuPane is the comment layer's settings, over the controls that open it.
func (v *view) danmakuPane() {
	edit := func(change func(*Settings)) {
		set := v.settings.Peek()
		change(&set)
		v.SetDanmakuSettings(set)
	}
	pane := v.popover(func() string { return v.m().DanmakuSettings() }, 376)
	head := func(text func() string) ui.Element {
		return ui.Text(text).Role(ui.RoleHeading).Level(2).Style(design.Body(16, 24, design.Semibold))
	}
	pane.Children(func() {
		ui.Row().Style(s.Height(36), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(16)).Children(func() {
			ui.Text(func() string { return v.m().DanmakuEnable() }).
				Style(design.Body(16, 24, design.Semibold), s.TextColor(design.OnPicture))
			controls.Switch(v.danmaku, func() string { return v.m().DanmakuEnable() }, func(on bool) { v.SetDanmaku(on) })
		})
		head(func() string { return v.m().DanmakuGroupDisplay() }).Style(s.MarginTop(12))
		ui.Text(func() string { return v.m().DanmakuArea() }).
			Style(design.Body(14, 21, design.Regular), s.TextColor(design.OnPicture.Alpha(0.7)), s.MarginTop(8), s.MarginBottom(6))
		ui.Box().Style(s.Columns(s.Repeat(4, s.Fr(1))), s.Gap(4)).Children(func() {
			id := new(int)
			for i := range areas {
				v.areaChoice(id, i, func() { edit(func(s *Settings) { s.Area = i }) })
			}
		})
		ui.Column().Style(s.MarginTop(12), s.Gap(8)).Children(func() {
			level := func(name func() string, from, to float64, read func(Settings) float64, write func(*Settings, float64), unit string) {
				value := ui.NewSignal(read(v.settings.Peek()))
				ui.Watch(value.Get, func(x, before float64) {
					if x != before && x != read(v.settings.Peek()) {
						edit(func(set *Settings) { write(set, x) })
					}
				})
				vessel(name, value, from, to, unit)
				ui.Watch(func() float64 { return read(v.settings.Get()) }, func(x, _ float64) {
					if x != ui.Untrack(value.Get) {
						value.Set(x)
					}
				})
			}
			level(func() string { return v.m().DanmakuOpacity() }, 10, 100,
				func(set Settings) float64 { return round(float64(set.Opacity) * 100) }, func(set *Settings, x float64) { set.Opacity = float32(x / 100) }, "%")
			level(func() string { return v.m().DanmakuSize() }, 12, 30,
				func(set Settings) float64 { return round(float64(set.Size)) }, func(set *Settings, x float64) { set.Size = float32(x) }, "")
			level(func() string { return v.m().DanmakuSpeed() }, 0, 100,
				func(set Settings) float64 { return round(set.speedShare() * 100) }, func(set *Settings, x float64) { set.Speed = speedAt(x / 100) }, "")
			level(func() string { return v.m().DanmakuLanes() }, 1, 14,
				func(set Settings) float64 { return float64(set.Lanes) }, func(set *Settings, x float64) { set.Lanes = int(x) }, "")
		})
		ui.Row().Style(s.MarginTop(8), s.Height(40), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(func() string { return v.m().DanmakuBold() }).
				Style(design.Body(14, 21, design.Regular), s.TextColor(design.OnPicture.Alpha(0.85)))
			bold := ui.NewSignal(v.settings.Peek().Bold)
			ui.Watch(func() bool { return v.settings.Get().Bold }, func(on, _ bool) { bold.Set(on) })
			controls.Switch(bold, func() string { return v.m().DanmakuBold() }, func(on bool) {
				edit(func(set *Settings) { set.Bold = on })
			})
		})
		head(func() string { return v.m().DanmakuGroupFilter() }).Style(s.MarginTop(14), s.MarginBottom(8))
		ui.Box().Style(s.Columns(s.Repeat(3, s.Fr(1))), s.Gap(8)).Children(func() {
			kind := func(name func() string, field func(*Settings) *bool, invert bool) {
				v.kindChoice(name, func() bool {
					set := v.settings.Get()
					on := *field(&set)
					if invert {
						return !on
					}
					return on
				}, func() { edit(func(set *Settings) { on := field(set); *on = !*on }) })
			}
			kind(func() string { return v.m().DanmakuBlockScroll() }, func(set *Settings) *bool { return &set.Scroll }, true)
			kind(func() string { return v.m().DanmakuBlockTop() }, func(set *Settings) *bool { return &set.Top }, true)
			kind(func() string { return v.m().DanmakuBlockBottom() }, func(set *Settings) *bool { return &set.Bottom }, true)
		})
		ui.Row().Style(s.MarginTop(14), s.Justify(s.End)).Children(func() {
			controls.Quiet(func() string { return v.m().DanmakuReset() }, func() {
				v.SetDanmakuSettings(DefaultSettings())
			}).Style(s.Height(32), s.PaddingX(14), design.Body(14, 21, design.Medium),
				s.TextColor(design.OnPicture.Alpha(0.85)), s.Hover(s.TextColor(design.OnPicture)))
		})
	})
}

type areaDrop struct{ of any }

func (v *view) areaChoice(id any, i int, choose func()) {
	on := func() bool { return v.settings.Get().Area == i }
	name := func() string {
		m := v.m()
		return [...]string{m.DanmakuAreaFull(), m.DanmakuAreaTop(), m.DanmakuAreaMiddle(), m.DanmakuAreaBottom()}[i]
	}
	b := ui.ButtonBase().Label(name).Role(ui.RoleSwitch).Checked(on).OnClick(choose).
		Style(s.Direction(s.Vertical), s.Height(72), s.Gap(8), s.Align(s.Center), s.Justify(s.Center), s.MinWidth(0))
	controls.Focused(b, shape.Round(20)).Children(func() {
		controls.Slide(on, areaDrop{id}, shape.Round(22, 18, 21, 19), onVeilStrong)
		tone := shape.NewTone(func() s.Color {
			if on() {
				return design.PictureMark
			}
			return design.OnPicture.Alpha(0.5)
		}, design.Fade(design.Quick))
		frame := ui.Box().Style(s.Size(46, 26))
		frame.Draw(func(p *ui.Painter, r ui.Rect) {
			o := shape.Round(6)
			shape.Fill(p, o, r, onVeilStrong)
			var clip ui.Path
			o(&clip, r)
			a := areas[i]
			p.ClipPath(&clip, func() { p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H*a.top, W: r.W, H: r.H * a.height}, tone.Now(), 0) })
		})
		tone.On(frame)
		ui.Text(name).Style(design.Body(13, 19.5, design.Regular))
	})
}

func (v *view) kindChoice(name func() string, on func() bool, toggle func()) {
	b := ui.ButtonBase().Label(name).Role(ui.RoleSwitch).Checked(on).OnClick(toggle).Style(s.Height(40), s.MinWidth(0), s.PaddingX(6), s.Align(s.Center), s.Justify(s.Center),
		design.Body(13, 19.5, design.Medium), s.Dynamic(func() s.Attr {
			if on() {
				return s.TextColor(design.PictureInk)
			}
			return s.TextColor(design.OnPicture.Alpha(0.8))
		}), s.Pressed(s.Scale(0.95)), ui.Animate(&ui.Transition{Animation: design.Water, Pose: true}))
	pick := func(off s.Color) func() s.Color {
		return func() s.Color {
			if on() {
				return design.OnPicture
			}
			return off
		}
	}
	controls.Surface(b, shape.Round(20, 17, 19, 18), pick(onVeil), pick(onVeilStrong), design.Fade(design.Tone)).
		Children(func() { ui.Text(name).Style(s.SingleLine(true)) })
}
