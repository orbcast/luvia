package tests

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/home"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/source"
)

// aSunday is the page's clock: the last day of the week from Monday the 9th.
var aSunday = time.Date(2026, 11, 15, 20, 0, 0, 0, time.Local)

func dune() source.Card {
	return source.Card{Ref: fakeRef("dune"), Title: "Dune", Kind: source.Movie, Year: 2021,
		Tags: []string{"Sci-Fi", "Adventure", "Drama"}, Overview: "A duke's son leads desert warriors.",
		PosterURL: "https://cdn.example/dune.jpg", BackdropURL: "https://cdn.example/dune-wide.jpg"}
}

func severance() source.Card {
	return source.Card{Ref: fakeRef("severance"), Title: "Severance", Kind: source.Series, Year: 2022,
		PosterURL: "https://cdn.example/sev.jpg"}
}

func homeOf(cards ...source.Card) func() (source.Home, error) {
	return func() (source.Home, error) {
		return source.Home{Sections: []source.Section{
			{ID: "latest", Title: "Latest", Cards: []source.Card{severance()}},
			{ID: "featured", Title: "Featured", Cards: cards},
		}}, nil
	}
}

// discover opens the page over src and gives it what it asked for.
func discover(st *stand, src source.Source, change func(*home.Deps), width, height int) *ui.Tester {
	st.t.Helper()
	deps := home.Deps{Source: src, Shelf: st.shelf, Images: st.images, Room: st.Room, Run: st.Run,
		Now: func() time.Time { return aSunday }, Play: func(source.Card) {}, Detail: func(source.Card) {}, All: func() {}}
	if change != nil {
		change(&deps)
	}
	page := home.New(deps)
	st.t.Cleanup(page.Close)
	tt := st.open(page.View, width, height)
	st.settle()
	tt.Advance(time.Second)
	return tt
}

func withUpdates(d *home.Deps) { d.Updates = true }

func TestDiscoverShowsTheFeaturedTitle(t *testing.T) {
	st := newStand(t)
	var played, opened []source.Ref
	all := 0
	src := &stub{home: homeOf(dune(), severance())}
	tt := discover(st, src, func(d *home.Deps) {
		d.Play = func(c source.Card) { played = append(played, c.Ref) }
		d.Detail = func(c source.Card) { opened = append(opened, c.Ref) }
		d.All = func() { all++ }
	}, 1440, 900)
	want(t, tt, "2021", "Sci-Fi", english.QualityHd(), english.ContinueWatching(), english.EmptyContinue(),
		english.EmptyContinueHint(), english.ThisWeek(), english.EmptyWeek())
	if n := src.homesAsked(); n != 1 {
		t.Fatalf("the home was asked for %d times", n)
	}
	click(t, tt, english.PlayAction())
	click(t, tt, english.Details())
	click(t, tt, english.ViewAll())
	if !slices.Equal(played, []source.Ref{fakeRef("dune")}) || !slices.Equal(opened, played) || all != 1 {
		t.Fatalf("played %v, opened %v, the library %d times", played, opened, all)
	}
}

