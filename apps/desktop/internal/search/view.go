package search

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/icons"
	"luvia/apps/desktop/internal/poster"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/locales"
)

const (
	// posterGap separates a row's posters. Columns fill the content width:
	// the count follows from the width, the posters take what is left, so a
	// full row ends on the page's right edge instead of short of it.
	posterGap = 20
	// narrowPoster is the narrowest a poster is allowed to get; the column
	// count is chosen so no poster falls below it. maxColumns caps a shelf in
	// a very wide window: two rows of posters are a search result, not a wall
	// of them.
	narrowPoster = 128
	maxColumns   = 8
	// keywordSize is the field's type size: the page's one loud element, but a
	// search box, not a headline — it is read at a glance and typed in. The
	// narrow size keeps a long keyword inside a docked window.
	keywordSize       = 26
	narrowKeywordSize = 19
	// keywordLine is the field's height: its line box plus the padding the
	// stock control keeps, so the row under it is a hairline and not a band.
	keywordLine       = 42
	narrowKeywordLine = 34
	// accentRun is the length of the accent segment that ends the rule under
	// the keyword.
	accentRun = 28
)

var (
	// imageIn fades a poster in as its cached bitmap arrives, so a placeholder
	// shows at once and the artwork eases in rather than popping.
	imageIn = ui.ElementTransition{Duration: 220 * time.Millisecond, Enter: &ui.Motion{}}
	// wordMotion carries a remembered keyword between its resting and hovered
	// color.
	wordMotion = ui.ElementTransition{Duration: 140 * time.Millisecond, Colors: true}
	// bodyIn fades the body into its place when a search replaces the idle
	// state or another keyword's titles.
	bodyIn = ui.ElementTransition{
		Duration: 200 * time.Millisecond,
		Enter:    &ui.Motion{Opacity: 0, Y: 8},
		Exit:     &ui.Motion{Opacity: 0, Y: -8},
	}
)

// margins are the page's left and right gutters. The left one clears the
// floating AppShell; the right one is a normal page gutter, so a wide window
// does not leave a dead strip of empty space along its edge.
func margins(width float32) (left, right float32) {
	if design.Docked(width) {
		return design.NarrowGutter, design.NarrowGutter
	}
	return design.Inset(width), design.PageGutter
}

// View builds the search page inside the AppShell's content area.
func (p *Page) View(c *ui.Context) ui.Element {
	p.redraw = c.Invalidate
	t := c.Theme()
	m := locales.In(c.Locale())
	width, _ := c.Size()
	left, right := margins(width)

	// The page's top margin sits above the scrolling column, so a scrolled
	// result slides under the keyword instead of through it.
	scroll := ui.Scroll(c).Fill().Background(t.Background).ScrollbarAxes(false, true).TrackScroll(&p.scroll)
	scroll.Children(func() {
		ui.Column(c).FillWidth().
			Padding(design.PageTopInset(c.TitleBar().Bottom), right, 64+design.BottomClearance(width), left).
			Gap(20).Children(func() {
			p.queryLine(c, t, m, width)
			p.body(c, t, m, width)
		})
	})
	return scroll
}

// queryLine is the keyword itself, the page's one loud element: a magnifier
// and the typed words over a hairline that ends in an accent run, with the
// keywords searched this session at its right. Enter submits, and typing
// settles into a search of its own after the debounce, so the page never
// needs a separate action.
func (p *Page) queryLine(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	ui.Column(c).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(16).Children(func() {
				p.field(c, t, m, width)
				p.recent(c, t, m)
			})
			p.rule(c, t)
		})
	})
}

