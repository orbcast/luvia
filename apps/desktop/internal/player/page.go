// Package player is the playback screen: a video stage resolved from a source
// rule, its overlay controls, and a now-playing side panel listing episodes and
// playback lines. It records progress to the local library and owns no video of
// its own beyond the system player it opens.
package player

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"

	"luvia/apps/desktop/internal/danmaku"
	"luvia/apps/desktop/internal/episodes"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/videocache"
	"luvia/apps/desktop/internal/watchlog"
)

const requestTimeout = 30 * time.Second

// firstFrameTimeout bounds how long an opened stream may hold the stage without
// a picture. An engine that never delivers its first frame reports no error of
// its own, so the stage is the one that has to give up on the line and let the
// next one try; the wait is short because nothing is playing yet and the viewer
// is looking at a black stage. It also bounds an open that never returns, which
// is the same wait with no player to look at.
const firstFrameTimeout = 7 * time.Second

// stallTimeout bounds how long a picture that came may stand still before it is
// taken for the same stall. It is the longer of the two waits: a stream that
// already drew is given the time a mid-film buffer needs, because giving up on
// it costs the viewer their place.
const stallTimeout = 10 * time.Second

var (
	errNoSource = errors.New("no source rule is configured")
	errNoFrame  = errors.New("the stream opened but gave no picture")
	errNoURL    = errors.New("the line gave no address")
)

// notice classifies the failure a toolbar or panel reports.
type notice int

const (
	noticeNone notice = iota
	noticeUnavailable
	noticeUnsupported
	noticeAccessKey
	noticeUnreachable
	noticeFailed
	noticeNoFrame
)

// noticeFor names the notice a failure earns from the kind the source gave it,
// so the stage says what the reader can do instead of quoting upstream. A
// failure with no kind keeps the engine's own words: it comes from a rule that
// describes its requests wrongly, and that diagnostic is the useful part.
func noticeFor(err error) notice {
	kind, ok := source.KindOf(err)
	if !ok {
		return noticeNone
	}
	switch kind {
	case source.ErrMissingCredential, source.ErrUnauthorized:
		// A key the machine has no value for and one the upstream refused are
		// the same fix from here: the reader adds or renews the key.
		return noticeAccessKey
	case source.ErrNetwork, source.ErrTimeout, source.ErrRateLimited:
		return noticeUnreachable
	case source.ErrNoPlayableLine:
		return noticeUnavailable
	case source.ErrUnsupported:
		return noticeUnsupported
	}
	return noticeNone
}

// commentWhy says why the layer over the picture carries what it carries.
type commentWhy int

const (
	// commentLoading is the state before the first answer arrives.
	commentLoading commentWhy = iota
	// commentReady means the layer has comments to draw.
	commentReady
	// commentNoMatch means nothing outside looked like this title.
	commentNoMatch
	// commentNoEpisode means the title was found but not this episode.
	commentNoEpisode
	// commentEmpty means the episode carries no comments of its own.
	commentEmpty
	// commentFailed means the lookup could not be completed.
	commentFailed
	// commentUnsupported means neither the rule nor a lookup offers comments.
	commentUnsupported
)

// Deps are the collaborators the player reads and calls. OpenVideo is injectable
// so tests can run without a system media framework; production uses video.OpenURL.
type Deps struct {
	Source source.Source
	// Danmaku finds comments for a title on a site that pins them to a moment.
	// A source rule's own comments are usually reviews with no moment at all,
	// which cannot cross the picture; this is what feeds that layer when it is
	// set. A nil lookup leaves the layer to the rule's comments alone.
	Danmaku   danmaku.Source
	Library   *library.Store
	Images    *media.Loader
	Cache     *videocache.Cache
	Run       func(func())
	OnBack    func()
	OpenVideo func(string) (*ui.VideoPlayer, error)
	// SetFullScreen takes the window in and out of full screen. The picture
	// fills the window either way; the player's full-screen button hands the
	// screen back by asking the window for it, not by hiding its own chrome.
	SetFullScreen func(bool)
	// SettingsPath is where the comment layer's settings are kept: every change
	// is written there, and the player opens with what was written. An empty
	// path keeps them for the session only.
	SettingsPath string
	// WatchPath is where the videos a viewer has been through are kept, keyed by
	// what a video is rather than where it sits, so the marks survive a line
	// switch. An empty path keeps them for the session only.
	WatchPath string
}

