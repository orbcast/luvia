package player

import (
	"math/rand"
	"testing"
	"time"
)

// An engine that tells its place in steps still has comments moving on every
// frame between two of them.
func TestLayerClockWalksBetweenSamples(t *testing.T) {
	var c layerClock
	start := time.Unix(0, 0)
	if got := c.read(0, start, 1); got != 0 {
		t.Fatalf("first sample = %v, want the playhead it was given", got)
	}
	for ms := 10; ms <= 100; ms += 10 {
		d := time.Duration(ms) * time.Millisecond
		if got := c.read(0, start.Add(d), 1); got != d {
			t.Fatalf("%v in = %v", d, got)
		}
	}
	// The next sample lands where the clock already walked to, so no frame jumps.
	if got, want := c.read(110*time.Millisecond, start.Add(110*time.Millisecond), 1), 110*time.Millisecond; got != want {
		t.Fatalf("at the sample = %v, want %v", got, want)
	}
}

// Reports that lie a little beside the run draw the clock to them: it never
// steps, never goes back, and ends up where the picture is.
func TestLayerClockIsDrawnToThePicture(t *testing.T) {
	for _, off := range []time.Duration{100 * time.Millisecond, -100 * time.Millisecond} {
		var c layerClock
		now, frame := time.Unix(0, 0), time.Second/120
		c.read(time.Second, now, 1)
		at, picture := time.Second, time.Second+off
		for range 120 {
			now, picture = now.Add(frame), picture+frame
			got := c.read(picture, now, 1)
			if step := got - at; step <= 0 || step > 2*frame {
				t.Fatalf("off by %v: a frame moved the comments by %v", off, step)
			}
			at = got
		}
		if left := (at - picture).Abs(); left > 3*time.Millisecond {
			t.Fatalf("a second later the comments are still %v off", left)
		}
	}
}

// Over an hour of uneven reports the comments stay with the picture.
func TestLayerClockNeverStrays(t *testing.T) {
	var c layerClock
	random, now, frame := rand.New(rand.NewSource(1)), time.Unix(0, 0), time.Second/60
	picture := time.Duration(0)
	c.read(0, now, 1)
	for range 60 * 60 * 60 {
		now, picture = now.Add(frame), picture+frame+17*time.Microsecond // the sound's clock runs a thousandth fast
		uneven := time.Duration(random.Intn(12)) * time.Millisecond
		if off := (c.read(picture-uneven, now, 1) - picture).Abs(); off > 20*time.Millisecond {
			t.Fatalf("at %v the comments are %v off", picture, off)
		}
	}
}

// A report far behind the run is where the picture is, and the comments go there.
func TestLayerClockFollowsAReportFarBehind(t *testing.T) {
	var c layerClock
	start := time.Unix(0, 0)
	c.read(0, start, 1)
	if got, want := c.read(800*time.Millisecond, start.Add(time.Second), 1), 800*time.Millisecond; got != want {
		t.Fatalf("a second in = %v, want the picture's %v", got, want)
	}
}

// A seek is the playhead landing somewhere the clock could not have walked to,
// and the clock starts again from what the player says rather than snapping the
// comments back over the time they were already given.
func TestLayerClockStartsAgainAfterASeek(t *testing.T) {
	var c layerClock
	start := time.Unix(0, 0)
	c.read(0, start, 1)
	c.read(0, start.Add(2*time.Second), 1)
	at := start.Add(2 * time.Second)
	if got, want := c.read(5*time.Minute, at, 1), 5*time.Minute; got != want {
		t.Fatalf("after a seek = %v, want %v", got, want)
	}
	if got, want := c.read(5*time.Minute, at.Add(100*time.Millisecond), 1), 5*time.Minute+100*time.Millisecond; got != want {
		t.Fatalf("a frame after the seek = %v, want %v", got, want)
	}
}

// At double speed a second of watching carries the layer two seconds of
// picture, and the first report at the new pace starts a run of its own.
func TestLayerClockWalksAtThePlaybackRate(t *testing.T) {
	var c layerClock
	start := time.Unix(0, 0)
	c.read(0, start, 1)
	// The report at the new pace starts the run again from the playhead it
	// gives: the old run was walked at another pace, and carrying it on would
	// move the comments over a stretch the viewer never played.
	if got, want := c.read(0, start.Add(500*time.Millisecond), 2), time.Duration(0); got != want {
		t.Fatalf("the first report at double speed = %v, want %v", got, want)
	}
	// Half a second of watching from there is a second of picture: the run
	// started at the report, which stood at zero.
	if got, want := c.read(time.Second, start.Add(time.Second), 2), time.Second; got != want {
		t.Fatalf("half a second of watching at double speed = %v, want %v", got, want)
	}
	// The report that has caught up with the clock leaves it walking: a slow
	// sampler is not a seek, so nothing steps.
	if got, want := c.read(2*time.Second, start.Add(1500*time.Millisecond), 2), 2*time.Second; got != want {
		t.Fatalf("three quarters of a second of watching = %v, want %v", got, want)
	}
}

