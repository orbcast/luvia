// Package player is the playback screen: the picture, the controls that leave it
// alone after a moment, the comments crossing it and the pane of episodes.
package player

import (
	"context"
	"errors"
	"image"
	"log"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"

	"luvia/apps/desktop/internal/danmaku"
	"luvia/apps/desktop/internal/episodes"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/shelf"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/titlebar"
	"luvia/apps/desktop/internal/videocache"
	"luvia/apps/desktop/internal/watchlog"
)

const (
	requestTimeout = 30 * time.Second
	// firstFrameTimeout is how long a line may hold the screen without a
	// picture (or without new bytes from cache) before the next one is tried.
	// An engine that never delivers its first frame reports no error, and one
	// whose open never returns is the same wait.
	firstFrameTimeout = 7 * time.Second
	// firstFrameMaxTimeout bounds the total wait for the first frame when bytes
	// keep arriving slowly, such as a large MP4 with a multi-megabyte moov box.
	firstFrameMaxTimeout = 30 * time.Second
	// stallTimeout is the same for a picture that came and stopped. It is
	// longer: giving up on it costs the viewer their place.
	stallTimeout = 10 * time.Second
	// stallShown is when a picture standing still is said to be waited on.
	stallShown = time.Second
	// watchThrough is how much of a video counts as having watched it.
	watchThrough = 0.9
	// keepEvery is how often the viewer's place is kept while it moves.
	keepEvery = 15 * time.Second
	toastTime = 1500 * time.Millisecond
	seekStep  = 10 * time.Second
	soundStep = 0.05
)

var (
	errNoSource = errors.New("no source rule is configured")
	errNoFrame  = errors.New("the stream opened but gave no picture")
	errNoURL    = errors.New("the line gave no address")
)

// notice is what keeps an episode from playing.
type notice int

const (
	noticeNone notice = iota
	noticeUnavailable
	noticeUnsupported
	noticeAccessKey
	noticeUnreachable
	noticeFailed
	noticeNoFrame
	// noticeOther is a rule that describes its requests wrongly, whose own
	// words are the useful part.
	noticeOther
)

// noticeFor names what a source's failure means to the viewer.
func noticeFor(err error) notice {
	kind, ok := source.KindOf(err)
	if !ok {
		return noticeOther
	}
	switch kind {
	case source.ErrMissingCredential, source.ErrUnauthorized:
		return noticeAccessKey
	case source.ErrNetwork, source.ErrTimeout, source.ErrRateLimited:
		return noticeUnreachable
	case source.ErrNoPlayableLine:
		return noticeUnavailable
	case source.ErrUnsupported:
		return noticeUnsupported
	}
	return noticeOther
}

// wait is what the viewer waits for.
type wait int

const (
	waitNone wait = iota
	// waitOpening is a line being resolved or opened, waitBuffering a picture
	// that stopped.
	waitOpening
	waitBuffering
)

// Deps are what the player reads and calls.
type Deps struct {
	Source source.Source
	// Danmaku finds comments pinned to a moment on another site, where a
	// source's own are mostly reviews. Nil leaves the layer to the source.
	Danmaku danmaku.Source
	Shelf   *shelf.Shelf
	Watch   *watchlog.Log
	Prefs   *Prefs
	Cache   *videocache.Cache
	// Run hands an answer to the main thread, mygo.RunOnMain when nil.
	Run  func(func())
	Back func()
	// OpenVideo opens an address, with the system's media framework when nil.
	OpenVideo func(string) (*ui.VideoPlayer, error)
	// SetFullScreen takes the window in and out of full screen.
	SetFullScreen func(bool)
	// SetMini takes the window in and out of always-on-top mini-window mode.
	SetMini func(bool)
	// SetPinned pins or unpins the window above others independently of mini mode.
	SetPinned func(bool)
	// Shape is told the picture's width over its height, for the window to
	// follow.
	Shape func(ratio float64)
	// SaveFrame keeps the frame shown when leaving playback for ref.
	SaveFrame func(ref source.Ref, img image.Image)
	// Buttons are the window's buttons the player draws in its first row, none
	// where the system has its own, and Window what they act on.
	Buttons mygo.WindowButtons
	Window  func() titlebar.Window
}