// Page is the player state. Everything here is touched on the main thread.
type Page struct {
	deps Deps

	detail      source.Detail
	episodes    []source.Episode
	index       int
	lineID      string
	appliedLine string
	// passed are the lines this episode opened without a picture, which the next
	// resolve skips, so the viewer is not shown the same failure twice.
	passed []string
	// lastFailure is what the engine said about the line it failed on, which the
	// stage reports when no other line answers the episode.
	lastFailure error

	player   *ui.VideoPlayer
	playback source.Playback

	// opened and buffered time the two waits a viewer sits through: the line
	// being resolved, and the engine holding a stream it has opened but not yet
	// drawn. The stage reports how long they last and the cache how fast the
	// bytes are coming. A wait after the picture came is timed from stallAt.
	opened   time.Time
	buffered time.Time

	// firstFrameLogged ensures player_first_frame is logged once per open.
	firstFrameLogged bool

	// stallAt is when the playhead of a stream that already drew was last seen
	// to move, and stallPos where it stood then. They are zero until the stage
	// sees that stream at all, and a stream that stands still past them is the
	// same stall as one that never drew: the engine will not say so by itself,
	// so the stage is what says it.
	stallAt  time.Time
	stallPos time.Duration

	// openSeq is the open the page last asked for, on its own thread: a stream
	// that opened for an earlier one is closed rather than taken up.
	openSeq uint64

	loading bool
	err     error
	notice  notice
	started bool
	gen     uint64

	playing      bool
	muted        bool
	volume       float64
	restore      float64 // level to return to when unmuting
	rate         float64
	showSubtitle bool
	danmaku      bool
	// danmakuSettings is the comment layer's own setup, which outlives the
	// player, and danmakuOpen keeps its box unfolded while it is adjusted.
	danmakuSettings Settings
	// danmakuSet is true once the settings are a real choice, whether loaded
	// from the file or made in the controls. A page built for a test, or a
	// player whose file could not be read, starts with the defaults instead of
	// a zero value that would draw no lanes at all.
	danmakuSet  bool
	danmakuOpen bool
	// danmakuDirty is set by the controls while the viewer is changing a
	// setting, and cleared when the page has written it out, so a dragged
	// slider writes the file once it settles instead of at every step.
	danmakuDirty bool
	// prefsDirty tracks changes to volume, mute, or danmaku enabled state.
	prefsDirty bool
	// danmakuToast tracks brief feedback when danmaku is toggled.
	danmakuToastAt time.Time
	danmakuToastOn bool
	comments       []source.Danmaku
	commentGen     uint64
	// layer is where the layer over the picture believes the playhead is, which
	// is between the samples the player gives, so a comment glides on every
	// frame instead of stepping on each one. It is set aside while the picture
	// is paused or the layer off, because neither is a straight run of time.
	layer layerClock
	// commentWhy says why the layer over the picture is empty, so the layer
	// can name the reason instead of reading as a broken player.
	commentWhy commentWhy
	// danmakuTried says the lookup for this episode has come back: before that
	// the layer is not empty, it is still being filled, and a viewer who asked
	// for it early is owed a wait rather than an answer.
	danmakuTried bool
	panelHidden  bool
	cinema       bool
	expanded     bool
	// items is the episode list as the titles read it, and reading is what that
	// list turned out to be: a run of numbers, a set of issues, or a list of
	// topics. Both are made once per open and per line, so no frame parses the
	// titles again.
	items   []episodes.Item
	reading episodes.Reading
	// panelChoice is how the viewer last asked each title to be read, keyed by
	// the title's reference, and panelDirty says the file needs writing.
	panelChoice map[string]PanelChoice
	panelDirty  bool
	// panelSearch, panelKind, panelSegment, scrollTo and open are the panel's
	// own place: what was typed into the filter, which kind it keeps, which
	// block of a long run is shown, which issue was asked for, and which issues
	// the viewer unfolded.
	panelSearch  string
	panelKind    int
	panelSegment int
	scrollTo     int
	open         map[int]bool
	// viewOpen is the panel's menu of ways to read the show, which stays open
	// only while the viewer is picking one.
	viewOpen bool
	// lineScroll is how far the row of playback lines has been scrolled
	// sideways. A title mirrored on a dozen sites offers more sources than the
	// panel holds, and the row runs them under a sideways scroll rather than
	// past its edge.
	lineScroll ui.ScrollState
	// watch is the log of videos seen, and watched is this title's part of it as
	// of the last read, so a frame asks a map instead of the file.
	watch       *watchlog.Log
	watched     map[string]watchlog.Entry
	scrub       float64 // 0..1 while the viewer drags the track
	scrubbing   bool
	scrubHandle ui.Handle
	scrubW      float32
	redrawMu    sync.Mutex
	redraw      func()
	// chromeHidden is the stage's chrome state: true while the bars are away.
	// chromeAt is when they last had activity, and chromePlayed is the playhead
	// they last saw move, so a stream still opening never counts its wait as
	// idle viewing. The pointer fields are what the current frame saw, so bars
	// hidden on one frame come back on the frame the pointer moves.
	chromeHidden      bool
	chromeAt          time.Time
	chromePlayed      time.Duration
	chromePlayedSet   bool
	pointerMoved      bool
	pointerOverChrome bool
	pointerX          float32
	pointerY          float32
	pointerSeen       bool
	// now reads the monotonic clock the layer is timed by; a test puts its own
	// here so it can walk time frame by frame instead of sleeping.
	now func() time.Time
	// playhead is where the picture stands, when the stream that plays it cannot
	// be asked: a test's own players hold their playhead still, and the bars hide
	// by whether this one moves. A nil playhead reads the player's.
	playhead func() time.Duration
}

var rates = []float64{1, 1.25, 1.5, 2, 0.75, 0.5}
var orderedRates = []float64{0.5, 0.75, 1, 1.25, 1.5, 2}

// defaultVolume is the level a new player starts with: playback opens unmuted
// at this level unless the viewer muted or changed it previously.
const defaultVolume = 0.7