// field is the keyword itself: the stock search field, in the page's inks and
// with no plate or border of its own. Its magnifier and its placeholder are
// the widget's own drawing, on a Solar icon, so the page draws neither; only
// the words typed are the field's.
//
// The field keeps its internal paddings (the icon gap and the text inset), so
// the words start where the widget places them rather than at a guessed
// offset; the height is fixed, so the hairline under it stays a hairline
// instead of drifting with the type size.
func (p *Page) field(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	size, height := float32(keywordSize), float32(keywordLine)
	if design.Docked(width) {
		size, height = narrowKeywordSize, narrowKeywordLine
	}
	// The field's own state (focus, caret, text being edited) is identified by
	// the key given before construction, as Key on the widget itself panics.
	c.Key("search-input")
	field := ui.SearchField(c, &p.keyword).Grow(1).Height(height).
		Label(m.Search()).Placeholder(m.SearchPlaceholder()).FontSize(size).
		TextColor(t.Text).Fill().Background(t.Background).Border(0, t.Background).
		Radius(0)
	if field.Changed() {
		p.typed(p.keyword)
	}
	if field.Submitted() {
		p.Search(p.keyword)
	}
}

// recent lists the keywords searched this session, as quiet words that run
// their search again, on the keyword's own row.
func (p *Page) recent(c *ui.Context, t *ui.Theme, m locales.Messages) {
	if len(p.history) == 0 {
		return
	}
	ui.Row(c).Shrink(0).Padding(0, 0, 12, 0).AlignItems(ui.Center).Gap(14).
		Children(func() {
			ui.Text(c, m.SearchRecent()).FontSize(11).LetterSpacing(0.06).
				TextColor(t.TextMuted)
			for i, keyword := range p.history {
				p.recentWord(c, t, keyword, 13, i == 0)
			}
		})
}

// recentWord is one remembered keyword: plain text until the pointer finds
// it, then the primary ink. The newest is the primary ink already.
func (p *Page) recentWord(c *ui.Context, t *ui.Theme, keyword string, size float32, latest bool) {
	ink := t.TextMuted
	button := ui.ButtonBase(c).Key("history:" + keyword).Height(size * 1.6).
		Radius(4).PaddingX(2).Label(keyword).Tooltip(keyword).
		Background(ui.Transparent).Transition(wordMotion)
	if latest || button.Hovered() {
		ink = t.Text
	}
	button.Children(func() {
		ui.Text(c, keyword).FontSize(size).TextColor(ink)
	})
	if button.Clicked() {
		p.Search(keyword)
	}
}

// rule is the page's horizontal axis: a hairline under the keyword that ends
// in an accent run, and the same line tops every shelf, so the shelves line
// up as one column of text.
func (p *Page) rule(c *ui.Context, t *ui.Theme) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(16).Children(func() {
		ui.Box(c).Grow(1).Height(1).Background(t.Border)
		ui.Box(c).Width(accentRun).Height(2).Radius(1).Background(t.Accent)
	})
}

// body draws the idle, loading, error or result state under the keyword. A
// search in flight keeps the titles already answered on screen, with the
// spinner above them, so the page never blanks out between keywords.
func (p *Page) body(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	key := "search-body:" + strconv.FormatUint(p.gen, 10)
	if p.loading {
		// The body keeps its identity while the spinner joins it.
		key = "search-body:" + p.submitted
	}
	ui.Box(c).Key(key).FillWidth().Padding(26, 0, 0, 0).Transition(bodyIn).Children(func() {
		ui.Column(c).FillWidth().Gap(18).Children(func() {
			if p.loading {
				p.loadingRow(c, t, m)
			}
			switch {
			case p.err != nil:
				// A failure keeps the titles already answered under the
				// message, so a retry does not start from an empty page. The
				// rows keep their head here too: without it the page offers a
				// retry over an unlabelled wall of posters.
				p.errorView(c, t, m)
				if len(p.cards) > 0 {
					p.lastShelf(c, t, m, width)
				}
			case p.loading && !p.searched:
				// The first keyword is on its way; the spinner above says so.
				return
			case p.lastSearch():
				// The box was cleared: what the last keyword answered stays,
				// under a head that says which keyword it was and how to run
				// it again. This ranks above the idle state, so the page says
				// one thing, not two contradicting ones.
				p.lastShelf(c, t, m, width)
			case len(p.cards) > 0:
				// Answered titles stay while another keyword is in flight,
				// instead of blanking out.
				p.shelves(c, t, m, width, p.cards)
			case p.submitted == "":
				p.idle(c, t, m, width)
			case p.searched:
				p.empty(c, t, m, width)
			}
		})
	})
}