// Page is the player's state. Everything here runs on the main thread.
type Page struct {
	deps  Deps
	prefs *Prefs
	// live is whether a title is open here.
	live bool

	title    *ui.Signal[source.Detail]
	episodes []source.Episode
	items    *ui.Signal[[]episodes.Item]
	reading  episodes.Reading
	index    *ui.Signal[int]
	// line is the line chosen, or the one playing once it is known.
	line  *ui.Signal[string]
	lines *ui.Signal[[]source.Line]

	stream
	player  *ui.Signal[*ui.VideoPlayer]
	notice  *ui.Signal[notice]
	failure *ui.Signal[error]
	waiting *ui.Signal[wait]
	// ticks counts the looks taken at the engine, for the clock of a wait.
	ticks *ui.Signal[int]

	playing *ui.Signal[bool]
	volume  *ui.Signal[float64]
	muted   *ui.Signal[bool]
	// restore is the level unmuting returns to.
	restore   float64
	rate      *ui.Signal[float64]
	rateDirty bool
	cinema    *ui.Signal[bool]
	mini      *ui.Signal[bool]
	pinned    *ui.Signal[bool]
	// miniRestorePanel remembers whether the episode pane was open before
	// entering mini-window mode so exiting restores it.
	miniRestorePanel bool
	sharpen          *ui.Signal[bool]
	boosting         *ui.Signal[bool]
	boostRate        *ui.Signal[float64]
	buffered         *ui.Signal[[]bufferSpan]
	// resume is where the stream begins.
	resume time.Duration
	// aim is where the picture was last sent and has not arrived, asked at
	// aimedAt: noAim for none. lastPos holds the last non-zero playhead seen
	// after the first frame so transient engine 0s do not flash the track.
	aim     *ui.Signal[time.Duration]
	aimedAt time.Time
	lastPos time.Duration
	answers *answers
	kept    time.Time

	danmaku  *ui.Signal[bool]
	settings *ui.Signal[Settings]
	comments *ui.Signal[comments]
	// commentGen drops the comments of an episode left behind.
	commentGen    uint64
	commentEp     source.Episode
	commentCtx    context.Context
	commentCancel context.CancelFunc
	cstream       commentStream
	layer         layerClock

	danmakuOpen  *ui.Signal[bool]
	settingsOpen *ui.Signal[bool]
	panelOpen    *ui.Signal[bool]
	toast        *ui.Signal[string]
	toastOff     func()
	expanded     *ui.Signal[bool]
	choice       *ui.Signal[PanelChoice]
	search       *ui.Signal[string]
	// kind is the filter's place among panelKinds, 0 for every kind.
	kind    *ui.Signal[int]
	segment *ui.Signal[int]
	// edition is the ID of the one opened, 0 for that of the video playing.
	edition *ui.Signal[int]
	watched *ui.Signal[map[string]watchlog.Entry]

	// scrub is the share under the pointer while it holds the track.
	scrubbing *ui.Signal[bool]
	scrub     *ui.Signal[float64]

	bars   bars
	frames frames
	// now, playhead and capture stand in for the clock, playhead and frame
	// grabber where a test owns them.
	now      func() time.Time
	playhead func() time.Duration
	capture  func(*ui.VideoPlayer, time.Duration) image.Image
}

// New prepares the player. Open gives it a title and an episode.
func New(deps Deps) *Page {
	if deps.Run == nil {
		deps.Run = mygo.RunOnMain
	}
	if deps.OpenVideo == nil {
		deps.OpenVideo = video.OpenURL
	}
	if deps.Prefs == nil {
		deps.Prefs = OpenPrefs("")
	}
	pr := deps.Prefs
	restore := pr.volume
	if restore <= 0 {
		restore = defaultVolume
	}
	return &Page{
		aim: ui.NewSignal(noAim), answers: newAnswers(time.Now),
		deps: deps, prefs: pr, now: time.Now, restore: restore, bars: newBars(), frames: newFrames(),
		title: ui.NewSignalFunc(source.Detail{}, nil), items: ui.NewSignalFunc[[]episodes.Item](nil, nil),
		index: ui.NewSignal(-1), line: ui.NewSignal(""), lines: ui.NewSignalFunc[[]source.Line](nil, nil),
		player: ui.NewSignal[*ui.VideoPlayer](nil), notice: ui.NewSignal(noticeNone), failure: ui.NewSignalFunc[error](nil, nil),
		waiting: ui.NewSignal(waitNone), ticks: ui.NewSignal(0),
		playing: ui.NewSignal(true), volume: ui.NewSignal(pr.volume), muted: ui.NewSignal(pr.muted),
		rate: ui.NewSignal(1.0), cinema: ui.NewSignal(false),
		mini: ui.NewSignal(false), pinned: ui.NewSignal(false), sharpen: ui.NewSignal(pr.sharpen),
		boosting: ui.NewSignal(false), boostRate: ui.NewSignal(2.0),
		buffered: ui.NewSignalFunc[[]bufferSpan](nil, nil),
		danmaku:  ui.NewSignal(pr.danmaku), settings: ui.NewSignal(pr.settings), comments: ui.NewSignalFunc(comments{}, nil),
		danmakuOpen: ui.NewSignal(false), settingsOpen: ui.NewSignal(false), panelOpen: ui.NewSignal(false), toast: ui.NewSignal(""), expanded: ui.NewSignal(false),
		choice: ui.NewSignal(PanelChoice{}), search: ui.NewSignal(""), kind: ui.NewSignal(0), segment: ui.NewSignal(0),
		edition: ui.NewSignal(0), watched: ui.NewSignalFunc[map[string]watchlog.Entry](nil, nil),
		scrubbing: ui.NewSignal(false), scrub: ui.NewSignal(0.0),
	}
}