// New prepares the player. Call Open with a title and episode to start it.
func New(deps Deps) *Page {
	if deps.Run == nil {
		deps.Run = mygo.RunOnMain
	}
	if deps.OpenVideo == nil {
		deps.OpenVideo = video.OpenURL
	}
	vol, muted, danmakuOn := defaultPlayerPrefs()
	settings, panels, prefs, ok := loadPlayerState(deps.SettingsPath)
	if ok {
		if prefs.Volume != nil {
			vol = clampF(*prefs.Volume, 0, 1)
		}
		if prefs.Muted != nil {
			muted = *prefs.Muted
		}
		if prefs.DanmakuEnabled != nil {
			danmakuOn = *prefs.DanmakuEnabled
		}
	}
	restore := vol
	if restore <= 0 {
		restore = defaultVolume
	}
	p := &Page{
		deps:            deps,
		index:           -1,
		muted:           muted,
		volume:          vol,
		restore:         restore,
		rate:            1,
		playing:         true,
		danmaku:         danmakuOn,
		danmakuSettings: settings,
		panelChoice:     panels,
		now:             time.Now,
	}
	p.watch = watchlog.Open(deps.WatchPath)
	if deps.Images != nil {
		deps.Images.SetChanged(func() { p.invalidate() })
	}
	return p
}

// SetSource updates the source the player resolves episodes and lines from.
func (p *Page) SetSource(src source.Source) {
	if src != nil {
		p.deps.Source = src
	}
}

// Open resets the player to the chosen episode and resolves it.
func (p *Page) Open(detail source.Detail, list []source.Episode, index int) {
	p.OpenWithLine(detail, list, index, "")
}

// OpenWithLine resets the player to the chosen episode and preferred playback line.
func (p *Page) OpenWithLine(detail source.Detail, list []source.Episode, index int, lineID string) {
	p.cancelOpen()
	p.releasePlayer()
	p.detail, p.episodes, p.index = detail, list, index
	p.lineID, p.appliedLine, p.playback = lineID, "", source.Playback{}
	p.passed, p.lastFailure = nil, nil
	p.loading, p.err, p.notice, p.started = false, nil, noticeNone, false
	// Keep the viewer's volume, mute, and danmaku preferences across episodes
	// and titles instead of resetting them on every open.
	p.playing, p.showSubtitle, p.panelHidden, p.cinema = true, false, true, false
	p.expanded, p.scrub, p.scrubbing = false, 0, false
	p.danmakuOpen = false
	p.items = episodes.Parse(p.episodes)
	p.reading = episodes.Read(p.items)
	p.panelSearch, p.panelKind, p.panelSegment, p.scrollTo, p.open = "", 0, 0, 0, nil
	p.viewOpen = false
	p.watched = p.watch.Seen(p.detail.Ref)
	p.Start()
}

// Start resolves the current episode once.
func (p *Page) Start() {
	if p.started || len(p.episodes) == 0 {
		return
	}
	p.started = true
	p.resolve()
}

func (p *Page) current() (source.Episode, bool) {
	if p.index < 0 || p.index >= len(p.episodes) {
		return source.Episode{}, false
	}
	return p.episodes[p.index], true
}

func (p *Page) resolve() {
	if p.deps.Source == nil {
		p.err, p.loading = errNoSource, false
		p.invalidate()
		return
	}
	episode, ok := p.current()
	if !ok {
		return
	}
	p.gen++
	gen := p.gen
	src := p.deps.Source
	line := p.lineID
	// The lines this resolve abandons are passed over by the one that takes
	// over, for the rest of the episode: they already gave no picture.
	passed := p.passed
	known := p.playback
	p.loading, p.err, p.notice = true, nil, noticeNone
	p.opened, p.buffered, p.firstFrameLogged = time.Now(), time.Time{}, false
	resolveStart := p.opened
	p.invalidate()
	p.cancelOpen()
	openSeq := p.openSeq
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		// The line the page asked for is resolved, unless the page is passing one
		// over: the lines it already knows are enough to pick the next.
		playback := known
		var err error
		if line != "" || len(passed) == 0 {
			playback, err = src.Resolve(ctx, episode, line)
			if source.IsKind(err, source.ErrNotFound) && line != "" {
				// A line id is bound to one episode's listing, so the line the
				// previous episode was watched on is gone here. Falls back to the
				// episode's own default line instead of failing the switch.
				playback, err = src.Resolve(ctx, episode, "")
				line = ""
			}
		}
		if err == nil && (len(passed) > 0 || !mediaOffers(ctx, probeTarget{url: playback.URL, headers: playback.Headers})) {
			// Some lines answer with a poster image or an empty address while
			// claiming mp4, and one may have just opened without a picture. Their
			// URLs often look plain, so the next line that answers with media
			// takes over, so the viewer sees a picture instead of buffering
			// forever.
			if passesOver(passed, playback.Line.ID) {
				playback = source.Playback{Lines: playback.Lines}
			}
			playback, err = firstPlayable(ctx, src, episode, playback, passed)
		}
		p.deps.Run(func() {
			if gen != p.gen {
				return
			}
			p.loading = false
			log.Printf("player_resolve_done ref=%s ep=%s err=%v elapsed=%s", p.detail.Ref, episode.ID, err, time.Since(resolveStart).Round(time.Millisecond))
			if err != nil {
				p.err, p.notice = err, noticeFor(err)
				p.releasePlayer()
				p.invalidate()
				return
			}
			if playback.URL == "" && len(passed) > 0 {
				// No other line answered: the lines that gave no picture are the
				// episode's last word, and the stage says what the engine said about
				// them, or that they drew none. The lines stay in the panel, so a
				// viewer can pick another one by hand.
				p.playback = playback
				p.reportFailure()
				return
			}
			p.playback = playback
			p.appliedLine = playback.Line.ID
			// The selector names the line the picture came from, whatever was
			// asked for: a source that answers on another line (its ids moved
			// on, or the line it was asked for now serves a neighbour) would
			// otherwise leave the panel pointing at a line that is not playing.
			p.lineID = playback.Line.ID
			p.record(episode, playback)
			p.loadComments(episode, gen)
			p.warmNext(episode, line, gen)
			// The stream opens off this thread: an engine that opened and never
			// drew would otherwise hold the page, and the wait it owes the viewer
			// would never be drawn at all. The address it opens is worked out
			// here, so the goroutine is handed a string instead of reaching into
			// the page for the cache and the opener.
			url := p.streamURL(playback.URL, playback.Headers)
			open, run := p.deps.OpenVideo, p.deps.Run
			go func() {
				openStart := time.Now()
				system, err := openStream(url, open)
				log.Printf("player_open_done ref=%s err=%v elapsed=%s", episode.Media, err, time.Since(openStart).Round(time.Millisecond))
				run(func() { p.takePlayer(system, err, openSeq) })
			}()
			p.invalidate()
		})
	}()
}

