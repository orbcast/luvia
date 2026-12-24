package search

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/icons"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/poster"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/locales"
)

const (
	// posterGap separates a row's posters. Columns fill the content width so a
	// full row aligns with the page's left and right edges.
	posterGap = 16
	// narrowPoster is the narrowest a poster is allowed to get on compact
	// windows.
	narrowPoster = 128
	// targetColumns matches the 6-column desktop layout of the search design.
	targetColumns = 6
	maxColumns    = 6
	// searchFontSize keeps the large borderless query heading crisp and legible.
	searchFontSize       = 36
	narrowSearchFontSize = 26
	// searchBoxHeight fits the large query heading comfortably.
	searchBoxHeight       = 50
	narrowSearchBoxHeight = 40
	// recentLandscapeRatio is the height/width ratio of the idle "Recently
	// searched" thumbnail cards.
	recentLandscapeRatio = 0.62
	// recentPortraitRatio is the 2:3 ratio of the empty-state "Recently
	// searched" cards and the idle "Following" cards.
	recentPortraitRatio = poster.Ratio
	// windowControlsReserve is the width the floating window-controls capsule
	// occupies at the top-right corner of the window plus breathing room.
	windowControlsReserve = design.WindowControlInset +
		3*design.WindowControlWidth +
		2*design.WindowControlGap +
		2*design.WindowControlPadding + 16
	// windowControlsBottom clears the floating capsule vertically when a
	// narrow window cannot fit the search bar beside it.
	windowControlsBottom = design.WindowControlHeight + 2*design.WindowControlPadding + 12
)

var (
	// imageIn fades artwork in as its cached bitmap arrives.
	imageIn = ui.ElementTransition{Duration: 220 * time.Millisecond, Enter: &ui.Motion{}}
	// wordMotion smoothly transitions resting and hovered ink colours.
	wordMotion = ui.ElementTransition{Duration: 140 * time.Millisecond, Colors: true}
	// bodyIn eases the page body between idle, empty and result states.
	bodyIn = ui.ElementTransition{
		Duration: 200 * time.Millisecond,
		Enter:    &ui.Motion{Opacity: 0, Y: 8},
		Exit:     &ui.Motion{Opacity: 0, Y: -8},
	}
)

// margins are the page's left and right gutters.
func margins(width float32) (left, right float32) {
	if design.Docked(width) {
		return design.NarrowGutter, design.NarrowGutter
	}
	return design.Inset(width), design.PageGutter
}

// searchTopInset clears the floating window-controls capsule on narrow windows
// and otherwise aligns with the shared desktop top rhythm.
func searchTopInset(barBottom, width float32) float32 {
	top := design.PageTopInset(barBottom)
	if design.Docked(width) {
		return max(top, design.ChromeTop(barBottom)+windowControlsBottom)
	}
	return top
}

// searchBoxWidthFor returns the maximum width available to the query heading
// while remaining clear of the top-right window controls.
func searchBoxWidthFor(width float32) float32 {
	left, right := margins(width)
	content := width - left - right
	if design.Docked(width) {
		return max(content, 0)
	}
	safe := width - left - windowControlsReserve
	return max(min(content, safe), 0)
}

// searchBoxOffset keeps the large query heading flush-left with the content
// column below it.
func searchBoxOffset(width float32) float32 {
	return 0
}

// View builds the search page inside the AppShell's content area.
func (p *Page) View(c *ui.Context) ui.Element {
	p.redraw = c.Invalidate
	t := c.Theme()
	m := locales.In(c.Locale())
	width, _ := c.Size()
	left, right := margins(width)

	scroll := ui.Scroll(c).Fill().Background(t.Background).ScrollbarAxes(false, true).TrackScroll(&p.scroll)
	scroll.Children(func() {
		ui.Column(c).FillWidth().
			Padding(searchTopInset(c.TitleBar().Bottom, width), right, 64+design.BottomClearance(width), left).
			Gap(16).Children(func() {
			p.queryLine(c, t, m, width)
			p.body(c, t, m, width)
		})
	})
	if p.scroll.MaxY > 0 && p.scroll.Y >= p.scroll.MaxY-240 {
		p.scheduleLoadMore()
	}
	return scroll
}