// SetSource changes the source episodes and lines are resolved from.
func (p *Page) SetSource(src source.Source) {
	if src != nil {
		p.deps.Source = src
	}
}

// Open plays an episode, on the source's own line when none is named. The
// viewer's sound and comments stay as they were.
func (p *Page) Open(d source.Detail, list []source.Episode, index int, line string) {
	p.reset(d, list, index, line)
	if p.deps.Shelf != nil {
		if at, ok := p.deps.Shelf.ProgressOf(d.Ref); ok {
			if index >= 0 && index == episodes.Find(list, at.Episode) &&
				at.Position > 0 && (at.Duration <= 0 || at.Position < fraction(at.Duration, watchThrough)) {
				p.resume = at.Position
			}
		}
	}
	p.resolve()
}

func (p *Page) reset(d source.Detail, list []source.Episode, index int, line string) {
	wasLive := p.live
	p.drop()
	p.live = true
	p.title.Set(d)
	p.episodes = list
	parsed := episodes.Parse(list)
	p.reading = episodes.Read(parsed)
	p.items.Set(parsed)
	p.index.Set(index)
	p.line.Set(line)
	p.lines.Set(nil)
	p.stream = stream{gen: p.gen}
	p.resume = 0
	sameComments := wasLive && index >= 0 && index < len(list) &&
		p.commentEp.Media == list[index].Media && p.commentEp.ID == list[index].ID &&
		(p.commentCancel != nil || p.cstream.src != nil || p.comments.Peek().why == commentReady)
	if !sameComments {
		p.cancelComments()
		p.commentEp = source.Episode{}
		p.comments.Set(comments{})
	}
	p.playing.Set(true)
	p.cinema.Set(false)
	p.panelOpen.Set(false)
	p.closePanes()
	p.miniRestorePanel = false
	p.expanded.Set(false)
	p.toast.Set("")
	p.choice.Set(p.prefs.panel(d.Ref))
	p.search.Set("")
	p.kind.Set(0)
	p.segment.Set(p.segmentOf(index))
	p.edition.Set(0)
	p.watched.Set(p.deps.Watch.Seen(d.Ref))
	p.scrubbing.Set(false)
	p.bars.reset(p)
}

// segmentOf is the block of a long run episode i is in.
func (p *Page) segmentOf(i int) int {
	item, ok := p.itemAt(i)
	if !ok {
		return 0
	}
	return episodes.SegmentOf(item.EP)
}

func (p *Page) current() (source.Episode, bool) {
	i := p.index.Peek()
	if i < 0 || i >= len(p.episodes) {
		return source.Episode{}, false
	}
	return p.episodes[i], true
}

// itemAt is the parsed video behind an episode.
func (p *Page) itemAt(i int) (episodes.Item, bool) {
	all := p.items.Peek()
	if i < 0 || i >= len(all) {
		return episodes.Item{}, false
	}
	return all[i], true
}

// TogglePlay pauses or goes on.
func (p *Page) TogglePlay() {
	on := !p.playing.Peek()
	if !on {
		p.stopBoost()
	}
	p.playing.Set(on)
	if v := p.player.Peek(); v != nil {
		if on {
			v.Play()
		} else {
			v.Pause()
			p.keep()
		}
	}
}