func TestDiscoverShowsCoverOnHero(t *testing.T) {
	solid := func(w, h int, c color.RGBA) []byte {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for i := 0; i < len(img.Pix); i += 4 {
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	render := func(backdropW, backdropH, width, height int) (*ui.Tester, image.Rectangle) {
		st := newStand(t)
		backdrop := solid(backdropW, backdropH, color.RGBA{R: 20, G: 60, B: 180, A: 255})
		poster := solid(300, 400, color.RGBA{R: 255, G: 0, B: 0, A: 255})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			if r.URL.Path == "/poster.png" {
				_, _ = w.Write(poster)
				return
			}
			_, _ = w.Write(backdrop)
		}))
		t.Cleanup(srv.Close)
		loader := media.New(t.TempDir(), media.Options{Client: srv.Client()})
		done := make(chan struct{}, 4)
		loader.SetRunner(func(fn func()) {
			fn()
			done <- struct{}{}
		})
		card := dune()
		card.BackdropURL = srv.URL + "/backdrop.png"
		card.PosterURL = srv.URL + "/poster.png"
		loader.BackdropArt(card.BackdropURL)
		loader.CoverArt(card.PosterURL)
		for range 2 {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("timed out waiting for artwork")
			}
		}
		st.images = loader
		tt := discover(st, &stub{home: homeOf(card)}, nil, width, height)
		shot := tt.Image()
		var box image.Rectangle
		for y := shot.Bounds().Min.Y; y < shot.Bounds().Max.Y; y++ {
			for x := shot.Bounds().Min.X; x < shot.Bounds().Max.X; x++ {
				r, g, b, _ := shot.At(x, y).RGBA()
				if r>>8 > 200 && g>>8 < 60 && b>>8 < 60 {
					pt := image.Pt(x, y)
					if box.Empty() {
						box = image.Rectangle{Min: pt, Max: pt}
					}
					box = box.Union(image.Rectangle{Min: pt, Max: pt.Add(image.Pt(1, 1))})
				}
			}
		}
		return tt, box
	}
	for _, tc := range []struct {
		backdropW, backdropH int
		width, height, cover float32
		stacked              bool
	}{
		{300, 200, 1440, 900, 244, false},
		{1920, 1080, 1440, 900, 244, false},
		{300, 200, 1000, 900, 180, false},
		{1920, 1080, 1000, 900, 180, false},
		{300, 200, 400, 760, 180, true},
		{1920, 1080, 400, 760, 180, true},
	} {
		tt, box := render(tc.backdropW, tc.backdropH, int(tc.width), int(tc.height))
		skew := 4*box.Dx() - 3*box.Dy()
		if skew < 0 {
			skew = -skew
		}
		if box.Empty() || skew > 4 {
			t.Fatalf("at %v (backdrop %dx%d), hero did not show a 3:4 clear cover: %v", tc.width, tc.backdropW, tc.backdropH, box)
		}
		k := float32(tt.Image().Bounds().Dx()) / tc.width
		got := ui.Rect{X: float32(box.Min.X) / k, Y: float32(box.Min.Y) / k,
			W: float32(box.Dx()) / k, H: float32(box.Dy()) / k}
		title, ok := tt.AccessByRole(ui.RoleHeading, "Dune")
		if !ok {
			t.Fatal("no title")
		}
		if got.X != design.PageGutter(tc.width) || got.W < tc.cover-1 || got.W > tc.cover+1 {
			t.Fatalf("at %v (backdrop %dx%d), cover at %v, want width %v at the gutter", tc.width, tc.backdropW, tc.backdropH, got, tc.cover)
		}
		if tc.stacked {
			if got.Y+got.H > title.Bounds.Y+2 {
				t.Fatalf("at %v (backdrop %dx%d), cover at %v overlaps title at %v", tc.width, tc.backdropW, tc.backdropH, got, title.Bounds)
			}
			continue
		}
		gap := title.Bounds.X - (got.X + got.W)
		if gap < 42 || gap > 46 {
			t.Fatalf("at %v (backdrop %dx%d), cover and title are %v apart: %v, title %v", tc.width, tc.backdropW, tc.backdropH, gap, got, title.Bounds)
		}
		play := find(t, tt, english.PlayAction())
		if bottom := got.Y + got.H; bottom < play.Y+play.H-2 || bottom > play.Y+play.H+2 {
			t.Fatalf("at %v (backdrop %dx%d), cover bottom %v does not align with actions bottom %v", tc.width, tc.backdropW, tc.backdropH, bottom, play.Y+play.H)
		}
	}
}

