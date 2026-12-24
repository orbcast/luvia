package player

import (
	"context"
	"errors"

	"luvia/apps/desktop/internal/danmaku"
	"luvia/apps/desktop/internal/source"
)

// commentWhy says why the layer over the picture carries what it does.
type commentWhy int

const (
	commentLoading commentWhy = iota
	commentReady
	// commentNoMatch is a title nobody outside knows, commentNoEpisode one
	// known without this episode.
	commentNoMatch
	commentNoEpisode
	commentEmpty
	commentFailed
	commentUnsupported
)

// comments are an episode's comments, or why there are none.
type comments struct {
	items []source.Danmaku
	why   commentWhy
}

// loadComments fills the layer over the picture. Three things can feed it: the
// comments the source itself publishes on a timeline, its review list, and a
// lookup on a site that pins comments to a moment.
//
// The order is deliberate. A source that publishes its own dated comments is
// describing this very copy of the title, so it wins outright. A lookup from
// outside comes next, because a comment with a moment is something the stage
// can lay over the picture, where a rule's review list usually has no moment
// at all and can only be spread across the episode. The rule's own list is the
// last resort. Either way the panel is told why the layer is what it is, so an
// empty layer never looks like a broken one.
//
// It runs on its own context: the caller resolves the playback and drops its
// deadline as soon as it has an address, which would cancel a request that has
// not been sent yet.
func (p *Page) loadComments(episode source.Episode, gen uint64) {
	p.commentGen++
	asked := p.commentGen
	p.comments.Set(comments{})
	src, lookup, title := p.deps.Source, p.deps.Danmaku, p.title.Peek().Title
	commenter, _ := src.(source.Commenter)
	publisher, _ := src.(source.Manifest)
	if lookup == nil && commenter == nil && publisher == nil {
		p.comments.Set(comments{why: commentUnsupported})
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		items, why := commentsFor(ctx, lookup, commenter, publisher, title, episode)
		p.deps.Run(func() {
			if asked == p.commentGen && gen == p.gen {
				p.comments.Set(comments{items, why})
			}
		})
	}()
}

// commentsFor asks the source's own timeline first, the lookup second and the
// rule's review list last, and reports what came back. A lookup that matched
// the title but carries nothing for this episode is a different answer from one
// that matched nothing at all, and the panel says which. Neither the lookup nor
// the review list is the source of truth: the source's own timeline is.
func commentsFor(ctx context.Context, lookup danmaku.Source, commenter source.Commenter, publisher source.Manifest, title string, episode source.Episode) ([]source.Danmaku, commentWhy) {
	if items, ok := publishedComments(ctx, publisher, episode); ok {
		return items, commentReady
	}
	if lookup == nil {
		return ruleComments(ctx, commenter, episode)
	}
	// The lookup's own finding is what the panel reports when the rule has
	// nothing either: it is the layer's intended source, so its answer is the
	// one that explains the empty list.
	why := commentNoMatch
	got, err := lookup.Lookup(ctx, title, episode.Number)
	switch {
	case err != nil:
		why = commentFailed
	case got.Reason == danmaku.ReasonReady && len(got.Items) > 0:
		return got.Items, commentReady
	case got.Reason == danmaku.ReasonNoEpisode:
		why = commentNoEpisode
	case got.Reason == danmaku.ReasonEmpty:
		why = commentEmpty
	}
	if items, ruled := ruleComments(ctx, commenter, episode); ruled == commentReady {
		return items, commentReady
	}
	return nil, why
}

// publishedComments asks the source for the comments it publishes on its own
// timeline. The bool is false when it has nothing to say, so the caller falls
// through to the outside lookup rather than settling for an empty layer.
func publishedComments(ctx context.Context, publisher source.Manifest, episode source.Episode) ([]source.Danmaku, bool) {
	if publisher == nil {
		return nil, false
	}
	items, err := publisher.Manifest(ctx, episode, 0)
	if err != nil || len(items) == 0 {
		return nil, false
	}
	return items, true
}

// ruleComments asks the source rule for the comments it carries. A rule
// without a comments block answers with an unsupported error, which is a
// different finding from an episode that simply has none.
func ruleComments(ctx context.Context, commenter source.Commenter, episode source.Episode) ([]source.Danmaku, commentWhy) {
	if commenter == nil {
		return nil, commentUnsupported
	}
	items, err := commenter.Comments(ctx, episode, 0)
	if err != nil {
		var problem *source.Error
		if errors.As(err, &problem) && problem.Kind == source.ErrUnsupported {
			return nil, commentUnsupported
		}
		return nil, commentEmpty
	}
	if len(items) == 0 {
		return nil, commentEmpty
	}
	return items, commentReady
}
