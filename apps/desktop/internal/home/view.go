package home

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/icons"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/poster"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/locales"
)

const (
	// minCardWidth keeps a continue-watching card legible when the window
	// narrows; the column count follows from it.
	minCardWidth  = 150
	heroMinHeight = 320
	heroMaxHeight = 460
	// heroWideShare is the share of the window's height the full-bleed hero
	// takes in the wide layout; a docked page uses heroDockedShare so copy
	// and actions stay comfortable above the fold.
	heroWideShare   = 0.50
	heroDockedShare = 0.46
	captionWidth    = 580
	actionHeight    = 46
	sectionGap      = 40
	cardGap         = 14
	posterGap       = 16
	minPosterWidth  = 128
	maxColumns      = 6

	// dayPosterLimit caps one day's shelf in the wide layout to one full
	// six-column row, matching the library grid's density and card size.
	dayPosterLimit = 6
	// dayPosterLimitDocked caps a docked window to two rows of two posters.
	dayPosterLimitDocked = 4

	// continueScrim is how tall the shading under a continue-watching frame's
	// track and play mark is, in share of the frame's height and in pixels.
	continueScrimShare = 0.55
	continueScrimMin   = 56

	// dayDot is the mark a day with updates wears in a window too narrow for
	// its count: the count is dropped, the news is not.
	dayDot = 5
	// dayCountWidth is the width under which the day drops its count.
	dayCountWidth = 76
)

// controlMotion carries hover and selection colors between states, matching the
// library page's tabs and filter controls.
var controlMotion = ui.ElementTransition{Duration: 140 * time.Millisecond, Colors: true}

// margins are the page's left and right gutters. The left clears the floating
// AppShell; the right uses PageGutter so wide pages align with Catalog and Search.
func margins(width float32) (left, right float32) {
	if design.Docked(width) {
		return design.NarrowGutter, design.NarrowGutter
	}
	return design.Inset(width), design.PageGutter
}

// View builds the Discover page inside the AppShell's content area.
func (p *Page) View(c *ui.Context) ui.Element {
	p.Start()
	p.setRedraw(c.Invalidate)
	t := c.Theme()
	m := locales.In(c.Locale())
	width, height := c.Size()
	snap := p.snapshot()
	// One frame, one banner: the sections and the slide the picture shows are
	// read together, so a source answer that lands mid-frame cannot leave the
	// frame a slide index its cards no longer have.
	featured, _ := p.banner()
	_, err := p.state()

	scroll := ui.Scroll(c).Fill().Background(t.Background).ScrollbarAxes(false, true).TrackScroll(&p.scroll)
	scroll.Children(func() {
		ui.Column(c).FillWidth().Children(func() {
			switch {
			case len(featured) > 0:
				p.heroView(c, t, m, width, height)
				p.sectionView(c, t, m, snap, width)
			case err != nil:
				p.errorView(c, t, m, err)
			default:
				ui.Column(c).FillWidth().
					Padding(design.PageTopInset(c.TitleBar().Bottom), design.Inset(width)).Gap(8).
					Children(func() {
						ui.Text(c, m.HomeLoading()).FontSize(14).TextColor(t.TextMuted)
					})
			}
		})
	})
	return scroll
}