func TestDiscoverKeepsBackdropSharpAt4K(t *testing.T) {
	striped := func(w, h int) []byte {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			for x := range w {
				c := color.RGBA{R: 30, G: 60, B: 140, A: 255}
				if (x/120+y/120)%2 == 0 {
					c = color.RGBA{R: 220, G: 120, B: 40, A: 255}
				}
				img.SetRGBA(x, y, c)
			}
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	for _, tc := range []struct {
		name         string
		backW, backH int
	}{
		{"4K backdrop", 3840, 2160},
		{"1080p backdrop", 1920, 1080},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := newStand(t)
			backdrop := striped(tc.backW, tc.backH)
			poster := striped(300, 400)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "image/png")
				if r.URL.Path == "/poster.png" {
					_, _ = w.Write(poster)
					return
				}
				_, _ = w.Write(backdrop)
			}))
			t.Cleanup(srv.Close)
			loader := media.New(t.TempDir(), media.Options{Client: srv.Client()})
			done := make(chan struct{}, 4)
			loader.SetRunner(func(fn func()) {
				fn()
				done <- struct{}{}
			})
			card := dune()
			card.BackdropURL = srv.URL + "/backdrop.png"
			card.PosterURL = srv.URL + "/poster.png"
			loader.BackdropArt(card.BackdropURL)
			loader.CoverArt(card.PosterURL)
			for range 2 {
				select {
				case <-done:
				case <-time.After(5 * time.Second):
					t.Fatal("timed out waiting for artwork")
				}
			}
			st.images = loader
			tt := discover(st, &stub{home: homeOf(card)}, nil, 1440, 900)
			defer tt.Close()
			tt.Resize(3840, 2160)
			tt.Advance(200 * time.Millisecond)

			shot := tt.Image()
			w, h := shot.Bounds().Dx(), shot.Bounds().Dy()
			var sum, sum2 float64
			n := 0
			for y := h / 8; y < h*3/8; y += 8 {
				for x := w * 5 / 8; x < w*7/8; x += 8 {
					r, g, b, _ := shot.At(x, y).RGBA()
					lum := 0.299*float64(r>>8) + 0.587*float64(g>>8) + 0.114*float64(b>>8)
					sum += lum
					sum2 += lum * lum
					n++
				}
			}
			mean := sum / float64(n)
			std := math.Sqrt(max(sum2/float64(n)-mean*mean, 0))
			if std < 20 {
				t.Fatalf("%s at 3840x2160 collapsed into flat wash: lum_mean=%.1f lum_std=%.1f", tc.name, mean, std)
			}
		})
	}
}

func TestDiscoverFollowsTheFeaturedTitle(t *testing.T) {
	st := newStand(t)
	tt := discover(st, &stub{home: homeOf(dune())}, nil, 1440, 900)
	click(t, tt, english.Follow())
	if !st.follows("dune") {
		t.Fatal("the title was not followed")
	}
	want(t, tt, english.FollowedFlash())
	click(t, tt, english.FollowingShow())
	if st.follows("dune") {
		t.Fatal("the title is still followed")
	}
	want(t, tt, english.UnfollowedFlash())
	tt.Advance(6 * time.Second)
	wantNot(t, tt, english.UnfollowedFlash())
}

func TestDiscoverTurnsItsTitles(t *testing.T) {
	st := newStand(t)
	tt := discover(st, &stub{home: homeOf(dune(), severance())}, func(d *home.Deps) { d.Interval = 6 * time.Second }, 1440, 900)
	shown := func(name string) bool {
		_, ok := tt.AccessByRole(ui.RoleHeading, name)
		return ok
	}
	if !shown("Dune") {
		t.Fatalf("the first title is not up: %v", tt.Texts())
	}
	tt.Advance(7 * time.Second)
	if !shown("Severance") {
		t.Fatal("the still did not turn")
	}
	tt.Advance(6 * time.Second)
	if !shown("Dune") {
		t.Fatal("the still did not come around")
	}
	// The pointer resting on the still keeps it.
	tt.MoveTo(ui.Point{X: 900, Y: 300})
	tt.Advance(20 * time.Second)
	if !shown("Dune") {
		t.Fatal("the still turned under the pointer")
	}
	tab, ok := tt.AccessByRole(ui.RoleTab, "Severance")
	if !ok {
		t.Fatal("no dot for the second title")
	}
	tt.ClickAt(ui.Point{X: tab.Bounds.X + tab.Bounds.W/2, Y: tab.Bounds.Y + tab.Bounds.H/2})
	tt.Advance(time.Second)
	if !shown("Severance") {
		t.Fatal("the dot did not bring its title")
	}
	// A window nobody sees turns nothing.
	tt.MoveTo(ui.Point{X: -5, Y: -5})
	tt.SetWindowHidden(true)
	tt.Advance(20 * time.Second)
	if !shown("Severance") {
		t.Fatal("the still turned in a hidden window")
	}
	// Neither does one behind another, as while a title plays.
	tt.SetWindowHidden(false)
	tt.SetWindowActive(false)
	tt.Advance(20 * time.Second)
	if !shown("Severance") {
		t.Fatal("the still turned in a window at the back")
	}
	tt.SetWindowActive(true)
	tt.Advance(7 * time.Second)
	if !shown("Dune") {
		t.Fatal("the still did not go on in front")
	}
}

