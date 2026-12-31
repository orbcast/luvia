package main

import (
	"context"
	"image"
	"path/filepath"
	"time"

	"luvia/apps/desktop/internal/appshell"
	"luvia/apps/desktop/internal/catalog"
	"luvia/apps/desktop/internal/danmaku"
	"luvia/apps/desktop/internal/detail"
	"luvia/apps/desktop/internal/following"
	"luvia/apps/desktop/internal/home"
	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/player"
	"luvia/apps/desktop/internal/search"
	"luvia/apps/desktop/internal/settings"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/titlebar"
)

// slideTime is how long the Discover page stays on a title.
const (
	slideTime        = 6 * time.Second
	exitFrameMaxSide = 640
)

// pageSet is every screen that reads the chosen source. A switch builds a new
// set instead of handing the old pages a new source: what a page shows came from
// the source that answered it, and an answer still in flight lands in the set
// that no longer shows.
type pageSet struct {
	app       *application
	discover  *home.Page
	following *following.Page
	catalog   *catalog.Page
	search    *search.Page
	settings  *settings.Page
	detail    *detail.Page
	player    *player.Page
}

// newPageSet wires the screens over the source in force.
func newPageSet(a *application) *pageSet {
	p, room := a.profile, a.shell.Room
	set := &pageSet{app: a, settings: a.settings}
	all := func() { a.shell.Navigate(appshell.Library) }
	bannerPath := home.BannerCachePath(filepath.Join(p.cacheDir, "home"), sourceID(p.source))
	set.discover = home.New(home.Deps{
		Source: p.source, Shelf: p.shelf, Images: p.images, Room: room,
		Updates: p.updates, Interval: slideTime,
		LoadFeatured: func() []source.Card { return home.LoadBannerCache(bannerPath) },
		SaveFeatured: func(cards []source.Card) error { return home.SaveBannerCache(bannerPath, cards) },
		Play:         set.openTitle, Detail: set.openTitle, All: all,
	})
	set.following = following.New(following.Deps{
		Shelf: p.shelf, Images: p.images, Room: room, Play: set.openTitle, Detail: set.openTitle,
	})
	set.catalog = catalog.New(catalog.Deps{
		Source: p.source, Shelf: p.shelf, Images: p.images, Room: room, Detail: set.openTitle,
	})
	set.search = search.New(search.Deps{
		Source: p.source, Shelf: p.shelf, Images: p.images, Room: room, Detail: set.openTitle, Library: all,
	})
	var sources []source.Source
	if p.rules != nil {
		sources = p.rules.Sources()
	}
	set.detail = detail.New(detail.Deps{
		Source: p.source, Sources: sources, Shelf: p.shelf, Watch: p.watch, Images: p.images, Room: room,
		Play: set.play, Back: func() { a.shell.Show(appshell.ScreenPages) },
		Resolve: func(ctx context.Context, src source.Source, e source.Episode, line string) (source.Playback, error) {
			return set.player.Ahead(ctx, src, e, line)
		},
	})
	set.player = player.New(player.Deps{
		Source: p.source, Shelf: p.shelf, Watch: p.watch, Prefs: p.prefs, Cache: p.video,
		// The comments a rule carries are usually reviews, which have no
		// moment to be laid over the picture at. The lookup is what gives the
		// layer something to draw.
		Danmaku: danmaku.NewBilibili(nil),
		Back:    a.player.close,
		Buttons: a.buttons,
		Window:  func() titlebar.Window { return a.player.native },
		Shape:   a.player.follow,
		SaveFrame: func(ref source.Ref, img image.Image) {
			thumb := media.ShrinkImage(img, exitFrameMaxSide)
			if path := p.shelf.SaveFrame(ref, thumb); path != "" {
				p.images.PutLocal(path, thumb)
			}
		},
		SetFullScreen: a.player.setFullScreen,
		SetMini:       a.player.setMini,
		SetPinned:     a.player.setPinned,
	})
	return set
}

func (s *pageSet) openTitle(card source.Card) {
	s.detail.Open(card)
	s.app.shell.Show(appshell.ScreenTitle)
}

func (s *pageSet) play(src source.Source, d source.Detail, list []source.Episode, index int, line string) {
	s.player.Close() // writes down where another title was left
	s.player.SetSource(src)
	s.player.Open(d, list, index, line)
	s.app.intro.Start()
	s.app.player.show(d.Title)
}

// content is what the window shows of the set.
func (s *pageSet) content() *appshell.Content {
	return &appshell.Content{
		Title: s.detail.View,
		Pages: func(page appshell.Page) {
			switch page {
			case appshell.Discover:
				s.discover.View()
			case appshell.Library:
				s.catalog.View()
			case appshell.Following:
				s.following.View()
			case appshell.Search:
				s.search.View()
			case appshell.Settings:
				s.settings.View()
			}
		},
	}
}

// close gives up the requests and the media of a set no longer shown.
func (s *pageSet) close() {
	if s == nil {
		return
	}
	s.app.player.close()
	s.app.intro.Stop()
	s.player.Close()
	s.discover.Close()
	s.catalog.Close()
	s.search.Close()
	s.detail.Close()
}