// loadingRow is the spinner and its message, drawn under the keyword while a
// search is on its way.
func (p *Page) loadingRow(c *ui.Context, t *ui.Theme, m locales.Messages) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Spinner(c).Size(16, 16).TextColor(t.TextMuted)
		ui.Text(c, m.LibraryLoading()).FontSize(13).TextColor(t.TextMuted)
	})
}

// lastSearch reports whether the page is showing what the last keyword
// answered while the box holds nothing: the state that offers the way back
// instead of a flat sentence.
func (p *Page) lastSearch() bool {
	return p.submitted != "" && strings.TrimSpace(p.keyword) == "" && len(p.cards) > 0
}

// lastShelf is the last keyword's titles under one head: the page's rule, the
// keyword, and the way to search it again. The head says "last search", not
// "results", because the box already holds a newer keyword (or none): the
// rows below answer the keyword named in the head, and no other.
func (p *Page) lastShelf(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	p.headLine(c, t, m.SearchLastQuery(), p.submitted, m.SearchSearchAgain(),
		"search-again", func() { p.Search(p.submitted) })
	p.grid(c, t, m, width, p.cards)
}

// shelves groups the answered titles by kind, each shelf a rule with its name
// and count above its posters. A kind that answered nothing gets no shelf, so
// a search for films shows one, not four empty ones.
func (p *Page) shelves(c *ui.Context, t *ui.Theme, m locales.Messages, width float32, cards []source.Card) {
	ui.Column(c).FillWidth().Gap(28).Children(func() {
		for _, group := range groupByKind(cards) {
			p.shelf(c, t, m, width, group.kind, group.cards)
		}
	})
}

// shelf is one kind's posters under the page's axis.
func (p *Page) shelf(c *ui.Context, t *ui.Theme, m locales.Messages, width float32, kind source.Kind, cards []source.Card) {
	ui.Column(c).FillWidth().Children(func() {
		p.shelfHead(c, t, m, kind, len(cards))
		p.grid(c, t, m, width, cards)
	})
}

// shelfHead is the rule, the kind's name and how many it holds. It is not a
// card or a frame: the rule is the page's own, and the posters hang under it.
func (p *Page) shelfHead(c *ui.Context, t *ui.Theme, m locales.Messages, kind source.Kind, count int) {
	p.headLine(c, t, kindLabel(m, kind), m.SearchTitles(count), "", "", nil)
}

// headLine is every shelf head: the page's rule, a name, a quiet note after
// it, and an optional action at the far right. Shelves, the last answer and
// the empty state all use it, so their heads sit on the same line and read as
// one list instead of three different widgets.
func (p *Page) headLine(c *ui.Context, t *ui.Theme, name, note, action, key string, run func()) {
	ui.Column(c).FillWidth().Children(func() {
		ui.Box(c).FillWidth().Height(1).Background(t.Border)
		ui.Row(c).FillWidth().Padding(10, 0, 12, 0).AlignItems(ui.Center).Gap(10).
			Children(func() {
				ui.Text(c, name).FontSize(15).FontWeight(600).TextColor(t.Text)
				if note != "" {
					ui.Text(c, note).FontSize(12).TextColor(t.TextMuted).MaxLines(1)
				}
				if action == "" {
					return
				}
				ui.Box(c).Grow(1)
				p.quietAction(c, t, action, key, run)
			})
	})
}