// A picture that is not playing holds the layer at the playhead it stopped at:
// a comment waits with the picture rather than sliding on over it.
func TestLayerClockHoldsStillOnAStandingReport(t *testing.T) {
	var c layerClock
	start := time.Unix(0, 0)
	c.read(3*time.Second, start, 1)
	if got := c.read(3*time.Second, start.Add(time.Second), 1); got != 3*time.Second {
		t.Fatalf("a paused second = %v, want the playhead it stopped at", got)
	}
	if got, want := c.read(3*time.Second, start.Add(2*time.Second), 1), 3*time.Second; got != want {
		t.Fatalf("resumed = %v, want %v", got, want)
	}
}

func TestLayerPositionFreezesWhenPausedOrBuffering(t *testing.T) {
	at, pos := time.Unix(100, 0), 5*time.Second
	p := New(Deps{})
	p.playhead = func() time.Duration { return pos }
	step := func(d, moves, want time.Duration, why string) {
		t.Helper()
		at, pos = at.Add(d), pos+moves
		if got := p.layerPosition(at); got != want {
			t.Fatalf("%s: %v, want %v", why, got, want)
		}
	}
	ms := time.Millisecond
	step(0, 0, 5000*ms, "at first")
	step(300*ms, 300*ms, 5300*ms, "walking")
	p.playing.Set(false)
	step(10*time.Second, 0, 5300*ms, "paused")
	p.playing.Set(true)
	step(200*ms, 200*ms, 5500*ms, "going on")
	step(5*time.Second, 0, 5500*ms, "the picture stopped by itself")
	p.waiting.Set(waitBuffering)
	step(5*time.Second, 0, 5500*ms, "buffering")
	step(100*ms, 100*ms, 5600*ms, "going on before the wait is called off")
	p.waiting.Set(waitNone)
	step(100*ms, 100*ms, 5700*ms, "after the wait")
	// A jump made while the picture stands is followed at once.
	p.playing.Set(false)
	step(time.Second, time.Minute, 5700*ms+time.Minute, "sought while paused")
	// One on its way is followed before the picture is there, and held until
	// it is.
	p.playing.Set(true)
	p.take(2 * time.Minute)
	step(100*ms, 0, 2*time.Minute, "sent on")
	step(3*time.Second, 0, 2*time.Minute, "not there yet")
	pos = 2 * time.Minute
	step(40*ms, 40*ms, 2*time.Minute+40*ms, "there")
	// Without a picture nothing moves.
	p.playhead = nil
	if p.advancing() {
		t.Fatal("the comments move over no picture")
	}
}

// At playback rates above 1.2x, a standing report (such as brief buffering or
// a rate-change stall) must still freeze cleanly after clockLead instead of
// running past an unscaled clockJump and snapping backward in a loop.
func TestLayerClockHoldsStillOnAStandingReportAtHighRates(t *testing.T) {
	for _, rate := range []float64{1, 1.25, 1.5, 2, 3} {
		var c layerClock
		now := time.Unix(0, 0)
		sample := 10 * time.Second
		frame := 16 * time.Millisecond
		prev := c.read(sample, now, rate)
		maxLead := sample + fraction(clockLead, rate) + fraction(frame, rate)
		for i := range 60 {
			now = now.Add(frame)
			got := c.read(sample, now, rate)
			if got < prev {
				t.Fatalf("rate %vx frame %d: snapped backward from %v to %v", rate, i+1, prev, got)
			}
			if got > maxLead {
				t.Fatalf("rate %vx frame %d: drifted to %v past max lead %v", rate, i+1, got, maxLead)
			}
			if now.Sub(time.Unix(0, 0)) > clockLead+frame && got != prev {
				t.Fatalf("rate %vx frame %d: kept moving on standing report (%v -> %v)", rate, i+1, prev, got)
			}
			prev = got
		}
	}
}

// Stepping through rates (1 -> 1.25 -> 1.5 -> 2 -> 3 -> 2 -> 1) while the
// engine lags slightly behind the smooth layer clock must not snap comments
// backward on each rate change.
func TestLayerClockRateSteppingDoesNotSnapBack(t *testing.T) {
	var c layerClock
	now := time.Unix(0, 0)
	frame := 16 * time.Millisecond
	picture := 10 * time.Second
	reported := picture
	lastReport := now
	prev := c.read(reported, now, 1)
	for _, rate := range []float64{1, 1.25, 1.5, 2, 3, 2, 1} {
		for range 13 {
			now = now.Add(frame)
			picture += fraction(frame, rate)
			if now.Sub(lastReport) >= 80*time.Millisecond {
				reported, lastReport = picture, now
			}
			got := c.read(reported, now, rate)
			if got < prev {
				t.Fatalf("rate %vx at %v: snapped backward from %v to %v (reported=%v)", rate, now.Sub(time.Unix(0, 0)), prev, got, reported)
			}
			prev = got
		}
	}
}

