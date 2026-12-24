package tests

import (
	"context"
	"testing"
	"time"

	"luvia/apps/desktop/internal/detail"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/watchlog"
)

// heldTitle answers once it is let go.
type heldTitle struct {
	*titleStub
	held chan struct{}
}

func (h heldTitle) Detail(ctx context.Context, ref source.Ref) (source.Detail, error) {
	<-h.held
	return h.titleStub.Detail(ctx, ref)
}

// TestTitleShowsWhatTheListKnew covers the way in: the card's words stand at
// once and stay where they are as the rest arrives.
func TestTitleShowsWhatTheListKnew(t *testing.T) {
	src, ref := sampleTitle()
	st, held := newStand(t), make(chan struct{})
	plays := 0
	page := detail.New(detail.Deps{Source: heldTitle{src, held}, Shelf: st.shelf, Watch: watchlog.Open(""), Images: st.images, Room: st.Room, Run: st.Run,
		Play: func(source.Source, source.Detail, []source.Episode, int, string) { plays++ }, Back: func() {}})
	t.Cleanup(page.Close)
	page.Open(source.Card{Ref: ref, Title: src.detail.Title, Kind: source.Anime, Year: 2026, Overview: src.detail.Overview})
	tt := st.open(page.View, 1280, 1400)
	tt.Advance(time.Second)
	want(t, tt, src.detail.Title, src.detail.Overview, english.DetailLoading(), english.EpisodesTitle())
	wantNot(t, tt, english.EpisodeNumber("1"), english.EmptyTab())
	click(t, tt, english.PlayNow())
	if plays != 0 {
		t.Fatal("something played before there was an episode")
	}
	before := find(t, tt, src.detail.Title)
	close(held)
	st.settle()
	tt.Advance(time.Second)
	want(t, tt, english.EpisodeNumber("1"), src.detail.Title)
	wantNot(t, tt, english.DetailLoading())
	if after := find(t, tt, src.detail.Title); after != before {
		t.Fatalf("the title moved from %v to %v", before, after)
	}
}

// TestTitleKeepsWhatItKnewOnAFailure covers a source that gives up.
func TestTitleKeepsWhatItKnewOnAFailure(t *testing.T) {
	src, ref := sampleTitle()
	src.err = context.DeadlineExceeded
	st := newStand(t)
	page := detail.New(detail.Deps{Source: src, Shelf: st.shelf, Watch: watchlog.Open(""), Images: st.images, Room: st.Room, Run: st.Run, Back: func() {}})
	t.Cleanup(page.Close)
	page.Open(source.Card{Ref: ref, Title: "A Known Title"})
	tt := st.open(page.View, 1280, 1400)
	st.settle()
	tt.Advance(time.Second)
	want(t, tt, "A Known Title", english.DetailError(), english.Retry())
	wantNot(t, tt, english.DetailLoading())
}
