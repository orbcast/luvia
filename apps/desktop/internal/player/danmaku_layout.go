package player

import (
	"time"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/source"
)

// flying is one comment crossing the picture: its text, the kind of crossing it
// makes, the lane it takes, the playhead moment it entered at and the share of
// the crossing it had made when the layer last placed it. The stage works the
// share out again from entry and the playhead it is drawing, so the line keeps
// to the pace of the clock even on a frame that skipped one. A pinned comment's
// share is how long it still has to stay up.
type flying struct {
	text  string
	kind  int
	lane  int
	entry time.Duration
	slide float32
}

// laneShare is how many rows of the band each kind of comment may use. A
// scrolling line is one row tall and needs a row of its own, while a pinned one
// hangs in the middle of the band under a pill, so the two never share rows:
// scrolling lines start at the top of the band and count down, pinned-below
// ones count up from the bottom, and pinned-above ones hold the middle.
func laneShare(set Settings, rows int) (scroll, top, bottom int) {
	if rows < 1 {
		rows = 1
	}
	// The middle row, when there is one to hold: a band of one row has no middle
	// left over for a pinned line.
	centre := 0
	if set.Top && rows >= 3 {
		centre = 1
	}
	rest := rows - centre
	if !set.Scroll {
		rest = 0
		bottom = 0
	}
	if set.Bottom {
		// Pinned-below lines take the rows under the scrolling block, up to two
		// of them: a pillar of pinned lines under a busy picture reads as a wall.
		bottom = min(2, max(1, rest/4))
	}
	if set.Scroll {
		scroll = rest - bottom
		if scroll < 1 {
			scroll = 1
			bottom = max(0, rest-1)
		}
	}
	if !set.Bottom {
		bottom = 0
	}
	return scroll, centre, bottom
}

// flyingComments picks the comments crossing the picture at the playhead: the
// ones scrolling across, and the ones pinned to the top or the bottom of the
// band. It returns the rows the layer may use as well, so the stage can tell a
// lane that is free from one a long comment still holds.
//
// A lane is owned by a comment until that comment has left the lane, not until
// a fixed number of comments has gone by: a long line takes longer to clear it
// than a short one, and two lines in one lane overlap when the next one enters
// on the same beat. A lane a comment has just left stays quiet for a moment so
// the next one enters with a gap.
//
// now is where the layer is walking, the playhead carried between reports rather
// than the reports themselves: see layerPosition.
func (p *Page) flyingComments(now time.Duration, width, height float32) []flying {
	if !p.danmaku || len(p.comments) == 0 {
		return nil
	}
	set := p.danmakuSettings
	spread := !timedComments(p.comments)
	window := p.danmakuWindow()
	lead := window / 2
	area := laneWidth(width)
	// The band decides how many rows there are, so the layer counts rows the same
	// way the stage does.
	rows := p.danmakuRows(height)
	if rows < 1 {
		return nil
	}
	scrollLanes, centre, bottomLanes := laneShare(set, rows)
	// free says when each scrolling lane is free again, and held says which line
	// holds it until then. A line takes its lane when it enters and keeps it for
	// the whole crossing: deciding again on every frame would let a line that
	// comes later in the list take the lane a longer one is still crossing, which
	// is what stacks three lines on one row.
	free := make(map[int]time.Duration)
	held := make(map[int]int)
	// shown says until when each pinned lane is taken, so a pinned line holds its
	// row for as long as it stays up rather than leaving room for the next one to
	// land on it.
	shown := make(map[int]time.Duration)
	var out []flying
	for i, comment := range p.comments {
		kind := commentKind(i)
		if !set.allows(kind) {
			continue
		}
		at := comment.At
		if spread {
			at = p.spreadMoment(i, len(p.comments))
		}
		from := at - lead
		if now < from || now-from > window {
			continue
		}
		slide := float32(now-from) / float32(window)
		// A lane is free once the line before it has moved far enough in that the
		// new one enters behind its tail rather than on top of it. The moment to
		// judge is the new line's own entry, not this frame: lines that start on
		// the same beat would otherwise all see the frame they arrive in and claim
		// the one lane that is free.
		occupy := clampF((textWidth(comment.Text, set.Size)+64)/float64(area), 0.12, 0.9)
		lane := 0
		if kind == kindScroll {
			seat, mine := held[i]
			if !mine {
				seat = -1
				for l := 0; l < scrollLanes; l++ {
					if until, ok := free[l]; !ok || from >= until {
						seat = l
						break
					}
				}
				if seat < 0 {
					// Every lane is taken: the layer drops the line rather than
					// stacking two in one row, which is what makes a busy episode
					// unreadable.
					continue
				}
				held[i] = seat
				free[seat] = from + time.Duration(occupy*float64(window))
			}
			lane = seat
		} else if kind == kindTop {
			// The middle row holds one pinned line at a time.
			if centre == 0 {
				continue
			}
			lane = pinLane(shown, kindTop, centre, from, now, window)
		} else {
			lane = pinLane(shown, kindBottom, bottomLanes, from, now, window)
		}
		if lane < 0 {
			continue
		}
		out = append(out, flying{text: comment.Text, kind: kind, lane: lane, entry: from, slide: slide})
	}
	// The lane number is a place inside the kind's own block, and the stage turns
	// it into a row: scrolling lines fill the band from the top down, pinned-above
	// lines centre in it and pinned-below ones count up from its bottom.
	return out
}