// queryLine is the large borderless search heading at the top of the page.
func (p *Page) queryLine(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	maxW := searchBoxWidthFor(width)
	p.field(c, t, m, width, maxW)
}

// field draws the magnifier icon, borderless large text input sized to the
// current text, and a close button sitting directly next to the query.
func (p *Page) field(c *ui.Context, t *ui.Theme, m locales.Messages, width, maxW float32) {
	size, height, iconSize := float32(searchFontSize), float32(searchBoxHeight), float32(22)
	if design.Docked(width) {
		size, height, iconSize = narrowSearchFontSize, narrowSearchBoxHeight, 18
	}
	clearReserve := float32(0)
	if p.keyword != "" {
		clearReserve = 42
	}
	availInput := max(maxW-iconSize-14-clearReserve, 80)
	measuredText := p.keyword
	if measuredText == "" {
		measuredText = m.SearchPlaceholder()
	}
	tw, _ := c.MeasureText(0, ui.Span{Text: measuredText, Size: size, Weight: 700})
	// Keep a comfortable caret pad so characters never clip during typing.
	inputW := min(max(tw+16, 48), availInput)

	container := ui.Row(c).Key("search-box").Width(maxW).Height(height).
		Gap(14).AlignItems(ui.Center)
	var focused bool
	container.Children(func() {
		ui.Icon(c, icons.Parse("magnifer-linear")).Size(iconSize, iconSize).
			TextColor(t.TextMuted).Shrink(0)
		c.Key("search-input")
		input := ui.TextInputBase(c, &p.keyword).Width(inputW).FillHeight().
			Label(m.Search()).Placeholder(m.SearchPlaceholder()).
			FontSize(size).FontWeight(700).
			TextColor(t.Text).PlaceholderColor(t.TextMuted).
			Background(ui.Transparent).Border(0, ui.Transparent).Padding(0)
		p.mu.Lock()
		wantFocus := p.focusPending
		p.focusPending = false
		p.mu.Unlock()
		if wantFocus {
			input.Focus()
		}
		focused = input.Focused()
		if input.Changed() {
			p.typed(p.keyword)
		}
		if input.Submitted() {
			p.Search(p.keyword)
		}
		if p.keyword != "" {
			clearBtn := ui.ButtonBase(c).Key("search-input-clear").Size(28, 28).Radius(999).
				Shrink(0).Center().Label(m.SearchClearInput()).Tooltip(m.SearchClearInput()).
				Background(ui.Transparent).Transition(wordMotion)
			clearInk := t.TextMuted
			if clearBtn.Hovered() {
				clearInk = t.Text
				clearBtn.Background(t.SurfaceHover)
			}
			clearBtn.Children(func() {
				ui.Icon(c, icons.Parse("close-linear")).Size(18, 18).TextColor(clearInk)
			})
			if clearBtn.Clicked() {
				p.stopDebounce()
				p.keyword = ""
				p.activeKind = ""
				p.invalidate()
			}
		}
	})
	p.focused = focused
}

// body selects the idle, loading, error, last-search, results or empty state.
func (p *Page) body(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	key := "search-body:" + strconv.FormatUint(p.gen, 10)
	if p.loading {
		key = "search-body:" + p.submitted
	}
	ui.Box(c).Key(key).FillWidth().Transition(bodyIn).Children(func() {
		ui.Column(c).FillWidth().Gap(22).Children(func() {
			if p.loading {
				p.loadingRow(c, t, m)
			}
			switch {
			case p.err != nil:
				p.errorView(c, t, m)
				if len(p.cards) > 0 {
					p.lastShelf(c, t, m, width)
				}
			case p.loading && !p.searched:
				return
			case p.lastSearch():
				p.lastShelf(c, t, m, width)
			case len(p.cards) > 0:
				p.resultsView(c, t, m, width)
			case p.submitted == "":
				p.idle(c, t, m, width)
			case p.searched:
				p.empty(c, t, m, width)
			}
		})
	})
}

// loadingRow shows the spinner while a search request is in flight.
func (p *Page) loadingRow(c *ui.Context, t *ui.Theme, m locales.Messages) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Spinner(c).Size(16, 16).TextColor(t.TextMuted)
		ui.Text(c, m.LibraryLoading()).FontSize(13).TextColor(t.TextMuted)
	})
}