// At 1.5x and 2x, an engine that reports in 200ms wall-time steps must not
// cause sawtooth backward snaps or fail to stay near the picture.
func TestLayerClockSteppedReportsAtHighRates(t *testing.T) {
	for _, rate := range []float64{1.5, 2} {
		var c layerClock
		now := time.Unix(0, 0)
		frame := 16 * time.Millisecond
		picture := 30 * time.Second
		reported := picture
		lastReport := now
		prev := c.read(reported, now, rate)
		for range 200 {
			now = now.Add(frame)
			picture += fraction(frame, rate)
			if now.Sub(lastReport) >= 200*time.Millisecond {
				reported, lastReport = picture, now
			}
			got := c.read(reported, now, rate)
			if got < prev {
				t.Fatalf("rate %vx at %v: snapped backward from %v to %v (reported=%v)", rate, now.Sub(time.Unix(0, 0)), prev, got, reported)
			}
			prev = got
		}
	}
}

// Pausing at 2x while the layer clock leads a slightly lagging report by more
// than the 1x clockJump must hold still instead of snapping backward.
func TestLayerPositionPauseAtHighRateDoesNotSnapBack(t *testing.T) {
	now := time.Unix(100, 0)
	pos := 40 * time.Second
	p := New(Deps{})
	p.playhead = func() time.Duration { return pos }
	p.rate.Set(2)
	p.layerPosition(now)
	now = now.Add(90 * time.Millisecond)
	before := p.layerPosition(now)
	if before-pos != 180*time.Millisecond {
		t.Fatalf("expected 180ms lead at 2x, got %v", before-pos)
	}
	p.playing.Set(false)
	now = now.Add(16 * time.Millisecond)
	after := p.layerPosition(now)
	if after != before {
		t.Fatalf("pausing at 2x snapped comments from %v to %v", before, after)
	}
}

// Repeatedly bumping the playback rate during a stall must not give the
// comments extra lead each time.
func TestLayerClockRateChangesDuringStallDoNotCreep(t *testing.T) {
	var c layerClock
	now := time.Unix(0, 0)
	sample := 20 * time.Second
	frame := 16 * time.Millisecond
	prev := c.read(sample, now, 1)
	maxAllowed := sample + clockLead + frame
	for _, rate := range []float64{1, 1.25, 1.5, 2} {
		for range 12 {
			now = now.Add(frame)
			got := c.read(sample, now, rate)
			if got < prev {
				t.Fatalf("rate %vx: snapped backward from %v to %v", rate, prev, got)
			}
			if got > maxAllowed {
				t.Fatalf("rate %vx: crept to %v past %v during stall", rate, got, maxAllowed)
			}
			prev = got
		}
	}
}

// Clicking through playback rates on a smooth playing stream must not drop a
// frame (zero step) on the frame where the rate changes.
func TestLayerClockRateChangeDoesNotPauseForAFrame(t *testing.T) {
	var c layerClock
	now := time.Unix(0, 0)
	frame := 16 * time.Millisecond
	picture := 10 * time.Second
	prev := c.read(picture, now, 1)
	prevRate := 1.0
	for _, rate := range []float64{1, 1.25, 1.5, 2, 0.75, 0.5, 1} {
		for i := range 10 {
			now = now.Add(frame)
			expected := prev + fraction(frame, prevRate)
			picture += fraction(frame, prevRate)
			got := c.read(picture, now, rate)
			if i == 0 && got-prev <= 0 {
				t.Fatalf("rate %vx -> %vx paused on rate-change frame (prev=%v got=%v)", prevRate, rate, prev, got)
			}
			if diff := (got - expected).Abs(); diff > time.Millisecond {
				t.Fatalf("rate %vx -> %vx frame %d drifted by %v (got=%v want=%v)", prevRate, rate, i, diff, got, expected)
			}
			prev = got
			prevRate = rate
		}
	}
}

