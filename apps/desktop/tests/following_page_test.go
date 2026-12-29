package tests

import (
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/following"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/source"
)

var aThursday = time.Date(2026, 11, 12, 9, 0, 0, 0, time.Local)

func followingPage(st *stand, open, play func(source.Card), width, height int) *ui.Tester {
	st.t.Helper()
	nothing := func(source.Card) {}
	if open == nil {
		open = nothing
	}
	if play == nil {
		play = nothing
	}
	return st.open(following.New(following.Deps{Shelf: st.shelf, Images: st.images, Room: st.Room, Play: play, Detail: open}).View, width, height)
}

func TestFollowingDrawsTheLibrary(t *testing.T) {
	st := newStand(t, followed("severance", "Severance", aThursday), followed("prophecy", "Dune Prophecy", aThursday.Add(-48*time.Hour)),
		halfway(library.Progress{Media: fakeRef("andor"), Title: "Andor", Episode: source.Episode{Number: 3, Title: "Reckoning"},
			Position: 12 * time.Minute, Duration: 48 * time.Minute, UpdatedAt: aThursday}))
	var opened, played source.Ref
	tt := followingPage(st, func(c source.Card) { opened = c.Ref }, func(c source.Card) { played = c.Ref }, 1440, 1600)
	want(t, tt, english.Following(), english.FollowingShows(), "Severance", "Dune Prophecy", "Andor", "Episode 3", "36",
		english.LibraryCount(2), "Nov 12")

	// The day is written in the viewer's language.
	tt.SetLocale("zh-Hans")
	tt.Frame()
	want(t, tt, i18n.FormatDate("zh-Hans", aThursday, i18n.DateOptions{Skeleton: "MMMd"}))
	wantNot(t, tt, "Nov 12")
	tt.SetLocale("en")
	tt.Frame()

	click(t, tt, "Severance")
	click(t, tt, english.PlayAction()+" Andor")
	if opened != fakeRef("severance") || played != fakeRef("andor") {
		t.Fatalf("opened %v and played %v", opened, played)
	}
}

func TestFollowingEmptyExplainsHowToFollow(t *testing.T) {
	tt := followingPage(newStand(t), nil, nil, 1100, 720)
	want(t, tt, english.FollowingEmpty(), english.FollowingEmptyHint())
	wantNot(t, tt, english.ContinueWatching())
}

func TestFollowingLetsAShowGo(t *testing.T) {
	st := newStand(t, followed("severance", "Severance", aThursday))
	tt := followingPage(st, nil, nil, 1100, 900)
	r := find(t, tt, "Severance")
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Advance(time.Second)
	click(t, tt, english.Unfollow())
	tt.Advance(time.Second)
	if st.follows("severance") {
		t.Fatal("the show is still followed")
	}
	want(t, tt, english.FollowingEmpty())
}

func TestFollowingRemovesAContinueItem(t *testing.T) {
	st := newStand(t,
		halfway(library.Progress{Media: fakeRef("andor"), Title: "Andor", Episode: source.Episode{Number: 3},
			Position: 12 * time.Minute, Duration: 48 * time.Minute, UpdatedAt: aThursday}),
		halfway(library.Progress{Media: fakeRef("shogun"), Title: "Shogun", Episode: source.Episode{Number: 2},
			Position: 10 * time.Minute, Duration: 50 * time.Minute, UpdatedAt: aThursday.Add(-time.Hour)}),
	)
	tt := followingPage(st, nil, nil, 1440, 1200)
	want(t, tt, english.ContinueWatching(), "Andor", "Shogun")

	r := find(t, tt, english.PlayAction()+" Andor")
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Advance(time.Second)
	click(t, tt, english.RemoveContinue()+" Andor")
	tt.Advance(time.Second)

	wantNot(t, tt, "Andor")
	want(t, tt, "Shogun")
	r = find(t, tt, english.PlayAction()+" Shogun")
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Advance(time.Second)
	click(t, tt, english.RemoveContinue()+" Shogun")
	tt.Advance(time.Second)
	wantNot(t, tt, english.ContinueWatching())
}

func TestFollowingFitsANarrowWindow(t *testing.T) {
	tt := followingPage(newStand(t, followed("severance", "Severance", aThursday)), nil, nil, 430, 820)
	gutter := design.PageGutter(430)
	if r := find(t, tt, "Severance"); r.X < gutter-0.5 || r.X+r.W > 430-gutter+0.5 {
		t.Fatalf("the cover leaves the page: %v", r)
	}
}