// SelectEpisode plays episode i.
func (p *Page) SelectEpisode(i int) {
	if i < 0 || i >= len(p.episodes) || i == p.index.Peek() {
		return
	}
	p.keepWithFrame(true)
	p.noteWatched()
	p.drop()
	p.index.Set(i)
	p.segment.Set(p.segmentOf(i))
	p.edition.Set(0)
	p.stream = stream{gen: p.gen}
	p.lines.Set(nil)
	p.resume = 0
	p.cancelComments()
	p.commentEp = source.Episode{}
	p.comments.Set(comments{})
	p.playing.Set(true)
	p.resolve()
}

// Next and Previous follow the source's order, or the filter's kind while one is
// kept.
func (p *Page) Next()     { p.step(1) }
func (p *Page) Previous() { p.step(-1) }

func (p *Page) step(offset int) {
	kind, only := p.keptKind()
	for i := p.index.Peek() + offset; i >= 0 && i < len(p.episodes); i += offset {
		if item, ok := p.itemAt(i); only && (!ok || item.Kind != kind) {
			continue
		}
		p.SelectEpisode(i)
		return
	}
}

// SelectLine plays the current episode from another line.
func (p *Page) SelectLine(id string) {
	if id == "" || id == p.line.Peek() {
		return
	}
	p.keepPlace()
	p.line.Set(id)
	p.passed, p.lastFailure = nil, nil
	p.resolve()
}

// CycleRate steps through the speeds, StepRate along them from slow to fast.
func (p *Page) CycleRate() { p.setRate(rates[(indexOf(rates, p.rate.Peek())+1)%len(rates)]) }

// StepRate goes one speed down or up.
func (p *Page) StepRate(delta int) {
	i := indexOf(orderedRates, p.rate.Peek()) + delta
	p.setRate(orderedRates[min(max(i, 0), len(orderedRates)-1)])
}

func (p *Page) setRate(r float64) {
	if p.boosting.Peek() {
		p.boosting.Set(false)
	}
	p.rate.Set(r)
	p.applyRate(r)
}

func (p *Page) applyRate(r float64) {
	v := p.player.Peek()
	if v == nil {
		return
	}
	if p.aim.Peek() == noAim && setRateInstant(v, r) {
		p.rateDirty = r != v.Rate()
		return
	}
	p.rateDirty = false
	v.SetRate(r)
}

func indexOf(all []float64, v float64) int {
	for i, x := range all {
		if x == v {
			return i
		}
	}
	return 0
}

// ToggleMute silences the video, or brings back the last level that was heard.
func (p *Page) ToggleMute() {
	if p.muted.Peek() {
		if p.volume.Peek() <= 0 {
			p.volume.Set(p.restore)
		}
		p.sound(false)
		return
	}
	p.sound(true)
}

// SetVolume sets the level. Silence follows it to zero and back.
func (p *Page) SetVolume(v float64) {
	p.volume.Set(clampF(v, 0, 1))
	p.sound(p.volume.Peek() <= 0)
}

func (p *Page) sound(muted bool) {
	p.muted.Set(muted)
	level := p.volume.Peek()
	if level > 0 {
		p.restore = level
	}
	if v := p.player.Peek(); v != nil {
		v.SetVolume(level).SetMuted(muted)
	}
	p.prefs.volume, p.prefs.muted = level, muted
	p.prefs.save()
}

// heard is the level as the ear has it. It follows in a binding.
func (p *Page) heard() float64 {
	if p.muted.Get() {
		return 0
	}
	return p.volume.Get()
}

// SetDanmaku shows or hides the comments and says which.
func (p *Page) SetDanmaku(on bool) {
	p.danmaku.Set(on)
	p.prefs.danmaku = on
	p.prefs.save()
	p.bars.say(p, on)
}

// ToggleDanmaku shows or hides the comments, saying which.
func (p *Page) ToggleDanmaku() { p.SetDanmaku(!p.danmaku.Peek()) }

// ToggleDanmakuPane opens or closes the comment layer's popover.
func (p *Page) ToggleDanmakuPane() {
	open := !p.danmakuOpen.Peek()
	p.closePanes()
	p.panelOpen.Set(false)
	if open {
		p.danmakuOpen.Set(true)
	}
}

// ToggleVideoSettings opens or closes the player's video settings popover.
func (p *Page) ToggleVideoSettings() {
	open := !p.settingsOpen.Peek()
	p.closePanes()
	p.panelOpen.Set(false)
	if open {
		p.settingsOpen.Set(true)
	}
}

func (p *Page) closePanes() {
	p.danmakuOpen.Set(false)
	p.settingsOpen.Set(false)
}