func TestDiscoverNamesThePrint(t *testing.T) {
	for _, tc := range []struct {
		remarks   string
		want, not []string
	}{
		{"", []string{english.QualityHd()}, []string{english.Quality4k(), english.DolbyVision()}},
		{"4K HDR", []string{english.Quality4k()}, []string{english.QualityHd(), english.DolbyVision()}},
		{"4K HDR · Dolby Vision", []string{english.Quality4k(), english.DolbyVision()}, nil},
	} {
		card := dune()
		card.Remarks = tc.remarks
		tt := discover(newStand(t), &stub{home: homeOf(card)}, nil, 1440, 900)
		want(t, tt, tc.want...)
		wantNot(t, tt, tc.not...)
	}
}

func TestDiscoverActionsShareOneHeight(t *testing.T) {
	tt := discover(newStand(t), &stub{home: homeOf(dune())}, nil, 1440, 900)
	play, details, follow := find(t, tt, english.PlayAction()), find(t, tt, english.Details()), find(t, tt, english.Follow())
	if play.H != 60 || details.H != play.H || follow.H != play.H || details.Y != play.Y || follow.Y != play.Y {
		t.Fatalf("the actions are not one row of 60: %v, %v, %v", play, details, follow)
	}
}

func TestDiscoverFitsANarrowWindow(t *testing.T) {
	for _, width := range []int{400, 460, 700} {
		tt := discover(newStand(t), &stub{home: homeOf(dune())}, nil, width, 760)
		gutter := design.PageGutter(float32(width))
		for _, label := range []string{english.PlayAction(), english.Details(), english.Follow(), "Dune"} {
			if r := find(t, tt, label); r.X < gutter-5 || r.X+r.W > float32(width)-gutter+5 {
				t.Fatalf("at %d, %q leaves the page: %v", width, label, r)
			}
		}
	}
}

func TestDiscoverFailureAndRetry(t *testing.T) {
	st := newStand(t)
	fail := true
	src := &stub{}
	src.home = func() (source.Home, error) {
		if fail {
			return source.Home{}, errors.New("boom")
		}
		return homeOf(dune())()
	}
	tt := discover(st, src, nil, 1440, 900)
	want(t, tt, english.HomeError(), "boom")
	if r := find(t, tt, english.HomeError()); r.Y < design.PageTop {
		t.Fatalf("the failure sits under the navigation: %v", r)
	}
	fail = false
	click(t, tt, english.Retry())
	want(t, tt, english.HomeLoading())
	st.settle()
	tt.Advance(time.Second)
	want(t, tt, dune().Overview)
	wantNot(t, tt, "boom")
}

func TestDiscoverWithoutASource(t *testing.T) {
	want(t, discover(newStand(t), nil, nil, 1440, 900), english.HomeError(), english.Retry())
}

func TestDiscoverSaysWhereToPutAMissingKey(t *testing.T) {
	for kind, hint := range map[source.ErrorKind]bool{source.ErrMissingCredential: true, source.ErrUnauthorized: false} {
		src := &stub{home: func() (source.Home, error) {
			return source.Home{}, &source.Error{Kind: kind, Source: "fake", Op: "home", Detail: "refused"}
		}}
		tt := discover(newStand(t), src, nil, 1440, 900)
		if got := tt.HasText(english.AccessKeyNeeded()); got != hint {
			t.Fatalf("%v: the hint shows: %v, want %v in %v", kind, got, hint, tt.Texts())
		}
	}
}

func TestDiscoverContinuesWhatWasLeft(t *testing.T) {
	st := newStand(t, halfway(library.Progress{Media: fakeRef("andor"), Title: "Andor", Episode: source.Episode{Number: 3},
		Position: 12 * time.Minute, Duration: 48 * time.Minute, UpdatedAt: aSunday}))
	var played source.Ref
	tt := discover(st, &stub{home: homeOf(dune())}, func(d *home.Deps) { d.Play = func(c source.Card) { played = c.Ref } }, 1440, 900)
	want(t, tt, "Andor", "36")
	click(t, tt, english.PlayAction()+" Andor")
	if played != fakeRef("andor") {
		t.Fatalf("the still played %v", played)
	}
}