// quietAction is the muted, small action a shelf head carries, such as running
// the last keyword again: text until the pointer finds it, then page ink.
func (p *Page) quietAction(c *ui.Context, t *ui.Theme, label, key string, run func()) {
	ink := t.TextMuted
	button := ui.ButtonBase(c).Key(key).Shrink(0).Height(26).Radius(4).
		PaddingX(0).Gap(6).Label(label).Background(ui.Transparent).
		Transition(wordMotion)
	if button.Hovered() {
		ink = t.Text
	}
	button.Children(func() {
		ui.Icon(c, icons.Parse("refresh-linear")).Size(13, 13).TextColor(ink)
		ui.Text(c, label).FontSize(12).TextColor(ink)
	})
	if button.Clicked() {
		run()
	}
}

// grid lays a shelf's posters out in the columns the page holds, two rows at
// most: what the source answered first is what the user is looking for. The
// rows span the content width, so the last column shares its edge with the
// shelf's head and the accent run above it.
func (p *Page) grid(c *ui.Context, t *ui.Theme, m locales.Messages, width float32, cards []source.Card) {
	w, gap, columns := gridFor(width)
	shown := cards
	if len(shown) > columns*2 {
		shown = shown[:columns*2]
	}
	ui.Row(c).FillWidth().Wrap().Gap(gap).AlignItems(ui.Start).Children(func() {
		for i, card := range shown {
			p.posterCard(c, t, m, card, w, i)
		}
	})
}

// gridFor splits the content width into poster columns. It fills the width
// rather than leaving a strip at the right: the column count follows the
// width, the gap keeps to posterGap, and the posters take the rest, so a full
// row runs from the page's left edge to its right one. A window narrower than
// the docked poster's column falls back to one column.
func gridFor(content float32) (w, gap float32, columns int) {
	gap = posterGap
	count := int((content + gap) / (narrowPoster + gap))
	count = min(max(count, 1), maxColumns)
	w = (content - gap*float32(count-1)) / float32(count)
	// A hair under the exact share keeps rounding from pushing a full row's
	// last column onto the next line.
	return w - 0.5, gap, count
}

// posterCard is one 2:3 poster from the shared card: the artwork, the source's
// badge and the follow switch on it, and the two lines under it — the title with
// the words the viewer typed in the accent, and the show's state or the title's
// facts.
func (p *Page) posterCard(c *ui.Context, t *ui.Theme, m locales.Messages, card source.Card, w float32, index int) {
	bg, fg := design.PosterBadge()
	label := m.QualityHdShort()
	if has4K(card) {
		label = m.Quality4kShort()
	}
	following := p.isFollowing(card.Ref)
	followLabel := m.Follow()
	if following {
		followLabel = m.FollowingShow()
	}
	p.poster.View(c, t, m, poster.Card{
		Ref:       card.Ref,
		Title:     card.Title,
		Year:      card.Year,
		Area:      card.Area,
		PosterURL: card.PosterURL,
		Badges:    []poster.Badge{{Label: label, Background: bg, Ink: fg}},
		Keywords:  highlight(card.Title, p.submitted),
		Subtitle:  p.subtitle(m, card),
	}, w, index, poster.Actions{
		Open: func() { p.detail(card) },
		Follow: &poster.Follow{
			Ref:    card.Ref,
			Label:  followLabel,
			On:     following,
			Toggle: func() { p.toggleFollow(card) },
		},
	})
}

// subtitle is the card's second line: for a show, the episodes it has reached
// or holds, in the accent; otherwise the year and area.
func (p *Page) subtitle(m locales.Messages, card source.Card) string {
	if !isShow(card) {
		return strings.Join(captionParts(card), m.ListSeparator())
	}
	// A show says where it stands, even when the source's remarks name no
	// episode count, so the line under a season never goes missing.
	status := m.StatusCompleted()
	if isUpdating(card) {
		status = m.StatusUpdating()
	}
	if episodes, ok := seasonLine(m, card); ok {
		return m.SearchStatus(status, episodes)
	}
	return status
}