func (p *Page) heroView(c *ui.Context, t *ui.Theme, m locales.Messages, width, height float32) {
	art := design.OnArtwork(t)
	featured, slide := p.banner()
	if slide >= len(featured) {
		return
	}
	card := featured[slide]
	heroHeight := heroBand(c.TitleBar().Bottom, width, height)
	hero := ui.Box(c).FillWidth().Height(heroHeight).Clip()
	hero.Children(func() {
		p.artwork(c, t, card.BackdropURL, card.PosterURL)

		// The scrims layer absolutely so they cover the artwork instead of
		// stacking beside it, and the last stop paints the page background
		// itself, leaving no line where the banner ends.
		ui.Box(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).Background(art.Dim)
		// Each scrim is a stop list: Start/End on a box gradient do not line
		// up with the box the way they read, stops do.
		ui.Box(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).LinearGradient(ui.LinearGradient{
			Angle: 90,
			Stops: []ui.GradientStop{
				{Color: art.ScrimSides, At: 0},
				{Color: art.ScrimSides.Mix(art.Deep, art.SideMid), At: art.SideMid},
				{Color: art.Deep.Mix(ui.Transparent, art.SideEnd), At: art.SideEnd},
				{Color: ui.Transparent, At: 1},
			},
		})
		ui.Box(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).LinearGradient(ui.LinearGradient{
			Angle: 180,
			Stops: []ui.GradientStop{
				{Color: ui.Transparent, At: 0},
				{Color: ui.Transparent, At: art.FadeStart},
				{Color: t.Background, At: art.FadePage},
				{Color: t.Background, At: 1},
			},
		})
		ui.Box(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).LinearGradient(ui.LinearGradient{
			Angle: 180,
			Stops: []ui.GradientStop{
				{Color: art.ScrimTop, At: 0},
				{Color: ui.Transparent, At: 0.34},
			},
		})

		bandBottom := p.heroCaption(c, t, m, card, heroHeight, width)
		if !design.Docked(width) {
			p.heroSlides(c, t, width, false, bandBottom)
		}
	})
	p.hovering = hero.Hovered()
}

// heroBand returns the full-bleed banner's height. It scales smoothly with the
// window while keeping enough room for the bottom-left caption and actions.
func heroBand(barBottom, width, height float32) float32 {
	if design.Docked(width) {
		return clamp(height*heroDockedShare, 280, 400)
	}
	floor := max(heroMinHeight, design.ChromeTop(barBottom)+240)
	return clamp(height*heroWideShare, floor, heroMaxHeight)
}

// artwork paints the slide's full-bleed still across the banner, crisp and
// unblurred, fading smoothly into the page background at the bottom.
func (p *Page) artwork(c *ui.Context, t *ui.Theme, backdrop, posterURL string) {
	url := backdrop
	if url == "" {
		url = posterURL
	}
	if p.deps.Images != nil {
		if bitmap := p.deps.Images.Bitmap(url); bitmap != nil {
			ui.Image(c, bitmap).Absolute().Left(0).Right(0).Top(0).Bottom(0).Fit(ui.Cover).
				MaskLinearGradient(ui.LinearGradient{
					Angle: 180,
					Stops: []ui.GradientStop{
						{Color: design.MaskOpaque(), At: 0},
						{Color: design.MaskOpaque(), At: 0.58},
						{Color: ui.Transparent, At: 1},
					},
				})
			return
		}
	}
	ui.Box(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).Gradient(t.Surface, t.Background, 160)
}

// heroCaption lays the title, compact metadata, overview and actions at the
// bottom-left of the full-bleed banner, Apple TV style.
func (p *Page) heroCaption(c *ui.Context, t *ui.Theme, m locales.Messages, card source.Card, heroHeight, width float32) float32 {
	art := design.OnArtwork(t)
	left, right := margins(width)
	titleSize := clamp(heroHeight*0.11, 30, 46)
	available := width - left - right
	copyWidth := clamp(available*0.58, 360, captionWidth)
	bottom := float32(36)
	docked := design.Docked(width)
	if docked {
		titleSize = clamp(heroHeight*0.10, 22, 32)
		copyWidth = available
		bottom = 18
	} else if copyWidth > available {
		copyWidth = available
	}

	column := ui.Column(c).Absolute().Left(left).Bottom(bottom).Width(copyWidth).Gap(12)
	if docked {
		column.Gap(9)
	}
	column.Children(func() {
		title := ui.Text(c, card.Title).FontSize(titleSize).Bold().TextColor(art.Ink)
		if docked {
			title.MaxLines(2)
		} else {
			title.MaxLines(1)
		}

		p.heroMeta(c, t, m, card)

		if card.Overview != "" {
			ui.Text(c, card.Overview).FontSize(13.5).LineHeight(1.55).
				TextColor(art.Muted).MaxLines(2)
		}

		p.heroActions(c, t, m, card)

		if message, ok := p.noticeText(m); ok {
			ui.Text(c, message).FontSize(11).TextColor(art.Muted)
		}

		if docked {
			p.heroSlides(c, t, width, true, 0)
		}
	})
	return bottom
}