// lastSearch reports whether the box was cleared while the previous answer is
// still available to show.
func (p *Page) lastSearch() bool {
	return p.submitted != "" && strings.TrimSpace(p.keyword) == "" && len(p.cards) > 0
}

// lastShelf renders the previous answer with a quiet label and a rerun action.
func (p *Page) lastShelf(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Text(c, m.SearchLastQuery()).FontSize(13).FontWeight(600).TextColor(t.Text)
		ui.Text(c, p.submitted).FontSize(13).TextColor(t.TextMuted)
		ui.Box(c).Grow(1)
		p.quietTextAction(c, t, m.SearchSearchAgain(), "search-again", func() { p.Search(p.submitted) })
	})
	p.grid(c, t, m, width, p.cards)
}

// resultsView draws the filter/recent bar, the unified 6-column poster wall and
// pagination controls below it.
func (p *Page) resultsView(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	p.filterAndRecentBar(c, t, m, width)
	p.grid(c, t, m, width, p.filteredCards())
	p.moreFooter(c, t, m)
}

// filterAndRecentBar shows plain-text kind tabs with counts on the left and
// recent keywords (excluding the active query) on the right.
func (p *Page) filterAndRecentBar(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	allCount := p.allTotal
	if allCount == 0 || p.activeKind == "" {
		allCount = len(p.cards)
	}
	groups := groupByKind(p.cards)
	ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(18).Children(func() {
		ui.Row(c).Wrap().AlignItems(ui.Center).Gap(18).Children(func() {
			p.kindTab(c, t, m.CategoryAll(), allCount, "", p.activeKind == "")
			if p.activeKind != "" && len(p.tabCounts) > 0 {
				for _, k := range kindOrder {
					count := p.tabCounts[k]
					if k == p.activeKind {
						count = len(p.filteredCards())
					}
					if count > 0 || k == p.activeKind {
						p.kindTab(c, t, kindLabel(m, k), count, k, p.activeKind == k)
					}
				}
			} else {
				for _, g := range groups {
					p.kindTab(c, t, kindLabel(m, g.kind), len(g.cards), g.kind, p.activeKind == g.kind)
				}
			}
		})
		ui.Box(c).Grow(1)
		if !design.Docked(width) {
			p.recentInline(c, t, m)
		}
	})
}

// kindTab is one plain-text filter tab with its count beside it.
func (p *Page) kindTab(c *ui.Context, t *ui.Theme, label string, count int, kind source.Kind, active bool) {
	ink := t.TextMuted
	weight := 400
	if active {
		ink = t.Text
		weight = 600
	}
	key := "filter:all"
	if kind != "" {
		key = "filter:" + string(kind)
	}
	btn := ui.ButtonBase(c).Key(key).Height(28).Padding(0).Gap(5).
		Background(ui.Transparent).Label(label).Transition(wordMotion)
	if btn.Hovered() {
		ink = t.Text
	}
	btn.Children(func() {
		ui.Text(c, label).FontSize(13).FontWeight(weight).TextColor(ink)
		ui.Text(c, strconv.Itoa(count)).FontSize(12).TextColor(t.TextMuted)
	})
	if btn.Clicked() {
		p.setKind(kind)
	}
}

// recentInline lists session keywords (other than the active query) on the
// right end of the filter bar.
func (p *Page) recentInline(c *ui.Context, t *ui.Theme, m locales.Messages) {
	var items []HistoryEntry
	for _, entry := range p.history {
		if entry.Keyword != p.submitted {
			items = append(items, entry)
			if len(items) >= 5 {
				break
			}
		}
	}
	if len(items) == 0 {
		return
	}
	ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(14).Children(func() {
		ui.Text(c, m.SearchRecent()).FontSize(12).TextColor(t.TextMuted)
		for _, entry := range items {
			p.recentInlineWord(c, t, entry.Keyword)
		}
	})
}

func (p *Page) recentInlineWord(c *ui.Context, t *ui.Theme, keyword string) {
	ink := t.TextMuted
	btn := ui.ButtonBase(c).Key("history:" + keyword).Height(26).Padding(0).
		Background(ui.Transparent).Label(keyword).Tooltip(keyword).Transition(wordMotion)
	if btn.Hovered() {
		ink = t.Text
	}
	btn.Children(func() {
		ui.Text(c, keyword).FontSize(12).TextColor(ink).MaxLines(1)
	})
	if btn.Clicked() {
		p.Search(keyword)
	}
}

