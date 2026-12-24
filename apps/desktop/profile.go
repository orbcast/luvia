package main

import (
	"context"
	"log"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"

	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/player"
	"luvia/apps/desktop/internal/preferences"
	"luvia/apps/desktop/internal/shelf"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/source/engine"
	"luvia/apps/desktop/internal/source/loader"
	"luvia/apps/desktop/internal/videocache"
	"luvia/apps/desktop/internal/watchlog"
)

// sourceTimeout bounds asking a source whether it has a schedule.
const sourceTimeout = 10 * time.Second

// videoOptions are the video cache's. Test builds change them.
var videoOptions videocache.Options

// profile is the local state the window needs before any source answers.
type profile struct {
	source source.Source
	shelf  *shelf.Shelf
	watch  *watchlog.Log
	prefs  *player.Prefs
	images *media.Loader
	video  *videocache.Cache
	// rules is the loaded rule set, kept so a switch can reach the source that
	// was not chosen this time without reading the directory again.
	rules *loader.Set
	// updates reports whether the chosen source carries an updates block, so
	// the Discover page knows whether the week strip can ask it for a day.
	updates bool
	// secretNames lists the variables the loaded rules ask for by name, in
	// the order they appear, so the settings page can offer a field for each.
	secretNames []string
}

// openProfile opens the configured rule directory, the local library and the
// artwork cache. A missing source is not fatal: the Discover page explains it.
func openProfile(ctx context.Context, userData, cache, wanted string) profile {
	libraryPath := filepath.Join(userData, "library.json")
	store, err := library.Open(libraryPath)
	if err != nil {
		log.Printf("library %s: %v", libraryPath, err)
	}
	images := media.New(filepath.Join(cache, "artwork"), media.Options{})
	video, err := videocache.New(filepath.Join(cache, "video"), videoOptions)
	if err != nil {
		log.Printf("video cache %s: %v", filepath.Join(cache, "video"), err)
	}

	opened := profile{
		shelf: shelf.New(store), images: images, video: video,
		watch: watchlog.Open(filepath.Join(userData, "watch.json")),
		prefs: player.OpenPrefs(filepath.Join(userData, "player.json")),
	}
	rules := loader.DefaultDir(filepath.Join(userData, "rules"), filepath.Join(resourceDir(), "luvia-rules"))
	set, err := loader.Load(rules, engine.Options{
		// Nil lets the engine construct its default client with bounded
		// transport timeouts and redirect safeguards.
		// A claimed upstream session lives beside the library and the
		// reader's secrets: it is this installation's identity, not the
		// cached response of this run.
		SessionsDir: userData,
	})
	if err != nil {
		log.Printf("rules %s: %v", rules, err)
		return opened
	}
	for _, diagnostic := range set.Diagnostics() {
		log.Printf("rule skipped: %v", diagnostic)
	}
	opened.rules, opened.secretNames = set, set.SecretNames()
	preferences.ApplyAllowedAccessKeys(userData, resourceDir(), opened.secretNames)
	opened.source = preferredSource(set, wanted)
	opened.updates = hasUpdates(ctx, opened.source)
	return opened
}

// preferredSource is the stored choice when it still loads, otherwise the
// rule marked as default, otherwise whichever rule came first. A stored id
// names a rule directory that may have been removed since.
func preferredSource(set *loader.Set, wanted string) source.Source {
	if wanted != "" {
		if found, ok := set.Get(wanted); ok {
			return found
		}
	}
	if found, ok := set.Default(); ok {
		return found
	}
	if sources := set.Sources(); len(sources) > 0 {
		return sources[0]
	}
	return nil
}

// hasUpdates reports whether src answers Updates, which the engine decides by
// whether its rule declares an updates block. Probing the first weekday costs
// one request and tells a source without a schedule apart from one whose
// schedule failed.
func hasUpdates(ctx context.Context, src source.Source) bool {
	if src == nil {
		return false
	}
	_, err := src.Updates(ctx, source.Day{Weekday: 1})
	if err == nil {
		return true
	}
	kind, ok := source.KindOf(err)
	return ok && kind != source.ErrUnsupported
}

func resourceDir() string {
	dir, err := mygo.App.Path(mygo.PathResources)
	if err != nil {
		return ""
	}
	return dir
}

// sourceID is the id of the source in force, or "" when none loaded.
func sourceID(src source.Source) string {
	if src == nil {
		return ""
	}
	return src.ID()
}

// sourceIDs lists the sources a viewer may switch between, in the order the
// rules loaded.
func sourceIDs(set *loader.Set) []string {
	if set == nil {
		return nil
	}
	sources := set.Sources()
	ids := make([]string, len(sources))
	for i, src := range sources {
		ids[i] = src.ID()
	}
	return ids
}

// chooseSource re-points the profile at the wanted source and asks whether it
// carries a schedule, which the Discover page needs to know before it draws.
// The source already in force is returned untouched, so the first build costs
// no second request.
func chooseSource(p profile, wanted string) profile {
	if p.rules == nil || (p.source != nil && p.source.ID() == wanted) {
		return p
	}
	chosen := preferredSource(p.rules, wanted)
	ctx, cancel := context.WithTimeout(context.Background(), sourceTimeout)
	defer cancel()
	p.source, p.updates = chosen, hasUpdates(ctx, chosen)
	return p
}