func (p *Page) heroMeta(c *ui.Context, t *ui.Theme, m locales.Messages, card source.Card) {
	art := design.OnArtwork(t)
	var parts []string
	if card.Year > 0 {
		parts = append(parts, fmt.Sprint(card.Year))
	}
	for _, tag := range card.Tags {
		if len(parts) >= 3 {
			break
		}
		parts = append(parts, tag)
	}
	ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
		if len(parts) > 0 {
			ui.Text(c, strings.Join(parts, m.ListSeparator())).FontSize(12).TextColor(art.Muted)
		}
		p.qualityBadge(c, t, m, card)
		p.brandBadge(c, t, m, card)
	})
}

// qualityBadge states the hero print's resolution as a subtle plate matching
// the library poster badges so it never competes with the primary play action.
func (p *Page) qualityBadge(c *ui.Context, t *ui.Theme, m locales.Messages, card source.Card) {
	label := m.QualityHd()
	if hasQuality(card, "4K") {
		label = m.Quality4k()
	}
	bg, ink := design.PosterBadge()
	ui.Row(c).AlignItems(ui.Center).Gap(4).Radius(6).Padding(3, 8).
		Background(bg).Children(func() {
		head, tail := splitBadge(label)
		ui.Text(c, head).FontSize(11).Bold().TextColor(ink)
		if tail != "" {
			ui.Text(c, tail).FontSize(10.5).TextColor(ink.Mix(ui.Transparent, 0.25))
		}
	})
}

// brandBadge tags a title with its brand pill, and only when the source itself
// states the brand: a print's remarks or tags carry the mark, so a title that
// says nothing gets no chip. An unconditional badge would put a brand on every
// slide, which is a claim about the print that no source made.
func (p *Page) brandBadge(c *ui.Context, t *ui.Theme, m locales.Messages, card source.Card) {
	if !hasBrand(card) {
		return
	}
	bg, mark, fg := design.BrandBadge()
	ui.Row(c).AlignItems(ui.Center).Gap(6).Radius(6).Padding(4, 9).Background(bg).Children(func() {
		ui.Box(c).Size(11, 11).Radius(3).Background(mark)
		ui.Text(c, m.DolbyVision()).FontSize(11).TextColor(fg)
	})
}

// hasQuality reports whether a card advertises want in its remarks or tags,
// which is how a source flags a print's resolution.
func hasQuality(card source.Card, want string) bool {
	if strings.Contains(strings.ToUpper(card.Remarks), want) {
		return true
	}
	for _, tag := range card.Tags {
		if strings.Contains(strings.ToUpper(tag), want) {
			return true
		}
	}
	return false
}

// hasBrand reports whether the source states the title's print is Dolby Vision.
// The mark is the brand's, so it is only shown on the source's own word: in the
// remarks, or among one of the tags.
func hasBrand(card source.Card) bool {
	for _, candidate := range append([]string{card.Remarks}, card.Tags...) {
		lower := strings.ToLower(candidate)
		if strings.Contains(lower, "dolby vision") || strings.Contains(lower, "dolby-vision") {
			return true
		}
	}
	return false
}

// splitBadge separates a quality label into its headline figure and the words
// after it, so "4K Ultra HD" reads as a bold "4K" beside a quieter "Ultra HD".
func splitBadge(label string) (head, tail string) {
	label = strings.TrimSpace(label)
	if i := strings.IndexAny(label, " \u3000"); i >= 0 {
		return label[:i], strings.TrimSpace(label[i:])
	}
	return label, ""
}