func TestDiscoverRemovesASingleContinueItem(t *testing.T) {
	st := newStand(t,
		halfway(library.Progress{Media: fakeRef("andor"), Title: "Andor", Episode: source.Episode{Number: 3},
			Position: 12 * time.Minute, Duration: 48 * time.Minute, UpdatedAt: aSunday}),
		halfway(library.Progress{Media: fakeRef("shogun"), Title: "Shogun", Episode: source.Episode{Number: 2},
			Position: 10 * time.Minute, Duration: 50 * time.Minute, UpdatedAt: aSunday.Add(-time.Hour)}),
	)
	tt := discover(st, &stub{home: homeOf(dune())}, nil, 1440, 900)
	want(t, tt, "Andor", "Shogun")

	r := find(t, tt, english.PlayAction()+" Andor")
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Advance(time.Second)
	click(t, tt, english.RemoveContinue()+" Andor")
	tt.Advance(time.Second)

	wantNot(t, tt, "Andor")
	want(t, tt, "Shogun")
	if left := st.shelf.Continues(); len(left) != 1 || left[0].Media != fakeRef("shogun") {
		t.Fatalf("unexpected continues after removing Andor: %+v", left)
	}
}

// week answers each weekday with as many titles as counts says.
func week(counts map[int]int) func(source.Day) ([]source.Update, error) {
	return func(d source.Day) ([]source.Update, error) {
		var out []source.Update
		for i := range counts[d.Weekday] {
			out = append(out, source.Update{Note: fmt.Sprintf("Status %d-%d", d.Weekday, i+1), Card: source.Card{
				Ref: fakeRef(fmt.Sprintf("d%d-%d", d.Weekday, i)), Title: fmt.Sprintf("Day %d Show %d", d.Weekday, i+1), Kind: source.Series}})
		}
		return out, nil
	}
}

// toWeek scrolls to the week, a window's height down the page.
func toWeek(tt *ui.Tester) {
	tt.Scroll(ui.Point{X: 700, Y: 300}, 0, 5000)
	tt.Advance(time.Second)
}

// day presses a date of the week, counted from Monday the 9th.
func day(t *testing.T, tt *ui.Tester, i int) {
	t.Helper()
	toWeek(tt)
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleTab && len(n.Name) > 0 && slices.Contains([]string{fmt.Sprint(9 + i)}, dateIn(n.Name)) {
			if err := tt.Click(n.Name); err != nil {
				t.Fatal(err)
			}
			tt.Advance(time.Second)
			return
		}
	}
	t.Fatalf("no date %d in %v", 9+i, tt.Texts())
}

// dateIn is the first number of a label such as "Monday, November 9 0 updates".
func dateIn(label string) string {
	out := ""
	for _, r := range label {
		if r >= '0' && r <= '9' {
			out += string(r)
		} else if out != "" {
			break
		}
	}
	return out
}

func TestWeekListsTheSourcesDays(t *testing.T) {
	st := newStand(t)
	src := &stub{home: homeOf(dune()), updates: week(map[int]int{5: 3, 7: 8})}
	var opened source.Ref
	tt := discover(st, src, func(d *home.Deps) {
		withUpdates(d)
		d.Detail = func(c source.Card) { opened = c.Ref }
	}, 1440, 2400)
	days := src.askedDays()
	slices.Sort(days)
	if !slices.Equal(days, []int{1, 2, 3, 4, 5, 6, 7}) {
		t.Fatalf("asked for weekdays %v, want each once", days)
	}
	// Today is Sunday. Every title of the day is there.
	toWeek(tt)
	want(t, tt, "Day 7 Show 1", "Day 7 Show 8", "Status 7-2", english.Updates(8), english.Today())
	wantNot(t, tt, "Day 5 Show 1")
	day(t, tt, 4)
	want(t, tt, "Day 5 Show 3", english.Updates(3))
	wantNot(t, tt, "Day 7 Show 1")
	click(t, tt, "Day 5 Show 2")
	if opened != fakeRef("d5-1") {
		t.Fatalf("the cover opened %v", opened)
	}
	day(t, tt, 0)
	want(t, tt, english.EmptyWeek())
	if n := len(src.askedDays()); n != 7 {
		t.Fatalf("choosing a day asked again: %d requests", n)
	}
}