// warmNext warms the cache for the episode a viewer is most likely to open
// next, in the background, so switching to it starts on stored bytes instead of
// a cold fetch. The episode is resolved on the line just used, which is the line
// the viewer would pick for it; only its leading segments are fetched. A viewer
// who has already moved on is not warmed for: the generation they moved past
// means the episode they left is no longer what comes next.
func (p *Page) warmNext(current source.Episode, line string, gen uint64) {
	if p.deps.Cache == nil || p.deps.Source == nil {
		return
	}
	// The episode and the line are worked out here on the main thread: the
	// goroutine starts from values it was handed, and asks the page nothing.
	next, ok := p.adjacent(current, 1)
	if !ok {
		return
	}
	src, cache, run := p.deps.Source, p.deps.Cache, p.deps.Run
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		playback, err := src.Resolve(ctx, next, line)
		if err != nil {
			return
		}
		// The generation is read in the callback, never before it: gen is the
		// page's own counter and only the main thread reads it.
		run(func() {
			if gen != p.gen {
				return
			}
			cache.PrefetchWithHeaders(playback.URL, playback.Headers)
		})
	}()
}

// adjacent returns the episode offset away from current, matched by identity
// rather than by the page's own index, because current may be the episode the
// player was told to open.
func (p *Page) adjacent(current source.Episode, offset int) (source.Episode, bool) {
	for i, episode := range p.episodes {
		if episode.ID != current.ID || episode.Media != current.Media {
			continue
		}
		if i+offset < 0 || i+offset >= len(p.episodes) {
			return source.Episode{}, false
		}
		return p.episodes[i+offset], true
	}
	return source.Episode{}, false
}

// openStream starts a system player for url with open, off the page's thread,
// which the engine may take long to return from, or never return from at all. It
// returns what open gave, for the page's thread to take up with takePlayer.
//
// It takes the opener rather than the page so the goroutine that runs it holds
// nothing of the page: the page is main-thread state, and an address that came
// back empty is the one failure this side can raise on its own.
func openStream(url string, open func(string) (*ui.VideoPlayer, error)) (*ui.VideoPlayer, error) {
	if url == "" {
		return nil, errNoURL
	}
	return open(url)
}

// streamURL is the address the engine is asked for: the source's own, routed
// through the cache when one is set, together with the headers the address has
// to be fetched with. A signed CDN rejects the cache's own request as readily as
// the player's, so the cache is handed them once, when the address is
// registered; the HLS references it rewrites inherit them from there. It is
// worked out on the main thread, so the goroutine that opens the stream carries
// no reference to the page with it.
func (p *Page) streamURL(url string, headers map[string]string) string {
	if url == "" {
		return ""
	}
	if p.deps.Cache != nil {
		url = p.deps.Cache.ProxyURLWithHeaders(url, headers)
	}
	return url
}

// takePlayer takes up the stream open started for the open of seq, or drops it
// when the page has moved on to another one, or closed: its player would
// otherwise play a stream nobody asked for, and never be closed.
func (p *Page) takePlayer(system *ui.VideoPlayer, err error, seq uint64) {
	if seq != p.openSeq {
		if system != nil {
			system.Close()
		}
		return
	}
	p.releasePlayer()
	if err != nil {
		// An engine that refused the stream gives way to another line, as one
		// that opened and drew nothing does: the failure is the stage's word only
		// once no other line answers.
		p.lastFailure = err
		if !p.RetryOtherLine() {
			p.reportFailure()
		}
		return
	}
	// The wait the stage shows is the stream's: it started when opening did, and
	// the engine holds it until it draws.
	p.buffered = time.Now()
	p.player = system
	system.SetVolume(p.volume)
	system.SetRate(p.rate)
	system.SetMuted(p.muted)
	if p.playing {
		system.Play()
	} else {
		system.Pause()
	}
	p.invalidate()
}

// Close cancels any in-flight resolve or stream open, releases the active
// system player, and flushes pending settings. It is safe to call more than
// once or on nil.
func (p *Page) Close() {
	if p == nil {
		return
	}
	p.gen++
	p.loading = false
	p.cancelOpen()
	p.releasePlayer()
	p.flushSettings()
}