func (p *Page) heroActions(c *ui.Context, t *ui.Theme, m locales.Messages, card source.Card) {
	ctrlBg, ctrlBorder := design.ControlSurface(t)
	ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Wrap().Children(func() {
		// A button already lays its children out in a row, so the icon and
		// label are direct children and every action shares one height.
		play := ui.ButtonBase(c).Key("hero-play").Height(actionHeight).Radius(12).PaddingX(26).Gap(10).
			Background(t.Inverse).TextColor(t.InverseText).Label(m.PlayAction()).Transition(controlMotion)
		if play.Hovered() {
			play.Background(t.Inverse.Mix(t.InverseText, 0.08))
		}
		play.Children(func() {
			ui.Icon(c, icons.Parse("play-bold")).Size(14, 14)
			ui.Text(c, m.PlayAction()).FontSize(13).Bold()
		})
		if play.Clicked() {
			p.play(card)
		}

		details := ui.ButtonBase(c).Key("hero-details").Height(actionHeight).Radius(12).PaddingX(24).Gap(10).
			Background(ctrlBg).Border(1, ctrlBorder).TextColor(t.Text).Label(m.Details()).Transition(controlMotion)
		if details.Hovered() {
			details.Background(t.SurfaceHover)
		}
		details.Children(func() {
			ui.Icon(c, icons.Parse("info-circle-linear")).Size(14, 14)
			ui.Text(c, m.Details()).FontSize(13)
		})
		if details.Clicked() {
			p.detail(card)
		}

		following := p.deps.Library != nil && p.deps.Library.IsFollowing(card.Ref)
		followLabel := m.Follow()
		if following {
			followLabel = m.FollowingShow()
		}
		follow := ui.ButtonBase(c).Key("hero-follow").Size(actionHeight, actionHeight).Radius(12).
			Background(ctrlBg).Border(1, ctrlBorder).Label(followLabel).TextColor(t.Text).
			Tooltip(followLabel).Transition(controlMotion)
		if following {
			follow.Background(design.CategoryWash(t)).
				Border(1.5, ui.RGBA(t.Accent.R, t.Accent.G, t.Accent.B, 0.55)).
				TextColor(t.Accent)
		} else if follow.Hovered() {
			follow.Background(t.SurfaceHover)
		}
		follow.Children(func() {
			name := "bookmark-linear"
			if following {
				name = "bookmark-bold"
			}
			ui.Icon(c, icons.Parse(name)).Size(17, 17)
		})
		if follow.Clicked() {
			p.toggleFollow(card)
		}
	})
}

// heroSlides is the minimal pill indicator in the banner's bottom-right corner
// (or inline under the actions on a docked window), Apple TV style.
func (p *Page) heroSlides(c *ui.Context, t *ui.Theme, width float32, inline bool, bottom float32) {
	art := design.OnArtwork(t)
	featured, hero := p.banner()
	if len(featured) < 2 {
		return
	}
	_, right := margins(width)
	row := ui.Row(c).AlignItems(ui.Center).Gap(6)
	if inline {
		row.FillWidth().Padding(4, 0, 0, 0)
	} else {
		row.Absolute().Right(right).Bottom(bottom)
	}
	row.Children(func() {
		for i, slide := range featured {
			index := i
			active := index == hero
			w := float32(8)
			if active {
				w = 24
			}
			pill := ui.ButtonBase(c).Size(w, 6).Radius(3).Label(slide.Title).Tooltip(slide.Title)
			if active {
				pill.Background(art.Ink)
			} else if pill.Hovered() {
				pill.Background(art.Muted)
			} else {
				pill.Background(art.Track)
			}
			if pill.Clicked() {
				p.Show(index)
			}
		}
	})
}

func (p *Page) sectionView(c *ui.Context, t *ui.Theme, m locales.Messages, snap library.Snapshot, width float32) {
	left, right := margins(width)
	ui.Column(c).FillWidth().Padding(design.PageTop, right, 64+design.BottomClearance(width), left).
		Gap(sectionGap).Children(func() {
		p.continueSection(c, t, m, snap, width)
		p.weekSection(c, t, m, snap, width)
	})
}

func (p *Page) sectionHeader(c *ui.Context, t *ui.Theme, title string, trailing func()) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(19).Bold().TextColor(t.Text)
		ui.Spacer(c)
		if trailing != nil {
			trailing()
		}
	})
}