// Changing the rate while the engine briefly holds its report (as Media
// Foundation does while it re-seeks to retime) must not stand the comments
// with the stale report, and the lead they take is given back smoothly
// instead of being snapped away.
func TestLayerClockChangeOfPaceRidesOutAStalledReport(t *testing.T) {
	var c layerClock
	now := time.Unix(0, 0)
	frame := 16 * time.Millisecond
	pos := 10 * time.Second
	prev := c.read(pos, now, 1)
	for range 10 {
		now = now.Add(frame)
		pos += frame
		prev = c.read(pos, now, 1)
	}
	rate := 2.0
	stall := now.Add(320 * time.Millisecond)
	for first := true; now.Before(stall); first = false {
		now = now.Add(frame)
		got := c.read(pos, now, rate)
		step := got - prev
		if step <= 0 {
			t.Fatalf("at %v the comments stood with the stale report", now.Sub(time.Unix(0, 0)))
		}
		if !first && step < fraction(frame, 0.7*rate) {
			t.Fatalf("at %v the comments crawled at %v over the stall", now.Sub(time.Unix(0, 0)), step)
		}
		prev = got
	}
	for range 150 {
		now = now.Add(frame)
		pos += fraction(frame, rate)
		got := c.read(pos, now, rate)
		if step := got - prev; step <= 0 {
			t.Fatalf("after the stall the comments stepped back from %v to %v", prev, got)
		}
		prev = got
	}
	if off := (pos - prev).Abs(); off > 20*time.Millisecond {
		t.Fatalf("the comments are still %v from the picture after the stall", off)
	}
}

// An engine that re-seeks on a pace change can report a place a little
// behind where it just was. The comments walk on and take the difference up
// without stepping backward.
func TestLayerClockChangeOfPaceTakesABackwardReportSmoothly(t *testing.T) {
	var c layerClock
	now := time.Unix(0, 0)
	frame := 16 * time.Millisecond
	pos := 20 * time.Second
	prev := c.read(pos, now, 1)
	for range 8 {
		now = now.Add(frame)
		pos += frame
		prev = c.read(pos, now, 1)
	}
	pos -= 200 * time.Millisecond
	rate := 2.0
	for i := range 150 {
		now = now.Add(frame)
		pos += fraction(frame, rate)
		got := c.read(pos, now, rate)
		if step := got - prev; step <= 0 {
			t.Fatalf("frame %d: the comments stepped back from %v to %v", i, prev, got)
		}
		prev = got
	}
	if off := (pos - prev).Abs(); off > 20*time.Millisecond {
		t.Fatalf("the comments are still %v from the picture", off)
	}
}

// Changing the rate while the picture stands takes effect on the first frame
// it goes on: the comments already walk at the new pace there.
func TestLayerPositionRateChangeWhilePausedResumesAtTheNewPace(t *testing.T) {
	at, pos := time.Unix(100, 0), 5*time.Second
	p := New(Deps{})
	p.playhead = func() time.Duration { return pos }
	ms := time.Millisecond
	if got := p.layerPosition(at); got != 5*time.Second {
		t.Fatalf("at first = %v", got)
	}
	p.playing.Set(false)
	at = at.Add(100 * ms)
	held := p.layerPosition(at)
	p.rate.Set(2)
	at = at.Add(100 * ms)
	if got := p.layerPosition(at); got != held {
		t.Fatalf("paused at the new rate = %v, want %v", got, held)
	}
	p.playing.Set(true)
	at = at.Add(16 * ms)
	pos += 32 * ms
	if got, want := p.layerPosition(at), held+32*ms; got != want {
		t.Fatalf("resumed at 2x = %v, want %v", got, want)
	}
}

// The page's clock keeps the comments moving when a rate change holds the
// engine's position report for a moment, whichever engine is under it, and
// settles back beside the picture once the report runs again.
func TestLayerPositionRidesOutAStallAfterRateChange(t *testing.T) {
	at, pos := time.Unix(100, 0), 30*time.Second
	p := New(Deps{})
	p.playhead = func() time.Duration { return pos }
	frame := 16 * time.Millisecond
	prev := p.layerPosition(at)
	for range 10 {
		at = at.Add(frame)
		pos += frame
		prev = p.layerPosition(at)
	}
	p.rate.Set(2)
	stall := at.Add(220 * time.Millisecond)
	for first := true; at.Before(stall); first = false {
		at = at.Add(frame)
		got := p.layerPosition(at)
		if got <= prev {
			t.Fatalf("at %v the comments stood while the engine retimed", at.Sub(time.Unix(100, 0)))
		}
		if !first && got-prev < fraction(frame, 1.4) {
			t.Fatalf("at %v the comments crawled at %v over the stall", at.Sub(time.Unix(100, 0)), got-prev)
		}
		prev = got
	}
	for i := range 150 {
		at = at.Add(frame)
		pos += 2 * frame
		got := p.layerPosition(at)
		if got <= prev {
			t.Fatalf("frame %d: the comments stepped back from %v to %v", i, prev, got)
		}
		prev = got
	}
	if off := (pos - prev).Abs(); off > 20*time.Millisecond {
		t.Fatalf("the comments are still %v from the picture", off)
	}
}