// pinLane seats a pinned comment in one of its kind's rows, or reports -1 when
// all of them are still showing another. shown keeps the row numbers of the two
// pinned kinds apart by adding their lane count, so one map covers both.
func pinLane(shown map[int]time.Duration, kind, lanes int, from, now time.Duration, window time.Duration) int {
	base := 0
	if kind == kindBottom {
		base = 64
	}
	for l := 0; l < lanes; l++ {
		if until, ok := shown[base+l]; !ok || now >= until {
			shown[base+l] = from + window
			return l
		}
	}
	return -1
}

// commentKind says how the i-th comment of a list crosses: two in five are
// pinned, split between the top and the bottom, and the rest scroll. Danmaku
// arrives as one undifferentiated list here — the source rule's comments carry
// no mode — so the pattern stands in for the mix a site's own server would
// send, and it is stable for a given comment, so one does not change its kind
// between frames.
func commentKind(i int) int {
	switch i % 5 {
	case 2:
		return kindTop
	case 4:
		return kindBottom
	}
	return kindScroll
}

// allows reports whether the settings let this kind of comment through.
func (s Settings) allows(kind int) bool {
	switch kind {
	case kindTop:
		return s.Top
	case kindBottom:
		return s.Bottom
	}
	return s.Scroll
}

// danmakuWindow is how long a comment at the chosen speed takes to cross.
func (p *Page) danmakuWindow() time.Duration {
	return time.Duration(clampF(p.danmakuSettings.Speed, danmakuFastest, danmakuSlowest) * float64(time.Second))
}

// danmakuRows is how many rows of the layer fit in a stage of this height, which
// the stage works out with rowsIn: the layer seats its lines against the same
// count so a seat is always a row that is really there.
func (p *Page) danmakuRows(height float32) int {
	set := p.danmakuSettings
	top, bottom := design.DanmakuBand(set.Area)
	from := height*top + height*design.DanmakuBandTop*(1-top)
	to := height*bottom - height*design.DanmakuBandBottom*(1-bottom)
	if to < from+design.DanmakuLaneHeight {
		from, to = height*design.DanmakuBandTop, height-design.DanmakuBandBottom*height
	}
	return rowsIn(from, to)
}

// laneWidth is the distance a comment travels across a stage width wide.
func laneWidth(width float32) float64 {
	if width < 240 {
		width = 240
	}
	return float64(width) + 240
}

// textWidth estimates how wide a line of text is at size, which is what decides
// how long a comment holds its lane. The layer is drawn with real text, but a
// measurement here would need a painter the page does not own, and a lane is
// only ever a little too long or a little too short by this estimate.
func textWidth(text string, size float32) float64 {
	runes := 0
	for range text {
		runes++
	}
	return float64(runes) * float64(size) * 0.95
}

// timedComments reports whether any comment carries a moment of its own. A
// source that only ships a list of reviews leaves every moment at zero.
func timedComments(comments []source.Danmaku) bool {
	for _, comment := range comments {
		if comment.At > 0 {
			return true
		}
	}
	return false
}

// spreadMoment places an untimed comment evenly across the episode, so a list
// of reviews drifts over the picture instead of piling up in the first seconds.
// The step never drops below one crossing, which keeps two comments from
// entering at once when the episode is short or the list is long.
func (p *Page) spreadMoment(index, count int) time.Duration {
	span := p.duration()
	if span <= 0 {
		span = time.Duration(count) * p.danmakuWindow()
	}
	step := span / time.Duration(count)
	if step < p.danmakuWindow() {
		step = p.danmakuWindow()
	}
	return time.Duration(index)*step + step/2
}