func (p *Page) continueSection(c *ui.Context, t *ui.Theme, m locales.Messages, snap library.Snapshot, width float32) {
	ui.Column(c).FillWidth().Gap(16).Children(func() {
		p.sectionHeader(c, t, m.ContinueWatching(), func() {
			all := ui.ButtonBase(c).Height(28).Padding(0, 10).Radius(8).Label(m.ViewAll()).Transition(controlMotion)
			ink := t.TextMuted
			if all.Hovered() {
				all.Background(t.SurfaceHover)
				ink = t.Text
			}
			all.Children(func() {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Text(c, m.ViewAll()).FontSize(12).TextColor(ink)
					ui.Icon(c, icons.Parse("alt-arrow-right-linear")).Size(14, 14).TextColor(ink)
				})
			})
			if all.Clicked() && p.deps.OnAll != nil {
				p.deps.OnAll()
			}
		})

		if len(snap.Continues) == 0 {
			p.emptyPanel(c, t, m.EmptyContinue(), m.EmptyContinueHint())
			return
		}
		left, right := margins(width)
		available := width - left - right
		columns := 4
		switch {
		case available < 2*minCardWidth+cardGap:
			columns = 1
		case available < 3*minCardWidth+2*cardGap:
			columns = 2
		case available < 4*minCardWidth+3*cardGap:
			columns = 3
		}
		cardW := (available - float32(columns-1)*cardGap) / float32(columns)
		if cardW < minCardWidth {
			cardW = minCardWidth
		}
		ui.Row(c).FillWidth().Gap(cardGap).AlignItems(ui.Start).Children(func() {
			for i, progress := range snap.Continues {
				if i >= columns {
					break
				}
				p.continueCard(c, t, m, progress, cardW)
			}
		})
	})
}

func (p *Page) continueCard(c *ui.Context, t *ui.Theme, m locales.Messages, progress library.Progress, w float32) {
	art := design.OnArtwork(t)
	card := source.Card{Ref: progress.Media, Title: progress.Title, PosterURL: progress.PosterURL}
	button := ui.ButtonBase(c).Key("continue:" + progress.Media.String()).Width(w).Radius(12).Label(progress.Title).Background(ui.Transparent)
	lifted := button.Hovered() || button.FocusWithin()
	button.Children(func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			frame := ui.Box(c).FillWidth().Height(w * 9 / 16).Radius(12).Clip().Background(t.Surface)
			frame.Children(func() {
				if p.deps.Images != nil {
					if bitmap := p.deps.Images.Bitmap(progress.PosterURL); bitmap != nil {
						ui.Image(c, bitmap).Fill().Fit(ui.Cover)
					}
				}
				// A still can be almost white, so the track and the play mark
				// get a foot of their own: the shading is the frame's height,
				// so it holds on a wide card and a narrow one alike.
				height := float32(continueScrimMin)
				if share := w * 9 / 16 * continueScrimShare; share > height {
					height = share
				}
				ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(height).LinearGradient(ui.LinearGradient{
					Angle: 180,
					Stops: []ui.GradientStop{
						{Color: ui.Transparent, At: 0},
						{Color: art.Foot.Mix(ui.Transparent, 0.35), At: 0.45},
						{Color: art.Foot, At: 1},
					},
				})
				if lifted {
					ui.Box(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).Center().Children(func() {
						ui.Box(c).Size(36, 36).Radius(18).Background(design.PosterPlayDisc()).Center().
							Children(func() {
								ui.Icon(c, icons.Parse("play-bold")).Size(14, 14).TextColor(design.PosterPlayInk())
							})
					})
				}
				if progress.Duration > 0 {
					p.track(c, t, progress)
				}
				ui.Icon(c, icons.Parse("play-bold")).Absolute().Right(10).Bottom(14).Size(12, 12).
					TextColor(art.Ink).Shadow(0, 1, 2, 0, design.PlayMarkShadow())
			})
			frame.DrawOver(func(painter *ui.Painter, r ui.Rect) {
				painter.Stroke(r, art.Border, 12, 1)
			})
			if lifted {
				frame.AnimatePose(ui.Pose{Y: -3, Scale: 1.012}, ui.Snappy)
			}
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, progress.Title).FontSize(13).Bold().TextColor(t.Text).MaxLines(1)
				ui.Spacer(c)
				if left := progress.Remaining(); left > 0 {
					ui.Text(c, p.timeLeft(m, left)).FontSize(11).
						TextColor(t.TextMuted).MaxLines(1)
				}
			})
		})
	})
	if button.Clicked() {
		p.play(card)
	}
}

// track draws the watched part of an episode along the bottom of its frame. The
// filled part goes first and the unfilled one covers the rest of the line, so
// the accent is what a viewer sees as progress.
func (p *Page) track(c *ui.Context, t *ui.Theme, progress library.Progress) {
	art := design.OnArtwork(t)
	watched := float32(progress.Position.Seconds() / progress.Duration.Seconds() * 100)
	ui.Row(c).Absolute().Left(10).Right(10).Bottom(10).Height(3).Radius(2).Children(func() {
		ui.Box(c).Height(3).Radius(2).Background(t.Accent).WidthPercent(clamp(watched, 0, 100))
		ui.Box(c).Height(3).Radius(2).Background(art.Track).FillWidth()
	})
}