// SetDanmakuSettings changes the comment layer and keeps the choice.
func (p *Page) SetDanmakuSettings(s Settings) {
	s = s.clamped()
	p.settings.Set(s)
	p.prefs.settings = s
	p.prefs.save()
}

// SeekFraction goes to a share of the video, SeekBy moves by a time.
func (p *Page) SeekFraction(f float64) {
	if d := p.duration(); d > 0 {
		p.seek(fraction(d, clampF(f, 0, 1)))
	}
}

// SeekBy moves by delta, staying inside the video.
func (p *Page) SeekBy(delta time.Duration) {
	at := max(ui.Untrack(p.position)+delta, 0)
	if d := p.duration(); d > 0 {
		at = min(at, d)
	}
	p.seek(at)
}

func (p *Page) seek(at time.Duration) {
	if v := p.player.Peek(); v != nil {
		if off := at - p.aim.Peek(); p.aim.Peek() != noAim && off.Abs() < aimSlack {
			return // on its way there
		}
		p.resume = 0
		if !seekNear(v, at) {
			v.Seek(at)
		}
		p.lastPos = at
		p.take(at)
		p.ensureCommentWindows(at)
		p.stallAt = time.Time{}
	}
}

// TogglePanel opens or closes the pane of episodes.
func (p *Page) TogglePanel() {
	if p.mini.Peek() {
		return
	}
	p.panelOpen.Set(!p.panelOpen.Peek())
	p.closePanes()
}

// ToggleMini enters or leaves always-on-top mini-window playback.
func (p *Page) ToggleMini() { p.setMini(!p.mini.Peek()) }

// TogglePinned pins or unpins the player window above other windows.
func (p *Page) TogglePinned() { p.setPinned(!p.pinned.Peek()) }

// SyncPinned follows external changes to the window's pinned state.
func (p *Page) SyncPinned(on bool) { p.pinned.Set(on) }

func (p *Page) setPinned(on bool) {
	if on == p.pinned.Peek() {
		return
	}
	p.pinned.Set(on)
	if p.deps.SetPinned != nil {
		p.deps.SetPinned(on)
	}
}

// SyncMini follows the window if mini-window mode changed outside the view.
func (p *Page) SyncMini(on bool) { p.mini.Set(on) }

func (p *Page) setMini(on bool) {
	if on == p.mini.Peek() {
		return
	}
	if on {
		if p.cinema.Peek() {
			p.setCinema(false)
		}
		p.miniRestorePanel = p.panelOpen.Peek()
		p.panelOpen.Set(false)
		p.closePanes()
		p.mini.Set(true)
		if p.deps.SetMini != nil {
			p.deps.SetMini(true)
		}
		return
	}
	p.mini.Set(false)
	if p.deps.SetMini != nil {
		p.deps.SetMini(false)
	}
	if p.miniRestorePanel {
		p.miniRestorePanel = false
		p.panelOpen.Set(true)
	}
}

// SetSharpen turns GPU adaptive sharpening on or off and keeps the choice.
func (p *Page) SetSharpen(on bool) {
	p.sharpen.Set(on)
	p.prefs.sharpen = on
	p.prefs.save()
}

// ToggleSharpen turns GPU adaptive sharpening on or off and keeps the choice.
func (p *Page) ToggleSharpen() { p.SetSharpen(!p.sharpen.Peek()) }

// ToggleFullScreen takes the window in or out of full screen.
func (p *Page) ToggleFullScreen() {
	if p.mini.Peek() {
		p.setMini(false)
	}
	p.setCinema(!p.cinema.Peek())
}

// SyncFullScreen follows the window when the desktop changed it.
func (p *Page) SyncFullScreen(on bool) { p.cinema.Set(on) }

func (p *Page) setCinema(on bool) {
	p.cinema.Set(on)
	if p.deps.SetFullScreen != nil {
		p.deps.SetFullScreen(on)
	}
}

// Back leaves the player, and full screen with it.
func (p *Page) Back() {
	if p.mini.Peek() {
		p.setMini(false)
	}
	if p.cinema.Peek() {
		p.setCinema(false)
	}
	p.Close()
	if p.deps.Back != nil {
		p.deps.Back()
	}
}

// Close stops everything. It is safe to call twice.
func (p *Page) Close() {
	if !p.live {
		return
	}
	p.live = false
	p.stopBoost()
	p.pinned.Set(false)
	p.keepWithFrame(true)
	p.noteWatched()
	p.drop()
	p.cancelComments()
	p.waiting.Set(waitNone)
}