// quietTextAction is a plain text button without background or border.
func (p *Page) quietTextAction(c *ui.Context, t *ui.Theme, label, key string, run func()) {
	ink := t.TextMuted
	button := ui.ButtonBase(c).Key(key).Shrink(0).Height(36).Radius(999).
		PaddingX(6).Label(label).Background(ui.Transparent).Transition(wordMotion)
	if button.Hovered() {
		ink = t.Text
	}
	button.Children(func() {
		ui.Text(c, label).FontSize(13).TextColor(ink)
	})
	if button.Clicked() {
		run()
	}
}

// grid lays all loaded posters out in a 6-column grid on desktop.
func (p *Page) grid(c *ui.Context, t *ui.Theme, m locales.Messages, width float32, cards []source.Card) {
	left, right := margins(width)
	content := width - left - right
	w, gap, _ := gridFor(content)
	ui.Row(c).FillWidth().Wrap().Gap(gap).AlignItems(ui.Start).Children(func() {
		for i, card := range cards {
			p.posterCard(c, t, m, card, w, i)
		}
	})
}

// moreFooter renders pagination controls below search results: a live spinner
// while fetching the next page, an inline retry on failure, or an explicit
// load-more button when the upstream reports more pages.
func (p *Page) moreFooter(c *ui.Context, t *ui.Theme, m locales.Messages) {
	if p.loading || p.err != nil || len(p.cards) == 0 {
		return
	}
	if p.loadingMore {
		ui.Row(c).FillWidth().Padding(16, 0).Justify(ui.Center).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Spinner(c).Size(14, 14).TextColor(t.TextMuted)
			ui.Text(c, m.LoadingMore()).FontSize(12.5).TextColor(t.TextMuted)
		})
		return
	}
	if p.moreErr != nil {
		ui.Row(c).FillWidth().Padding(16, 0).Justify(ui.Center).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, p.moreErr.Error()).FontSize(12).TextColor(t.TextMuted).MaxLines(1)
			retry := ui.ButtonBase(c).Height(30).Radius(8).PaddingX(12).Label(m.Retry()).
				Background(t.Surface).Border(1, t.Border)
			if retry.Hovered() {
				retry.Background(t.SurfaceHover)
			}
			retry.Children(func() {
				ui.Text(c, m.Retry()).FontSize(12).TextColor(t.Text)
			})
			if retry.Clicked() {
				p.loadMore()
			}
		})
		return
	}
	if !p.hasMore {
		return
	}
	ui.Row(c).FillWidth().Padding(16, 0).Justify(ui.Center).Children(func() {
		more := ui.ButtonBase(c).Height(34).Radius(10).PaddingX(18).Label(m.LoadMore()).
			Background(t.Surface).Border(1, t.Border)
		if more.Hovered() {
			more.Background(t.SurfaceHover)
		}
		more.Children(func() {
			ui.Text(c, m.LoadMore()).FontSize(12.5).TextColor(t.Text)
		})
		if more.Clicked() {
			p.loadMore()
		}
	})
}

// gridFor splits content width into poster columns, targeting 6 columns on
// desktop to match the design while staying legible on narrower windows.
func gridFor(content float32) (w, gap float32, columns int) {
	gap = posterGap
	count := int((content + gap) / (narrowPoster + gap))
	count = min(max(count, 1), maxColumns)
	if content >= 760 && count < targetColumns {
		count = targetColumns
	}
	w = (content - gap*float32(count-1)) / float32(count)
	return w - 0.5, gap, count
}

// posterCard renders one search result using the shared poster component,
// omitting corner quality chips and showing the bookmark badge only when the
// title is followed or hovered.
func (p *Page) posterCard(c *ui.Context, t *ui.Theme, m locales.Messages, card source.Card, w float32, index int) {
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
		Keywords:  highlight(card.Title, p.submitted),
		Subtitle:  p.subtitle(m, card),
	}, w, index, poster.Actions{
		Open: func() { p.detail(card) },
		Follow: &poster.Follow{
			Ref:                 card.Ref,
			Label:               followLabel,
			On:                  following,
			OnlyWhenOnOrHovered: true,
			Toggle:              func() { p.toggleFollow(card) },
		},
	})
}