func (p *Page) weekSection(c *ui.Context, t *ui.Theme, m locales.Messages, snap library.Snapshot, width float32) {
	now := p.deps.Now()
	start := weekStart(now)
	days := [7]time.Time{}
	for i := range days {
		days[i] = start.AddDate(0, 0, i)
	}
	today := weekdayIndex(now)
	if p.selected < 0 || p.selected > 6 {
		p.selected = today
	}
	day := days[p.selected]
	updates := updatesOn(snap.Follows, day)
	scheduled, asked := p.dayUpdates(p.selected)
	loading := p.dayLoading(p.selected)

	ui.Column(c).FillWidth().Gap(16).Children(func() {
		p.sectionHeader(c, t, m.ThisWeek(), func() {
			opts := i18n.DateOptions{Skeleton: "MMMd"}
			ui.Text(c, m.WeekRange(
				i18n.FormatDate(c.Locale(), start, opts),
				i18n.FormatDate(c.Locale(), days[6], i18n.DateOptions{Skeleton: "d"}),
			)).FontSize(12).TextColor(t.TextMuted)
		})

		left, right := margins(width)
		available := width - left - right
		gap, low := float32(8), float32(84)
		if design.Docked(width) {
			gap, low = 6, 44
		}
		cellW := clamp((available-6*gap)/7, low, 160)
		ui.Row(c).FillWidth().Gap(gap).Children(func() {
			for i, item := range days {
				p.dayCell(c, t, m, item, i, today, cellW, snap)
			}
		})

		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.FormatDate(c.Locale(), day, i18n.DateOptions{Skeleton: "MMMMd"})).
				FontSize(12).TextColor(t.TextMuted)
			ui.Spacer(c)
			if loading {
				ui.Text(c, m.LibraryLoading()).FontSize(12).TextColor(t.TextMuted)
			} else if count := len(scheduled); asked && count > 0 {
				ui.Text(c, m.Updates(count)).FontSize(12).TextColor(t.TextMuted)
			} else if len(updates) > 0 {
				ui.Text(c, m.Updates(len(updates))).FontSize(12).TextColor(t.TextMuted)
			}
		})

		switch {
		case len(snap.Follows) == 0 && len(scheduled) == 0 && !loading:
			p.emptyPanel(c, t, m.EmptyWeek(), m.EmptyContinueHint())
		case len(scheduled) > 0:
			p.dayPosters(c, t, m, scheduled, available, design.Docked(width))
		case loading:
			p.emptyPanel(c, t, m.LibraryLoading(), m.EmptyContinueHint())
		case len(updates) > 0:
			columns, posterW := posterGrid(available, design.Docked(width))
			_ = columns
			ui.Row(c).FillWidth().Gap(posterGap).AlignItems(ui.Start).Wrap().Children(func() {
				for i, follow := range updates {
					p.posterCard(c, t, m, follow, posterW, i)
				}
			})
		}
	})
}

// posterGrid matches the library and following pages: up to six columns on a
// wide window, two columns on a docked one, with the shared poster gap.
func posterGrid(available float32, docked bool) (columns int, cardW float32) {
	if docked {
		columns = 2
	} else {
		columns = int((available + posterGap) / (minPosterWidth + posterGap))
		if columns < 1 {
			columns = 1
		}
		if columns > maxColumns {
			columns = maxColumns
		}
	}
	cardW = (available-posterGap*float32(columns-1))/float32(columns) - 0.5
	return columns, cardW
}

// dayPosters lays out one day's scheduled titles using the same six-column
// grid as the library page (one full row wide, two rows of two when docked).
func (p *Page) dayPosters(c *ui.Context, t *ui.Theme, m locales.Messages, scheduled []source.Update, available float32, docked bool) {
	_, posterW := posterGrid(available, docked)
	limit := dayPosterLimit
	if docked {
		limit = dayPosterLimitDocked
	}
	if limit > len(scheduled) {
		limit = len(scheduled)
	}
	ui.Row(c).FillWidth().Gap(posterGap).AlignItems(ui.Start).Wrap().Children(func() {
		for i := 0; i < limit; i++ {
			p.updateCard(c, t, m, scheduled[i], posterW, i)
		}
	})
}

