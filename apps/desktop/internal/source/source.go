// Package source defines the contract between the player and the upstream
// sources it reads from. It carries no HTTP, JSON or rule knowledge: drivers
// live in the rule, engine and loader packages and only have to satisfy the
// Source interface.
package source

import (
	"context"
	"fmt"
	"time"
)

// Kind is the closed set of media categories the player understands. Upstream
// granularity that falls outside the set belongs in Card.Tags.
type Kind string

const (
	Movie   Kind = "movie"
	Series  Kind = "series"
	Anime   Kind = "anime"
	Variety Kind = "variety"
)

// Kinds lists every valid Kind in presentation order.
func Kinds() []Kind {
	return []Kind{Movie, Series, Anime, Variety}
}

// Valid reports whether k is one of the known kinds.
func (k Kind) Valid() bool {
	switch k {
	case Movie, Series, Anime, Variety:
		return true
	default:
		return false
	}
}

// Ref identifies one media item on one source. Source is the stable source
// identifier, ID is whatever the upstream uses natively; both are needed
// because ids are only unique inside their source.
type Ref struct {
	Source string
	ID     string
}

// IsZero reports whether the reference carries no identity at all.
func (r Ref) IsZero() bool { return r.Source == "" && r.ID == "" }

// String returns the durable "source:id" form used for progress, favorites and
// cache keys. It is a display/persistence helper, not an input for parsing.
func (r Ref) String() string {
	switch {
	case r.Source == "":
		return r.ID
	case r.ID == "":
		return r.Source + ":"
	default:
		return r.Source + ":" + r.ID
	}
}

// Card is the compact item shown in home sections, grids and search results.
type Card struct {
	Ref
	Title       string
	Kind        Kind
	Year        int
	Area        string
	Tags        []string
	Remarks     string
	Overview    string
	PosterURL   string
	BackdropURL string
}

// Section is one named group of cards on the home page.
type Section struct {
	ID       string
	Title    string
	Subtitle string
	Cards    []Card
}

// Home is the whole home page contributed by one source.
type Home struct {
	Sections []Section
}

// ListQuery asks for one page of a browse or search listing. A query with a
// Keyword searches, an empty Keyword lists the latest catalog.
type ListQuery struct {
	Keyword string
	Kind    Kind
	Page    int
}

// Page is one page of listing results.
type Page struct {
	Cards   []Card
	Page    int
	HasMore bool
}

// Day asks for the titles a source reports as updating on one weekday of the
// week in progress. Weekday is Monday-based, 1 through 7; a zero value means
// "every day", which the engine reports as ErrInvalidRule because no rule can
// answer it.
type Day struct {
	Weekday int
	Kind    Kind
}

// Update is one title a source schedules for a day, with the status line that
// explains why it is there ("updated to episode 26" and the like).
type Update struct {
	Card
	Note string
}

// CastMember is one person the detail page credits, with the role the
// upstream gave them: a character an actor plays, a job a crew member did. The
// role is empty when the source only names people, and Roster says which list
// of the record the member came from so a page can tell an actor from a
// director it happens to list in both places.
type CastMember struct {
	Name  string
	Role  string
	Image string
}

// Detail is the full record for one media item.
type Detail struct {
	Ref
	Title       string
	Kind        Kind
	Year        int
	Area        string
	Tags        []string
	Overview    string
	PosterURL   string
	BackdropURL string
	Remarks     string
	Actors      []string
	Directors   []string
	// Cast is the roster the source published with the roles it named:
	// "钱小卉 / 饰 苏小满" reads as one card, which a bare list of names
	// cannot. It is empty on a source that only lists actors and directors,
	// and the two lists above stay the answer there.
	Cast []CastMember
	// Crew is the roster behind the camera, with the job each member did.
	Crew         []CastMember
	EpisodeCount int
}

// Episode is one playable unit. Payload belongs to the source: it carries
// whatever the upstream needs later, for example a playback token, and the
// caller must treat it as opaque.
type Episode struct {
	Media    Ref
	ID       string
	Number   int
	Title    string
	Duration time.Duration
	Payload  string
}

// Line is one playback route offered for an episode.
type Line struct {
	ID      string
	Label   string
	URLKind string
	Default bool
}