// cancelOpen tells the open in flight, if any, that the page no longer wants
// the stream it started: its player is closed when its open returns.
func (p *Page) cancelOpen() { p.openSeq++ }

func (p *Page) releasePlayer() {
	if p.player != nil {
		p.player.Close()
		p.player = nil
	}
	p.buffered = time.Time{}
	p.stallAt, p.stallPos = time.Time{}, 0
}

// watchEngine reports what the engine of the current stream failed at: an error
// it raised, a stream that held the stage without a picture for longer than an
// opening may take, or one that drew and then stopped moving for as long. All
// three become the stage's own error, which is the one thing a viewer can see,
// close and try again from. An engine that waits for data without ever drawing,
// or without ever moving again, is the same stall as one that never reports
// anything: neither will wake the page again on its own, so the stage is what
// says so.
func (p *Page) watchEngine() {
	if p.player == nil {
		return
	}
	if err := p.player.Err(); err != nil {
		ep := ""
		if episode, ok := p.current(); ok {
			ep = episode.ID
		}
		log.Printf("player_engine_error ref=%s ep=%s line=%s err=%v", p.detail.Ref, ep, p.appliedLine, err)
		p.lastFailure = err
		if !p.RetryOtherLine() {
			p.reportFailure()
		}
		return
	}
	if p.player.Ready() {
		if !p.firstFrameLogged {
			p.firstFrameLogged = true
			openToFrame := time.Duration(0)
			if !p.buffered.IsZero() {
				openToFrame = time.Since(p.buffered).Round(time.Millisecond)
			}
			log.Printf("player_first_frame ref=%s open_to_frame=%s total=%s", p.detail.Ref, openToFrame, time.Since(p.opened).Round(time.Millisecond))
		}
		if !p.stalled() {
			return
		}
	} else if p.buffered.IsZero() || time.Since(p.buffered) < firstFrameTimeout {
		return
	}
	// A line that opened without a picture, or that stopped giving them, gives
	// way to the next one. The stage is told so only when no line answers, which
	// is what the wait's last resort leaves the viewer with.
	p.lastFailure = nil
	if !p.RetryOtherLine() {
		p.reportFailure()
	}
}

// standing reports whether the playhead of a stream that drew has stood still
// since the stage last looked, recording where it stood. It is the only sign an
// engine gives that it has nothing to give: it goes on calling the stream
// buffering long after the picture moves again, and goes on calling it playing
// while the picture stands still, so neither of its own words is worth the wait
// marker. A stream whose playhead reaches its end played out rather than stood
// still, and one a viewer paused stands still by choice, so neither is one.
func (p *Page) standing() bool {
	if p.player == nil || !p.player.Ready() || !p.player.Playing() {
		return false
	}
	at := p.position()
	if total := p.duration(); total > 0 && at >= total {
		return false
	}
	if p.stallAt.IsZero() || at != p.stallPos {
		p.stallAt, p.stallPos = time.Now(), at
		return false
	}
	return true
}

// stalled reports whether the playhead of a stream that drew has stood still for
// longer than a wait may take, which the engine will not say by itself.
func (p *Page) stalled() bool {
	return p.standing() && time.Since(p.stallAt) >= stallTimeout
}

// RetryOtherLine gives up on the line the episode opened and moves it to the
// next one that answers with media, for a stream that failed or gave no picture.
// When the episode has no other line, the stage reports what the engine said
// about this one, or that it drew no picture. It reports whether it acted, which
// it cannot when no line is known yet.
func (p *Page) RetryOtherLine() bool {
	line := p.lineID
	if line == "" {
		line = p.appliedLine
	}
	if line == "" || passesOver(p.passed, line) {
		return false
	}
	// The lines are copied out: a resolve in flight holds the slice it was
	// handed, and must not see this one grow under it.
	passed := append(append([]string(nil), p.passed...), line)
	p.passed = passed
	// The stream that failed goes with its line: kept, the stage would see it
	// fail again on the next frame, and ask for another line every time.
	p.releasePlayer()
	if !p.offersAnotherLine(passed, line) {
		p.reportFailure()
		return true
	}
	p.lineID = ""
	p.started = false
	p.Start()
	return true
}

// offersAnotherLine reports whether the episode has a line left to try, past the
// ones it already gave up on.
func (p *Page) offersAnotherLine(passed []string, line string) bool {
	for _, offered := range p.playback.Lines {
		if offered.ID == "" || offered.ID == line || passesOver(passed, offered.ID) {
			continue
		}
		return true
	}
	return false
}

// reportFailure puts the failure on the stage in the engine's own words, or as a
// stream that gave no picture when the engine said nothing. It is the last word
// once no line is left to try.
func (p *Page) reportFailure() {
	p.releasePlayer()
	if p.lastFailure != nil {
		// An open that failed with a classified source error says what the
		// reader can do about it; anything else is the engine's own failure,
		// which the stage names rather than quotes.
		if why := noticeFor(p.lastFailure); why != noticeNone {
			p.notice, p.err = why, p.lastFailure
		} else {
			p.notice, p.err = noticeFailed, p.lastFailure
		}
	} else {
		p.notice, p.err = noticeNoFrame, errNoFrame
	}
	ep := ""
	if episode, ok := p.current(); ok {
		ep = episode.ID
	}
	log.Printf("player_playback_failed ref=%s ep=%s line=%s notice=%d err=%v", p.detail.Ref, ep, p.appliedLine, p.notice, p.err)
	p.invalidate()
}