// dayCell is one day of the week strip. The day the viewer picked wears the
// same accent wash and soft accent ring as the library's selected category tab;
// unselected days sit on the shared control surface with a subtle border.
func (p *Page) dayCell(c *ui.Context, t *ui.Theme, m locales.Messages, day time.Time, index, today int, w float32, snap library.Snapshot) {
	count := len(updatesOn(snap.Follows, day))
	if scheduled, ok := p.dayUpdates(index); ok && len(scheduled) > 0 {
		count = len(scheduled)
	}
	selected := index == p.selected
	bg, border := design.ControlSurface(t)
	cell := ui.ButtonBase(c).Key(fmt.Sprintf("day:%d", index)).Width(w).Radius(14).Padding(10, 12).
		Label(m.Updates(count)).Transition(controlMotion)
	ink := t.TextMuted
	switch {
	case selected:
		cell.Background(design.CategoryWash(t)).Border(1.5, ui.RGBA(t.Accent.R, t.Accent.G, t.Accent.B, 0.55))
		ink = t.Text
	default:
		cell.Background(bg).Border(1, border)
		if cell.Hovered() {
			cell.Background(t.SurfaceHover)
			ink = t.Text
		}
	}
	cell.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
					weekday := strings.ToUpper(i18n.FormatDate(c.Locale(), day, i18n.DateOptions{Skeleton: "EEE"}))
					if index == today {
						weekday = m.Today()
					}
					ui.Text(c, weekday).FontSize(10).TextColor(ink)
					if index == today {
						ui.Box(c).Size(4, 4).Radius(2).Background(t.Accent)
					}
				})
				ui.Text(c, fmt.Sprintf("%02d", day.Day())).FontSize(19).Bold().TextColor(ink)
			})
			ui.Spacer(c)
			switch {
			case count == 0:
			case w >= dayCountWidth:
				ui.Text(c, fmt.Sprint(count)).FontSize(12).TextColor(ink)
			default:
				ui.Box(c).Size(dayDot, dayDot).Radius(dayDot / 2).Background(t.Accent)
			}
		})
	})
	if cell.Clicked() {
		p.selectDay(index)
	}
}

// updateCard is one title the source schedules for a day: its poster, quality
// and updating badges, hover follow switch, title and the status line the
// source states.
func (p *Page) updateCard(c *ui.Context, t *ui.Theme, m locales.Messages, update source.Update, w float32, index int) {
	statusBg, statusFg := design.PosterStatus(true)
	qualityBg, qualityFg := design.PosterBadge()
	quality := m.QualityHdShort()
	if hasQuality(update.Card, "4K") {
		quality = m.Quality4kShort()
	}
	following := p.deps.Library != nil && p.deps.Library.IsFollowing(update.Card.Ref)
	followLabel := m.Follow()
	if following {
		followLabel = m.FollowingShow()
	}
	p.poster.View(c, t, m, poster.Card{
		Ref:       update.Card.Ref,
		Title:     update.Title,
		PosterURL: update.Card.PosterURL,
		Badges: []poster.Badge{
			{Label: quality, Background: qualityBg, Ink: qualityFg},
			{Label: m.StatusUpdating(), Background: statusBg, Ink: statusFg},
		},
		Subtitle: update.Note,
	}, w, index, poster.Actions{
		Open: func() { p.detail(update.Card) },
		Follow: &poster.Follow{
			Ref:                 update.Card.Ref,
			Label:               followLabel,
			On:                  following,
			OnlyWhenOnOrHovered: true,
			Toggle:              func() { p.toggleFollow(update.Card) },
		},
	})
}

