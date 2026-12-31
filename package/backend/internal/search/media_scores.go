package search

import (
	"context"
	"database/sql"
	"slices"

	"postpock/internal/store"
)

type mediaScores struct {
	posts, names    map[int64]float32
	notes, pictures map[int64]momentScore
}

// The time is that of the note or frame which scored best. It is nil for
// notes on a picture, and for the picture or video cover itself.
type momentScore struct {
	score float32
	atMS  *int64
}

// All filters, including post and note restrictions, must run before the
// 240-image cap. Look up by the same integer keys as the media rows below.
func (q MediaQuery) mediaScores(ctx context.Context, tx *sql.Tx, owners map[int64]*mediaOrder) (*mediaScores, error) {
	if q.Meaning.Model == "" && q.Picture.Model == "" {
		return nil, nil
	}
	s := &mediaScores{}
	var author int64
	if len(q.AuthorIDs) == 1 && len(q.PlatformIDs) == 0 {
		for pk, owner := range owners {
			if owner.author.ID == q.AuthorIDs[0] {
				author = pk
				break
			}
		}
		if author == 0 {
			return s, nil
		}
	}
	if q.Meaning.Model != "" {
		s.posts = make(map[int64]float32)
		s.names = make(map[int64]float32)
		s.notes = make(map[int64]momentScore)
		has := func(field string) bool { return len(q.Fields) == 0 || slices.Contains(q.Fields, field) }
		title, notes, names := has("title") || has("author"), has("notes"), has("name")
		first, last := store.FieldFilename, store.FieldTitle
		for field, enabled := range [...]bool{store.FieldTitle: title, store.FieldNote: notes, store.FieldFilename: names} {
			if enabled {
				first, last = min(first, field), max(last, field)
			}
		}
		err := q.Meaning.Nearest(ctx, tx, author, first, last, func(n store.Neighbor) bool {
			switch {
			case n.Field == store.FieldTitle && title:
				s.posts[n.Post] = max(s.posts[n.Post], n.Score)
			case n.Field == store.FieldNote && notes:
				if _, found := s.notes[n.File]; !found {
					s.notes[n.File] = momentScore{n.Score, n.AtMS}
				}
			case n.Field == store.FieldFilename && names:
				s.names[n.File] = max(s.names[n.File], n.Score)
			}
			return true
		})
		if err != nil {
			return nil, err
		}
	}
	if q.Picture.Model != "" {
		s.pictures = make(map[int64]momentScore)
		err := q.Picture.Nearest(ctx, tx, author, 0, 0, func(n store.Neighbor) bool {
			if _, found := s.pictures[n.File]; !found {
				s.pictures[n.File] = momentScore{n.Score, n.AtMS}
			}
			return true
		})
		if err != nil {
			return nil, err
		}
	}
	return s, nil
}