// watchOpening reports an open that has held the stage longer than an opening
// may take, the one wait the engine cannot report on: its open has not returned,
// so there is no player yet, and nothing else would end the wait. It says so and
// reports whether it did.
func (p *Page) watchOpening() bool {
	if p.player != nil || p.buffered.IsZero() {
		return false
	}
	if time.Since(p.buffered) < firstFrameTimeout {
		return false
	}
	p.notice, p.err = noticeNoFrame, errNoFrame
	p.cancelOpen()
	p.invalidate()
	return true
}

// record keeps the viewer's place in the library for the continue row.
func (p *Page) record(episode source.Episode, playback source.Playback) {
	if p.deps.Library == nil {
		return
	}
	_ = p.deps.Library.RecordProgress(library.Progress{
		Media: p.detail.Ref, Title: p.detail.Title, PosterURL: p.detail.PosterURL,
		Episode: episode, UpdatedAt: time.Now().UTC(),
	})
	_ = playback
}

// TogglePlay pauses or resumes the video.
func (p *Page) TogglePlay() {
	p.playing = !p.playing
	if p.player != nil {
		if p.playing {
			p.player.Play()
		} else {
			p.player.Pause()
		}
	}
	p.invalidate()
}

// SeekFraction jumps to a fraction of the video.
func (p *Page) SeekFraction(f float64) {
	if p.player == nil {
		return
	}
	d := p.player.Duration()
	if d <= 0 {
		return
	}
	p.player.Seek(time.Duration(float64(d) * clampF(f, 0, 1)))
}

// SelectEpisode switches to episode i, resolving it.
func (p *Page) SelectEpisode(i int) {
	if i < 0 || i >= len(p.episodes) || i == p.index {
		return
	}
	// What the viewer watched of the episode they leave is written before the
	// player that could tell it is taken down.
	p.noteProgress()
	p.index = i
	p.playback = source.Playback{}
	p.comments, p.commentWhy = nil, commentLoading
	p.notice, p.err = noticeNone, nil
	// The previous episode's engine is taken down with its own picture, so the
	// wait that follows starts from an empty stage instead of the last frame.
	p.playing = true
	p.started = false
	p.buffered = time.Time{}
	p.releasePlayer()
	p.Start()
}

func (p *Page) Next()     { p.step(1) }
func (p *Page) Previous() { p.step(-1) }

// step moves through the run the panel offers, which is the source's own order
// until a kind is kept, and the kept kind's order after that.
func (p *Page) step(offset int) {
	if kind := p.kindValue(); kind != kindEvery {
		if target, ok := p.stepKind(kind, offset); ok {
			p.SelectEpisode(target)
		}
		return
	}
	p.SelectEpisode(p.index + offset)
}

// stepKind finds the next or previous episode of one kind, walking the source's
// order so a filtered run still follows the order the source gave.
func (p *Page) stepKind(kind episodes.Kind, offset int) (int, bool) {
	for i := p.index + offset; i >= 0 && i < len(p.episodes); i += offset {
		item, ok := p.itemAt(i)
		if !ok || item.Kind != kind {
			continue
		}
		return i, true
	}
	return 0, false
}

// SelectLine re-resolves the current episode on another playback line.
func (p *Page) SelectLine(id string) {
	if id == "" || id == p.lineID {
		return
	}
	p.lineID = id
	p.started = false
	p.Start()
}

// applyLine resolves the line the viewer just picked, once its bound value has
// changed. The view calls it after the line selector updates.
func (p *Page) applyLine() {
	if p.lineID == "" || p.lineID == p.appliedLine {
		return
	}
	p.appliedLine = p.lineID
	p.panelSegment = 0
	p.started = false
	p.Start()
}

// pickLine is the line chip in the panel: it records the choice the way the
// applied line does, so the next frame resolves that line's episodes and the
// watched log still matches them by what each video is.
func (p *Page) pickLine(id string) {
	if id == "" || id == p.lineID {
		return
	}
	p.lineID = id
	p.applyLine()
	p.invalidate()
}

// CycleRate steps playback speed through the offered rates.
func (p *Page) CycleRate() {
	next := rates[0]
	for i, r := range rates {
		if r == p.rate {
			next = rates[(i+1)%len(rates)]
			break
		}
	}
	p.rate = next
	if p.player != nil {
		p.player.SetRate(next)
	}
	p.invalidate()
}

// StepRate moves playback speed down (delta < 0) or up (delta > 0) along orderedRates.
func (p *Page) StepRate(delta int) {
	idx := 2 // 1x default
	for i, r := range orderedRates {
		if r == p.rate {
			idx = i
			break
		}
	}
	idx += delta
	if idx < 0 {
		idx = 0
	}
	if idx >= len(orderedRates) {
		idx = len(orderedRates) - 1
	}
	p.rate = orderedRates[idx]
	if p.player != nil {
		p.player.SetRate(p.rate)
	}
	p.invalidate()
}