// stateIcon renders the shared rounded visual anchor used by idle, empty, and
// error states so all three share one visual language.
func (p *Page) stateIcon(c *ui.Context, t *ui.Theme, name string) {
	ui.Box(c).Size(64, 64).Radius(18).Background(t.Surface).Border(1, t.Border).
		Center().Children(func() {
		ui.Icon(c, icons.Parse(name)).Size(28, 28).TextColor(t.TextMuted)
	})
}

// idle is what the page says before a search: what the box searches, and the
// keywords it can offer from this session. The very first visit has no titles
// to show, so the page still has to say something a picture could not.
func (p *Page) idle(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	ui.Column(c).FillWidth().Padding(40, 0, 24, 0).AlignItems(ui.Center).Gap(14).Children(func() {
		p.stateIcon(c, t, "magnifer-linear")
		ui.Column(c).MaxWidth(float32(520)).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, m.SearchIdle()).FontSize(22).FontWeight(600).TextColor(t.Text).TextAlign(ui.Center)
			ui.Text(c, m.SearchIdleHint()).FontSize(13.5).TextColor(t.TextMuted).
				LineHeight(1.6).TextAlign(ui.Center)
			if len(p.history) == 0 {
				ui.Text(c, m.SearchIdleExample()).FontSize(12.5).
					TextColor(t.TextMuted).Padding(4, 0, 0, 0).TextAlign(ui.Center)
			}
		})
		if len(p.history) > 0 {
			p.recentSection(c, t, m)
		}
	})
}

// recentSection lists every keyword this session searched, each a line that
// runs it again, under the page's axis: a head naming the list and a column of
// words, no plate and no chips.
func (p *Page) recentSection(c *ui.Context, t *ui.Theme, m locales.Messages) {
	ui.Column(c).FillWidth().Padding(22, 0, 0, 0).Children(func() {
		p.headLine(c, t, m.SearchRecent(), m.SearchRecentSession(), "", "", nil)
		ui.Row(c).FillWidth().Wrap().Gap(0).Children(func() {
			for _, keyword := range p.history {
				p.recentRow(c, t, keyword)
			}
		})
	})
}

// recentRow is one remembered keyword in the idle list: a word on the page
// until the pointer finds it. The rows share the poster columns' width, so the
// words line up with the shelves above them.
func (p *Page) recentRow(c *ui.Context, t *ui.Theme, keyword string) {
	ink := t.TextMuted
	button := ui.ButtonBase(c).Key("history:" + keyword).Width(float32(224)).
		Height(32).Radius(6).Justify(ui.Start).Label(keyword).Tooltip(keyword).
		Background(ui.Transparent).Transition(wordMotion)
	if button.Hovered() {
		ink = t.Text
	}
	button.Children(func() {
		ui.Text(c, keyword).FontSize(14).TextColor(ink).MaxLines(1)
	})
	if button.Clicked() {
		p.Search(keyword)
	}
}