func (p *Page) posterCard(c *ui.Context, t *ui.Theme, m locales.Messages, follow library.Follow, w float32, index int) {
	card := source.Card{Ref: follow.Media, Title: follow.Title, PosterURL: follow.PosterURL}
	following := p.deps.Library != nil && p.deps.Library.IsFollowing(follow.Media)
	followLabel := m.Follow()
	if following {
		followLabel = m.FollowingShow()
	}
	p.poster.View(c, t, m, poster.Card{
		Ref:       follow.Media,
		Title:     follow.Title,
		PosterURL: follow.PosterURL,
		// The update date under the title, the one fact the library keeps
		// about a follow besides its artwork.
		Subtitle: p.followMeta(c, follow),
	}, w, index, poster.Actions{
		Open: func() { p.detail(card) },
		Follow: &poster.Follow{
			Ref:                 follow.Media,
			Label:               followLabel,
			On:                  following,
			OnlyWhenOnOrHovered: true,
			Toggle:              func() { p.toggleFollow(card) },
		},
	})
}

// followMeta writes the day a followed series last updated, the one fact the
// library keeps about each follow beyond its title and artwork.
func (p *Page) followMeta(c *ui.Context, follow library.Follow) string {
	if follow.UpdatedAt.IsZero() {
		return ""
	}
	return i18n.FormatDate(c.Locale(), follow.UpdatedAt, i18n.DateOptions{Skeleton: "MMMd"})
}

func (p *Page) emptyPanel(c *ui.Context, t *ui.Theme, title, hint string) {
	ui.Column(c).FillWidth().Radius(14).Background(t.Surface).Border(1, t.Border).
		Padding(18, 20).Gap(4).Children(func() {
		ui.Text(c, title).FontSize(13).Bold().TextColor(t.Text)
		ui.Text(c, hint).FontSize(12).TextColor(t.TextMuted)
	})
}

// errorView is the page's failure: the text stays clear of the floating
// navigation, and the failure itself is passed in rather than read from the
// page, so one frame draws one answer.
func (p *Page) errorView(c *ui.Context, t *ui.Theme, m locales.Messages, err error) {
	// The inset keeps the text clear of the floating navigation, and the
	// retry button is sized to its label rather than the page: a failure to
	// load is a short message, and a full-width button reads as the point of
	// the page.
	width, _ := c.Size()
	ui.Column(c).FillWidth().Padding(design.PageTopInset(c.TitleBar().Bottom), design.Inset(width)).
		Gap(12).Children(func() {
		ui.Text(c, m.HomeError()).FontSize(18).Bold().TextColor(t.Text)
		if err != nil {
			ui.Text(c, err.Error()).FontSize(12).TextColor(t.TextMuted).MaxLines(3)
		}
		// A signed source fails this way for one fixable reason: the machine
		// has no value for the variable the rule names. Only
		// ErrMissingCredential means the key is absent locally; an upstream
		// 403/unauthorized (for example a CDN block page) is not solved by
		// entering a key in Settings.
		if kind, ok := source.KindOf(err); ok && kind == source.ErrMissingCredential {
			ui.Text(c, m.AccessKeyNeeded()).FontSize(12).TextColor(t.TextMuted)
		}
		ui.Row(c).Children(func() {
			retry := ui.ButtonBase(c).Height(34).Radius(10).PaddingX(16).Label(m.Retry()).
				Background(t.Inverse).TextColor(t.InverseText)
			if retry.Hovered() {
				retry.Background(t.Inverse.Mix(t.InverseText, 0.08))
			}
			retry.Children(func() {
				ui.Text(c, m.Retry()).FontSize(12).Bold().TextColor(t.InverseText)
			})
			if retry.Clicked() {
				p.Retry()
			}
		})
	})
}

func (p *Page) noticeText(m locales.Messages) (string, bool) {
	switch p.currentNotice() {
	case noticePlayer:
		return m.PlayerSoon(), true
	case noticeDetail:
		return m.DetailSoon(), true
	case noticeFollowed:
		return m.FollowedFlash(), true
	case noticeUnfollowed:
		return m.UnfollowedFlash(), true
	}
	return "", false
}

// timeLeft writes a duration with the units of the current language.
func (p *Page) timeLeft(m locales.Messages, d time.Duration) string {
	hours := int(d / time.Hour)
	minutes := int(d/time.Minute) % 60
	var parts []string
	if hours > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", hours, m.HoursShort()))
	}
	if minutes > 0 || hours == 0 {
		parts = append(parts, fmt.Sprintf("%d %s", minutes, m.MinutesShort()))
	}
	return m.TimeLeft(strings.Join(parts, " "))
}

func clamp(value, low, high float32) float32 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}