// subtitle is the card's second line: episode progress for series/anime, or
// "year · area" for movies and titles without episode counts.
func (p *Page) subtitle(m locales.Messages, card source.Card) string {
	if isShow(card) {
		if episodes, ok := seasonLine(m, card); ok {
			return episodes
		}
		if isUpdating(card) {
			return m.StatusUpdating()
		}
		return m.StatusCompleted()
	}
	if card.Year > 0 && card.Area != "" {
		return m.SearchYearArea(strconv.Itoa(card.Year), card.Area)
	}
	return strings.Join(captionParts(card), m.ListSeparator())
}

// idle draws the empty-keyword state: landscape "Recently searched" cards
// followed by portrait "Following" cards from the local library.
func (p *Page) idle(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	follows := p.follows()
	if len(p.history) == 0 && len(follows) == 0 {
		return
	}
	ui.Column(c).FillWidth().Gap(32).Children(func() {
		if len(p.history) > 0 {
			p.recentSection(c, t, m, width, recentLandscapeRatio)
		}
		if len(follows) > 0 {
			p.followingSection(c, t, m, width, follows)
		}
	})
}

// empty draws the left-aligned no-results message, the pill primary action,
// the quiet retry action, and portrait "Recently searched" cards below.
func (p *Page) empty(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	ui.Column(c).FillWidth().Gap(36).Children(func() {
		ui.Column(c).FillWidth().Padding(10, 0, 0, 0).Gap(10).Children(func() {
			ui.Text(c, m.SearchNoResults(p.submitted)).FontSize(22).FontWeight(600).
				TextColor(t.Text)
			ui.Text(c, m.SearchNoResultsHintAgain()).FontSize(14).
				TextColor(t.TextMuted)
			ui.Row(c).Padding(8, 0, 0, 0).AlignItems(ui.Center).Gap(16).Children(func() {
				if p.deps.OnBrowseLibrary != nil {
					browse := ui.ButtonBase(c).Key("search-browse-library").Height(36).Radius(999).
						PaddingX(18).Center().Label(m.SearchBrowseLibraryAction()).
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
				p.quietTextAction(c, t, m.SearchSearchAgain(), "search-retry", p.Retry)
			})
		})
		if len(p.history) > 0 {
			p.recentSection(c, t, m, width, recentPortraitRatio)
		}
	})
}

// recentSection draws the "Recently searched" heading and its card row in
// either landscape (idle) or portrait (empty) aspect ratio.
func (p *Page) recentSection(c *ui.Context, t *ui.Theme, m locales.Messages, width, ratio float32) {
	left, right := margins(width)
	content := width - left - right
	w, gap, columns := gridFor(content)
	shown := p.history
	if len(shown) > columns {
		shown = shown[:columns]
	}
	ui.Column(c).FillWidth().Gap(14).Children(func() {
		ui.Text(c, m.SearchRecentlySearched()).FontSize(13).TextColor(t.TextMuted)
		ui.Row(c).FillWidth().Wrap().Gap(gap).AlignItems(ui.Start).Children(func() {
			for _, entry := range shown {
				p.recentCard(c, t, m, entry, w, ratio)
			}
		})
	})
}

func (p *Page) recentCard(c *ui.Context, t *ui.Theme, m locales.Messages, entry HistoryEntry, w, ratio float32) {
	radius := float32(12)
	if ratio < 1 {
		radius = 10
	}
	col := ui.Column(c).Key("recent-card:" + entry.Keyword).Width(w).Gap(8)
	col.Children(func() {
		btn := ui.ButtonBase(c).Width(w).Height(w * ratio).Radius(radius).Clip().
			Background(t.Surface).Label(entry.Keyword)
		btn.Children(func() {
			p.artworkOrPlaceholder(c, t, entry.PosterURL)
		})
		if btn.Clicked() {
			p.Search(entry.Keyword)
		}
		ui.Column(c).FillWidth().Gap(2).Children(func() {
			ui.Text(c, entry.Keyword).FontSize(14).FontWeight(600).TextColor(t.Text).MaxLines(1)
			ui.Text(c, m.SearchTitles(entry.Count)).FontSize(12).TextColor(t.TextMuted).MaxLines(1)
		})
	})
}

// followingSection draws the idle "Following" row from the local library.
func (p *Page) followingSection(c *ui.Context, t *ui.Theme, m locales.Messages, width float32, follows []library.Follow) {
	left, right := margins(width)
	content := width - left - right
	w, gap, columns := gridFor(content)
	shown := follows
	if len(shown) > columns*2 {
		shown = shown[:columns*2]
	}
	ui.Column(c).FillWidth().Gap(14).Children(func() {
		ui.Text(c, m.SearchFollowing()).FontSize(13).TextColor(t.TextMuted)
		ui.Row(c).FillWidth().Wrap().Gap(gap).AlignItems(ui.Start).Children(func() {
			for _, f := range shown {
				p.followCard(c, t, f, w)
			}
		})
	})
}

func (p *Page) followCard(c *ui.Context, t *ui.Theme, f library.Follow, w float32) {
	col := ui.Column(c).Key("follow-card:" + f.Media.String()).Width(w).Gap(8)
	col.Children(func() {
		btn := ui.ButtonBase(c).Width(w).Height(w * poster.Ratio).Radius(12).Clip().
			Background(t.Surface).Label(f.Title)
		btn.Children(func() {
			p.artworkOrPlaceholder(c, t, f.PosterURL)
		})
		if btn.Clicked() && p.deps.OnDetail != nil {
			p.deps.OnDetail(f.Media)
		}
		ui.Text(c, f.Title).FontSize(14).FontWeight(600).TextColor(t.Text).MaxLines(1)
	})
}

func (p *Page) artworkOrPlaceholder(c *ui.Context, t *ui.Theme, posterURL string) {
	if posterURL != "" && p.deps.Images != nil {
		if bitmap := p.deps.Images.Bitmap(posterURL); bitmap != nil {
			ui.Image(c, bitmap).Absolute().Left(0).Right(0).Top(0).Bottom(0).
				Fit(ui.Cover).Transition(imageIn)
			return
		}
		p.invalidate()
	}
	ui.Column(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).
		Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, icons.Parse("clapperboard-linear")).Size(28, 28).
			TextColor(t.TextMuted).Opacity(0.45)
	})
}