// empty is what a search that answered nothing says: a visual anchor, the
// keyword, a word on why it may have answered nothing, a clear action to browse
// the library, plus retry and clear-keyword controls.
func (p *Page) empty(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	maxWidth := float32(560)
	if design.Docked(width) {
		maxWidth = width - design.NarrowGutter*2
	}
	titleSize := float32(28)
	if design.Docked(width) {
		titleSize = 22
	}
	ui.Column(c).FillWidth().Padding(48, 0, 32, 0).AlignItems(ui.Center).Gap(18).Children(func() {
		p.stateIcon(c, t, "clapperboard-linear")
		ui.Column(c).MaxWidth(maxWidth).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, m.SearchNoResults(p.submitted)).FontSize(titleSize).FontWeight(600).
				LetterSpacing(-0.02).TextColor(t.Text).TextAlign(ui.Center)
			ui.Text(c, m.SearchNoResultsHint(p.sourceName(m))).FontSize(14).
				LineHeight(1.6).TextColor(t.TextMuted).TextAlign(ui.Center)
			p.searchHint(c, t, m)
		})
		ui.Row(c).Wrap().Justify(ui.Center).AlignItems(ui.Center).Gap(10).Children(func() {
			if p.deps.OnBrowseLibrary != nil {
				browse := ui.ButtonBase(c).Key("search-browse-library").Height(38).Radius(11).
					PaddingX(18).Gap(6).Label(m.SearchBrowseLibraryAction()).
					Background(t.Inverse).TextColor(t.InverseText)
				if browse.Hovered() {
					browse.Background(t.Inverse.Mix(t.InverseText, 0.08))
				}
				browse.Children(func() {
					ui.Text(c, m.SearchBrowseLibraryAction()).FontSize(13).FontWeight(600).
						TextColor(t.InverseText)
				})
				if browse.Clicked() {
					p.browseLibrary()
				}
			}
			p.retryButton(c, t, m, false)
			clear := ui.ButtonBase(c).Key("search-clear").Height(38).Radius(11).
				PaddingX(14).Label(m.SearchClearQuery()).Background(ui.Transparent).
				Transition(wordMotion)
			clearInk := t.TextMuted
			if clear.Hovered() {
				clearInk = t.Text
				clear.Background(t.SurfaceHover)
			}
			clear.Children(func() {
				ui.Text(c, m.SearchClearQuery()).FontSize(13).TextColor(clearInk)
			})
			if clear.Clicked() {
				p.Search("")
			}
		})
	})
}

// searchHint says how to search again without naming any keyword: the source
// answered nothing for this one, and no remembered word is promised to answer
// either.
func (p *Page) searchHint(c *ui.Context, t *ui.Theme, m locales.Messages) {
	ui.Text(c, m.SearchNoResultsHintAgain()).FontSize(13).TextColor(t.TextMuted).TextAlign(ui.Center)
}

// retryButton renders the retry action either as the primary inverse button
// (for errorView) or as a secondary bordered button (for empty).
func (p *Page) retryButton(c *ui.Context, t *ui.Theme, m locales.Messages, primary bool) {
	button := ui.ButtonBase(c).Key("search-retry").Shrink(0).Height(38).Radius(11).
		PaddingX(16).Gap(6).Label(m.Retry())
	ink := t.Text
	if primary {
		button.Background(t.Inverse)
		ink = t.InverseText
		if button.Hovered() {
			button.Background(t.Inverse.Mix(t.InverseText, 0.08))
		}
	} else {
		bg, border := design.ControlSurface(t)
		button.Background(bg).Border(1, border)
		if button.Hovered() {
			button.Background(t.SurfaceHover)
		}
	}
	button.Children(func() {
		ui.Icon(c, icons.Parse("refresh-linear")).Size(14, 14).TextColor(ink)
		text := ui.Text(c, m.Retry()).FontSize(13).TextColor(ink)
		if primary {
			text.FontWeight(600)
		}
	})
	if button.Clicked() {
		p.Retry()
	}
}

// errorView says what failed and offers the retry, sharing the same visual
// language as idle and empty.
func (p *Page) errorView(c *ui.Context, t *ui.Theme, m locales.Messages) {
	ui.Column(c).FillWidth().Padding(36, 0, 20, 0).AlignItems(ui.Center).Gap(14).Children(func() {
		p.stateIcon(c, t, "info-circle-linear")
		ui.Column(c).MaxWidth(float32(520)).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, m.LibraryError()).FontSize(20).FontWeight(600).TextColor(t.Text).TextAlign(ui.Center)
			ui.Text(c, p.err.Error()).FontSize(12.5).TextColor(t.TextMuted).MaxLines(3).TextAlign(ui.Center)
		})
		p.retryButton(c, t, m, true)
	})
}

// sourceName is the source's own name, for copy that says who answered.
func (p *Page) sourceName(m locales.Messages) string {
	if p.deps.Source == nil {
		return m.SourcesLabel()
	}
	return p.deps.Source.Name()
}