// ToggleMute mutes or unmutes the video. Unmuting a slider left at zero brings
// the level back to the last audible one, so the speaker always restores sound.
func (p *Page) ToggleMute() {
	if p.muted {
		p.muted = false
		if p.volume <= 0 {
			level := p.restore
			if level <= 0 {
				level = defaultVolume
			}
			p.volume = clampF(level, 0, 1)
		}
	} else {
		p.muted = true
		if p.volume > 0 {
			p.restore = p.volume
		}
	}
	if p.player != nil {
		p.player.SetVolume(p.volume)
		p.player.SetMuted(p.muted)
	}
	p.prefsDirty = true
	p.invalidate()
}

// SetVolume applies the volume the viewer picks in the slider. The slider owns
// the level only: silence follows the level, and the speaker stays the one place
// that mutes and restores sound.
func (p *Page) SetVolume(v float64) {
	p.volume = clampF(v, 0, 1)
	if p.volume > 0 {
		p.muted = false
		p.restore = p.volume
	} else {
		p.muted = true
	}
	if p.player != nil {
		p.player.SetVolume(p.volume)
		p.player.SetMuted(p.muted)
	}
	p.prefsDirty = true
	p.invalidate()
}

// Audible reports whether sound is playing at all: the speaker dims both when it
// was silenced and when the slider sits at zero.
func (p *Page) Audible() bool { return !p.muted && p.volume > 0 }

// Muted reports whether the video was silenced from the speaker.
func (p *Page) Muted() bool { return p.muted }

// Volume reports the level the track beside the speaker holds.
func (p *Page) Volume() float64 { return p.volume }

// Episode is the position of the episode on screen in the source's own list.
func (p *Page) Episode() int { return p.index }

// ToggleDanmaku shows or hides the comment layer over the picture, saves the
// preference, and displays a brief confirmation toast.
func (p *Page) ToggleDanmaku() {
	p.danmaku = !p.danmaku
	p.danmakuToastOn = p.danmaku
	p.danmakuToastAt = p.clockNow()
	p.prefsDirty = true
	p.invalidate()
}

// Rate reports the current playback rate multiplier.
func (p *Page) Rate() float64 { return p.rate }

// Playing reports whether playback is active.
func (p *Page) Playing() bool { return p.playing }

// SelectedLine returns the currently active or requested playback line ID.
func (p *Page) SelectedLine() string { return p.lineID }

// Title returns the currently loaded title metadata.
func (p *Page) Title() source.Detail { return p.detail }

// EpisodeLabel returns the formatted label for the active episode.
func (p *Page) CurrentEpisodeTitle() string {
	if ep, ok := p.current(); ok {
		return ep.Title
	}
	return ""
}

// DanmakuOn reports whether the layer is drawing comments over the picture.
func (p *Page) DanmakuOn() bool { return p.danmaku }

// DanmakuOpen reports whether the layer's settings are unfolded.
func (p *Page) DanmakuOpen() bool { return p.danmakuOpen }

// SetDanmakuOpen unfolds or folds the layer's settings, which stay open while
// the viewer adjusts them so the picture answers each change at once.
func (p *Page) SetDanmakuOpen(open bool) {
	p.danmakuOpen = open
	p.invalidate()
}

// DanmakuSettings returns a copy of the layer's settings for the view.
func (p *Page) DanmakuSettings() Settings { return p.danmakuSettings }

// SetClock gives the comment layer the clock it times itself by, which a test
// moves on by hand: the layer carries the playhead across the frames between the
// player's reports, and that pace is only readable if the test owns the clock.
func (p *Page) SetClock(now func() time.Time) {
	if now == nil {
		p.now = time.Now
		return
	}
	p.now = now
}

// SetPlayhead stands the picture where read says, whatever the stream reports.
// A test's player holds its playhead at zero, and the stage's bars hide by
// whether the picture moves under them, so a test that walks a playing picture
// has to own where it stands as well as the clock. A nil read gives the
// player's own playhead back.
func (p *Page) SetPlayhead(read func() time.Duration) {
	p.playhead = read
}

// SetDanmakuSettings takes the settings the viewer just changed, fits them to
// the range the controls offer, draws the layer with them and keeps them for
// the next episode. Writing is small and happens on a change, not per frame.
func (p *Page) SetDanmakuSettings(s Settings) {
	p.danmakuSettings = s.clamped()
	p.danmakuDirty = true
	p.invalidate()
}

// editDanmakuSettings changes the settings in place and marks them to be
// written. The controls use it while the viewer is still dragging, so the
// picture answers at once and the file is written once the drag has settled.
func (p *Page) editDanmakuSettings(change func(*Settings)) {
	change(&p.danmakuSettings)
	p.danmakuSettings = p.danmakuSettings.clamped()
	p.danmakuDirty = true
	p.invalidate()
}

// flushSettings writes the player's own file when anything in it has changed:
// the comment layer's settings, and how the viewer reads each title's episodes.
// Both live in one file, so one write covers both and neither can overwrite the
// other. It runs at the end of a frame, after the controls have had their say,
// so one frame of dragging is one write at most and a settled drag is one write
// in all.
func (p *Page) flushSettings() {
	if !p.danmakuDirty && !p.panelDirty && !p.prefsDirty {
		return
	}
	p.danmakuDirty, p.panelDirty, p.prefsDirty = false, false, false
	if p.deps.SettingsPath == "" {
		return
	}
	vol, muted, dm := p.volume, p.muted, p.danmaku
	prefs := playerPrefs{Volume: &vol, Muted: &muted, DanmakuEnabled: &dm}
	if err := savePlayerState(p.deps.SettingsPath, p.danmakuSettings, p.panelChoice, prefs); err != nil {
		log.Printf("player_settings_save_failed: %v", err)
	}
}