// escape closes what lies over the picture, then leaves.
func (p *Page) escape() {
	switch {
	case p.danmakuOpen.Peek() || p.settingsOpen.Peek():
		p.closePanes()
	case p.panelOpen.Peek():
		p.panelOpen.Set(false)
	case p.mini.Peek():
		p.setMini(false)
	case p.cinema.Peek():
		p.ToggleFullScreen()
	default:
		p.Back()
	}
}

// position is where the picture stands. It follows by quarter seconds in a
// binding, as duration and share do.
func (p *Page) position() time.Duration {
	at := p.shown()
	if aim := p.aim.Get(); aim != noAim && !arrived(at, aim) {
		return aim
	}
	if at == 0 && p.drew && p.lastPos > time.Second {
		return p.lastPos
	}
	return at
}

// shown is where the engine says the picture stands.
func (p *Page) shown() time.Duration {
	if p.playhead != nil {
		return p.playhead()
	}
	if v := p.player.Get(); v != nil {
		return v.Position()
	}
	return 0
}

func (p *Page) duration() time.Duration {
	if v := p.player.Get(); v != nil {
		return v.Duration()
	}
	return 0
}

func (p *Page) share() float64 {
	if p.scrubbing.Get() {
		return p.scrub.Get()
	}
	d := p.duration()
	if d <= 0 {
		return 0
	}
	return clampF(float64(p.position())/float64(d), 0, 1)
}

// keep writes down where the viewer stopped, for the shelf of titles left
// halfway.
func (p *Page) keep() { p.keepWithFrame(false) }

func (p *Page) keepWithFrame(withFrame bool) {
	episode, ok := p.current()
	if !ok || p.deps.Shelf == nil || p.title.Peek().Ref.IsZero() {
		return
	}
	resuming := p.resume > 0
	at, total := ui.Untrack(p.position), ui.Untrack(p.duration)
	if total <= 0 || resuming {
		// Nothing has played yet: the place kept before still stands.
		if old, ok := p.deps.Shelf.ProgressOf(p.title.Peek().Ref); ok && p.index.Peek() == episodes.Find(p.episodes, old.Episode) {
			at, total = old.Position, old.Duration
		}
	}
	d := p.title.Peek()
	p.kept = p.now()
	if err := p.deps.Shelf.Record(library.Progress{Media: d.Ref, Title: d.Title, PosterURL: d.PosterURL,
		Episode: episode, Position: at, Duration: total}); err != nil {
		log.Printf("player_progress_failed: %v", err)
	}
	if !withFrame || p.deps.SaveFrame == nil || resuming {
		return
	}
	v := p.player.Peek()
	if v == nil || !ui.Untrack(v.Ready) {
		return
	}
	grab := p.capture
	if grab == nil {
		grab = captureFrame
	}
	// Pass the engine's actual current time rather than the resolved progress
	// position (which may reflect an unlanded seek target or previous session).
	shownAt := ui.Untrack(p.shown)
	if img := grab(v, shownAt); img != nil {
		p.deps.SaveFrame(d.Ref, img)
	} else {
		log.Printf("player_exit_frame_unavailable ref=%s ep=%s at=%s", d.Ref, episode.ID, shownAt)
	}
}

// keepPlace has the next stream of this episode start where this one stands.
func (p *Page) keepPlace() {
	if at := ui.Untrack(p.position); at > 0 {
		p.resume = at
	}
}

// noteWatched marks the episode once it has been watched through. Opening one
// says nothing about whether it was seen.
func (p *Page) noteWatched() {
	item, ok := p.itemAt(p.index.Peek())
	if !ok || p.deps.Watch == nil || p.watched.Peek()[item.Key()].Finished {
		return
	}
	total := ui.Untrack(p.duration)
	v := p.player.Peek()
	if !(v != nil && ui.Untrack(v.Ended)) && (total <= 0 || ui.Untrack(p.position) < fraction(total, watchThrough)) {
		return
	}
	ref, watch := p.title.Peek().Ref, p.deps.Watch
	if !watch.Note(ref, item.Key(), total, true, p.now()) {
		return
	}
	p.watched.Set(watch.Seen(ref))
	go func() {
		if err := watch.Save(); err != nil {
			log.Printf("watch_record_failed: %v", err)
		}
	}()
}

func fraction(d time.Duration, f float64) time.Duration { return time.Duration(float64(d) * f) }

func clampF(v, low, high float64) float64 { return min(max(v, low), high) }