// group is one kind of title and the cards of that kind.
type group struct {
	kind  source.Kind
	cards []source.Card
}

// kindOrder is the order the shelves appear in, whatever order the source
// answered in.
var kindOrder = []source.Kind{source.Series, source.Movie, source.Anime, source.Variety}

// groupByKind sorts the cards into shelves, one per kind that answered, in
// kindOrder.
func groupByKind(cards []source.Card) []group {
	var groups []group
	for _, kind := range kindOrder {
		var of []source.Card
		for _, card := range cards {
			if card.Kind == kind {
				of = append(of, card)
			}
		}
		if len(of) > 0 {
			groups = append(groups, group{kind: kind, cards: of})
		}
	}
	// A kind outside the order is still titles the source answered.
	var rest []source.Card
	for _, card := range cards {
		known := false
		for _, kind := range kindOrder {
			if card.Kind == kind {
				known = true
				break
			}
		}
		if !known {
			rest = append(rest, card)
		}
	}
	if len(rest) > 0 {
		groups = append(groups, group{cards: rest})
	}
	return groups
}

// run is a run of a title, matched when it is the keyword the user typed.

// highlight splits title at every plain occurrence of keyword, so the words
// the user typed show in the accent. An empty keyword matches nothing.
func highlight(title, keyword string) []poster.Run {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" || title == "" {
		return []poster.Run{{Text: title}}
	}
	var runs []poster.Run
	rest := title
	for {
		at := strings.Index(rest, keyword)
		if at < 0 {
			if rest != "" {
				runs = append(runs, poster.Run{Text: rest})
			}
			return runs
		}
		if at > 0 {
			runs = append(runs, poster.Run{Text: rest[:at]})
		}
		runs = append(runs, poster.Run{Text: keyword, Match: true})
		rest = rest[at+len(keyword):]
	}
}

// captionParts are the poster foot's facts: the area and the year, so a
// yearless title shows only its area.
func captionParts(card source.Card) []string {
	var parts []string
	if card.Area != "" {
		parts = append(parts, card.Area)
	}
	if card.Year > 0 {
		parts = append(parts, strconv.Itoa(card.Year))
	}
	return parts
}

// isShow reports whether a card is an episodic series or animation, the kinds
// whose second line says where the show stands.
func isShow(card source.Card) bool {
	return card.Kind == source.Series || card.Kind == source.Anime
}

// seasonLine is the episodes a show has reached, when its source's remarks
// name a count: the ones it has aired while it still updates, or how many it
// holds as a whole. A source that names none has no such phrase, and the
// card shows the status alone.
func seasonLine(m locales.Messages, card source.Card) (string, bool) {
	n, ok := episodeCount(card.Remarks)
	if !ok {
		return "", false
	}
	count := strconv.Itoa(n)
	if isUpdating(card) {
		return m.EpisodesUpdating(count), true
	}
	return m.EpisodesComplete(n), true
}

// episodeCount reads the episodes a source wrote in its remarks, as the
// number before epUnit.
func episodeCount(remarks string) (int, bool) {
	runes := []rune(remarks)
	end := -1
	for i, r := range runes {
		if r == epUnit {
			end = i
			break
		}
	}
	if end < 0 {
		return 0, false
	}
	digits := ""
	for i := end - 1; i >= 0 && isDigit(runes[i]); i-- {
		digits = string(runes[i]) + digits
	}
	if digits == "" {
		return 0, false
	}
	n, err := strconv.Atoi(digits)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

// isDigit reports whether r is a digit.
func isDigit(r rune) bool { return r >= '0' && r <= '9' }

// kindLabel names a kind for a shelf head.
func kindLabel(m locales.Messages, kind source.Kind) string {
	switch kind {
	case source.Movie:
		return m.CategoryMovie()
	case source.Series:
		return m.CategorySeries()
	case source.Anime:
		return m.CategoryAnime()
	case source.Variety:
		return m.CategoryVariety()
	}
	return string(kind)
}