// watchThrough is how much of a video has to run before it counts as watched.
// Opening an episode says nothing about whether it was seen, so a video is
// marked only once the playhead is near its end.
const watchThrough = 0.9

// noteProgress tells the watch log what the playback said about the episode on
// screen. It runs on a frame and writes only when the episode on screen has
// just been watched through, so a playing picture is not a file write per
// frame.
func (p *Page) noteProgress() {
	if p.watch == nil {
		return
	}
	item, ok := p.itemAt(p.index)
	if !ok {
		return
	}
	if before, seen := p.watched[item.Key()]; seen && before.Finished {
		return
	}
	duration := p.duration()
	watched := p.player != nil && p.player.Ended()
	if !watched && duration > 0 {
		watched = p.position() >= time.Duration(float64(duration)*watchThrough)
	}
	if !watched {
		return
	}
	if err := p.watch.Record(p.detail.Ref, item.Key(), duration, true, time.Now()); err != nil {
		log.Printf("watch_record_failed: %v", err)
		return
	}
	p.watched = p.watch.Seen(p.detail.Ref)
}

// SeekBy moves the playhead by delta, clamped inside the clip.
func (p *Page) SeekBy(delta time.Duration) {
	if p.player == nil {
		return
	}
	target := p.player.Position() + delta
	if target < 0 {
		target = 0
	}
	if d := p.player.Duration(); d > 0 && target > d {
		target = d
	}
	p.player.Seek(target)
	p.invalidate()
}

func (p *Page) ToggleSubtitle() { p.showSubtitle = !p.showSubtitle; p.invalidate() }

// TogglePanel hides or shows the now-playing side panel, letting the video fill
// the window and back. A player opens with the panel away, so the picture owns
// the screen until the viewer asks for the episode list.
func (p *Page) TogglePanel() {
	p.panelHidden = !p.panelHidden
	p.invalidate()
}

// PictureBox is the box a picture of the given ratio fills inside a stage of
// the given size once scaled to fit whole, centred: empty until a picture of a
// known ratio has come.
func (p *Page) PictureBox(width, height float32) ui.Rect {
	return p.pictureBox(width, height)
}

// PanelHidden reports whether the side panel is away and the picture owns the
// window.
func (p *Page) PanelHidden() bool { return p.panelHidden }

// CollapsePanel puts the side panel away; the picture keeps a reveal control.
func (p *Page) CollapsePanel() { p.setPanelHidden(true) }

// RevealPanel brings the side panel back beside the picture.
func (p *Page) RevealPanel() { p.setPanelHidden(false) }

func (p *Page) setPanelHidden(hidden bool) {
	if p.panelHidden == hidden {
		return
	}
	p.panelHidden = hidden
	p.invalidate()
}

// ToggleFullScreen takes the window in and out of full screen. Cinema is the
// player's own reading of it: the panel goes away and the picture keeps the
// whole window while the screen is the viewer's.
func (p *Page) ToggleFullScreen() {
	p.setCinema(!p.cinema)
}

// SyncFullScreen follows the window when the desktop took it in or out of full
// screen on its own, as Escape does. The window already holds that state, so
// this only moves the player's own reading of it.
func (p *Page) SyncFullScreen(on bool) {
	if p.cinema == on {
		return
	}
	p.cinema = on
	p.invalidate()
}

func (p *Page) setCinema(on bool) {
	p.cinema = on
	if p.deps.SetFullScreen != nil {
		p.deps.SetFullScreen(on)
	}
	p.invalidate()
}
func (p *Page) ToggleExpanded() { p.expanded = !p.expanded; p.invalidate() }

// Back leaves the player and returns what it opened. Leaving full screen is
// part of leaving the player: the pages behind it want the window back.
func (p *Page) Back() {
	if p.cinema {
		p.setCinema(false)
	}
	p.releasePlayer()
	if p.deps.OnBack != nil {
		p.deps.OnBack()
	}
}

// position and duration read the player safely.
func (p *Page) position() time.Duration {
	if p.playhead != nil {
		return p.playhead()
	}
	if p.player == nil {
		return 0
	}
	return p.player.Position()
}

func (p *Page) duration() time.Duration {
	if p.player == nil {
		return 0
	}
	return p.player.Duration()
}

func (p *Page) fraction() float64 {
	if p.scrubbing {
		return clampF(p.scrub, 0, 1)
	}
	d := p.duration()
	if d <= 0 {
		return 0
	}
	return clampF(float64(p.position())/float64(d), 0, 1)
}

// invalidate asks for another frame. The redraw function is drawn on the
// thread that builds the view and called from the streams that answer the
// page, so both ends of it take the lock: a player opening a line would
// otherwise be the one thing a race detector sees first.
func (p *Page) invalidate() {
	p.redrawMu.Lock()
	redraw := p.redraw
	p.redrawMu.Unlock()
	if redraw != nil {
		redraw()
	}
}

// setRedraw points invalidate at the context building the current frame.
func (p *Page) setRedraw(redraw func()) {
	p.redrawMu.Lock()
	p.redraw = redraw
	p.redrawMu.Unlock()
}

func clampF(v, low, high float64) float64 {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}