// errorView shows the error message and a pill retry button, left-aligned with
// the rest of the search page.
func (p *Page) errorView(c *ui.Context, t *ui.Theme, m locales.Messages) {
	ui.Column(c).FillWidth().Padding(10, 0, 8, 0).Gap(10).Children(func() {
		ui.Text(c, m.LibraryError()).FontSize(22).FontWeight(600).TextColor(t.Text)
		ui.Text(c, p.err.Error()).FontSize(13).TextColor(t.TextMuted).MaxLines(3)
		ui.Row(c).Padding(6, 0, 0, 0).Children(func() {
			button := ui.ButtonBase(c).Key("search-retry").Height(36).Radius(999).
				PaddingX(18).Center().Label(m.Retry()).
				Background(t.Inverse).TextColor(t.InverseText)
			if button.Hovered() {
				button.Background(t.Inverse.Mix(t.InverseText, 0.08))
			}
			button.Children(func() {
				ui.Text(c, m.Retry()).FontSize(13).FontWeight(600).TextColor(t.InverseText)
			})
			if button.Clicked() {
				p.Retry()
			}
		})
	})
}

// group is one kind of title and the cards of that kind.
type group struct {
	kind  source.Kind
	cards []source.Card
}

// kindOrder is the order the filter tabs appear in.
var kindOrder = []source.Kind{source.Series, source.Movie, source.Anime, source.Variety}

// groupByKind sorts the cards into groups, one per kind that answered, in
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

// highlight splits title at every plain occurrence of keyword, so the words
// the user typed show in the accent.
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

// captionParts are the poster foot's facts: the year and area.
func captionParts(card source.Card) []string {
	var parts []string
	if card.Year > 0 {
		parts = append(parts, strconv.Itoa(card.Year))
	}
	if card.Area != "" {
		parts = append(parts, card.Area)
	}
	return parts
}

// isShow reports whether a card is an episodic series or animation.
func isShow(card source.Card) bool {
	return card.Kind == source.Series || card.Kind == source.Anime
}

// seasonLine is the episodes a show has reached, when its remarks name a count.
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

// episodeCount reads the number before epUnit.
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

func isDigit(r rune) bool { return r >= '0' && r <= '9' }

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