func TestWeekFallsBackToTheFollows(t *testing.T) {
	kept := func() *stand {
		return newStand(t, followed("a", "Alpha", time.Date(2026, 11, 13, 9, 0, 0, 0, time.Local)),
			followed("b", "Beta", time.Date(2026, 11, 13, 21, 0, 0, 0, time.Local)),
			followed("c", "Gamma", time.Date(2026, 11, 9, 7, 0, 0, 0, time.Local)))
	}
	t.Run("a source without a schedule", func(t *testing.T) {
		src := &stub{home: homeOf(dune())}
		tt := discover(kept(), src, nil, 1440, 2000)
		day(t, tt, 4)
		want(t, tt, "Alpha", "Beta", english.Updates(2))
		wantNot(t, tt, "Gamma")
		if n := len(src.askedDays()); n != 0 {
			t.Fatalf("a source without a schedule was asked for %d days", n)
		}
	})
	t.Run("a day that failed", func(t *testing.T) {
		src := &stub{home: homeOf(dune()), updates: func(d source.Day) ([]source.Update, error) {
			if d.Weekday == 5 {
				return nil, errors.New("boom")
			}
			return week(map[int]int{3: 1})(d)
		}}
		tt := discover(kept(), src, withUpdates, 1440, 2000)
		day(t, tt, 4)
		want(t, tt, "Alpha", "Beta")
		day(t, tt, 2)
		want(t, tt, "Day 3 Show 1")
	})
}

func TestWeekWaitsForItsDay(t *testing.T) {
	st := newStand(t)
	held := make(chan struct{})
	src := &stub{home: homeOf(dune()), updates: func(d source.Day) ([]source.Update, error) {
		<-held
		return week(map[int]int{7: 1})(d)
	}}
	tt := discover(st, src, withUpdates, 1440, 2000)
	toWeek(tt)
	want(t, tt, english.LibraryLoading())
	wantNot(t, tt, english.EmptyWeek(), "Day 7 Show 1")
	close(held)
	st.settle()
	tt.Advance(time.Second)
	want(t, tt, "Day 7 Show 1")
	wantNot(t, tt, english.LibraryLoading())
}

func TestDiscoverShowsCachedBannerWhileLoading(t *testing.T) {
	st := newStand(t)
	release := make(chan struct{})
	var saved []source.Card
	fresh := severance()
	fresh.BackdropURL = "https://cdn.example/sev-wide.jpg"
	fresh.Overview = "A fresh featured show."
	src := &stub{home: func() (source.Home, error) {
		<-release
		return homeOf(fresh)()
	}}
	page := home.New(home.Deps{
		Source: src, Shelf: st.shelf, Images: st.images, Room: st.Room, Run: st.Run,
		Now:          func() time.Time { return aSunday },
		LoadFeatured: func() []source.Card { return []source.Card{dune()} },
		SaveFeatured: func(cards []source.Card) error {
			saved = append([]source.Card(nil), cards...)
			return nil
		},
		Play: func(source.Card) {}, Detail: func(source.Card) {}, All: func() {},
	})
	t.Cleanup(page.Close)
	tt := st.open(page.View, 1440, 900)
	// Cached hero renders immediately with no skeleton while upstream is still pending.
	want(t, tt, dune().Overview)
	wantNot(t, tt, english.HomeLoading())
	close(release)
	st.settle()
	tt.Advance(time.Second)
	want(t, tt, fresh.Overview)
	if len(saved) != 1 || saved[0].Ref != fresh.Ref {
		t.Fatalf("saved cache = %+v, want %v", saved, fresh.Ref)
	}
}

func TestDiscoverKeepsCachedBannerWhenRefreshFails(t *testing.T) {
	st := newStand(t)
	src := &stub{home: func() (source.Home, error) { return source.Home{}, errors.New("offline") }}
	tt := discover(st, src, func(d *home.Deps) {
		d.LoadFeatured = func() []source.Card { return []source.Card{dune()} }
	}, 1440, 900)
	want(t, tt, dune().Overview)
	wantNot(t, tt, english.HomeError(), "offline")
}

func TestAClosedDiscoverDropsItsAnswers(t *testing.T) {
	st := newStand(t)
	page := home.New(home.Deps{Source: &stub{home: homeOf(dune())}, Shelf: st.shelf, Images: st.images, Room: st.Room, Run: st.Run})
	tt := st.open(page.View, 1440, 900)
	page.Close()
	page.Close()
	st.settle()
	tt.Advance(time.Second)
	wantNot(t, tt, dune().Overview)
}