// Playback is a resolved media address plus the lines the source reported, so
// the caller can offer switching without resolving again from scratch.
type Playback struct {
	URL     string
	URLKind string
	Line    Line
	Lines   []Line
	// Headers are the request headers the address has to be fetched with: a
	// signed CDN rejects a request that arrives without the Referer, Origin or
	// User-Agent its own page would have sent. The source decides them, and the
	// player and the cache only pass them on.
	Headers   map[string]string
	ExpiresIn time.Duration
}

// Source is one upstream the player can read from.
type Source interface {
	// ID returns the stable identifier used in Ref.Source.
	ID() string
	// Name returns the human readable upstream name.
	Name() string

	// Home returns the curated home page. ErrUnsupported means the source has
	// no home block.
	Home(ctx context.Context) (Home, error)
	// List returns one page of browse or search results.
	List(ctx context.Context, query ListQuery) (Page, error)
	// Updates returns the titles a source reports as updating on day. A
	// source without an updates block returns ErrUnsupported, and a caller
	// then shows nothing rather than making a calendar up.
	Updates(ctx context.Context, day Day) ([]Update, error)
	// Detail returns the full record for ref.
	Detail(ctx context.Context, ref Ref) (Detail, error)
	// Episodes returns every episode of ref, already flattened.
	Episodes(ctx context.Context, ref Ref) ([]Episode, error)
	// Resolve returns a playable address for episode. lineID is a preference;
	// an empty value lets the source pick. It returns ErrNotFound when the
	// requested line does not exist.
	Resolve(ctx context.Context, episode Episode, lineID string) (Playback, error)
}

// Scheduler is a source that says without asking its upstream whether it
// answers Updates.
type Scheduler interface{ HasUpdates() bool }

// Describe is a small helper for diagnostics.
func Describe(s Source) string { return fmt.Sprintf("%s (%s)", s.Name(), s.ID()) }

// Danmaku is one comment pinned to a moment of an episode.
type Danmaku struct {
	// At is the position in the episode the comment was sent at.
	At time.Duration
	// Text is what the viewer wrote, already trimmed for display.
	Text string
	// Author is the nickname the comment was sent under, when the source
	// reports one.
	Author string
	// Color is the text color the comment asked for, as 0xRRGGBB, or zero
	// when the source leaves it to the reader.
	Color uint32
	// Mode is the crossing style requested by the source: 0 or 1 for scrolling,
	// 4 for pinned at the bottom, and 5 for pinned at the top.
	Mode int
}

// Commenter is a Source that also reports the comments an episode carries, so
// the player can lay them over the picture. A source without the capability
// keeps the danmaku switch off and says so.
type Commenter interface {
	// Comments returns the comments of episode, oldest first, at most limit
	// of them. An empty list is not an error: an episode may have none.
	Comments(ctx context.Context, episode Episode, limit int) ([]Danmaku, error)
}

// Manifest is a Source that publishes its own dated comments for an episode,
// shipped as the windows the upstream cut the episode into.
//
// This is the capability a rule declares with its manifest and segments blocks.
// It differs from Commenter in intent rather than shape: comments a rule reads
// from a review list are a fallback, while comments an upstream publishes on
// its own timeline are the title's real layer and are preferred over anything
// matched from outside. A source that has neither keeps the switch off; a
// source that has only Commenter falls back to it.
type Manifest interface {
	// Manifest returns the dated comments of episode, oldest first, at most
	// limit of them. An episode the upstream published none for returns an
	// empty list, not an error.
	Manifest(ctx context.Context, episode Episode, limit int) ([]Danmaku, error)
}

// DanmakuWindow describes one time-sliced window of an episode's timeline
// comments as published by an upstream manifest. Count is -1 when the manifest
// omits a count for the window.
type DanmakuWindow struct {
	From  time.Duration
	To    time.Duration
	URL   string
	Count int
}

// WindowedManifest is a Source that exposes an episode's timeline comment
// manifest and individual windows so the player can fetch segments lazily around
// the playhead without truncating dense episodes.
type WindowedManifest interface {
	DanmakuWindows(ctx context.Context, episode Episode) ([]DanmakuWindow, error)
	DanmakuSegment(ctx context.Context, episode Episode, window DanmakuWindow) ([]Danmaku, error)
}
