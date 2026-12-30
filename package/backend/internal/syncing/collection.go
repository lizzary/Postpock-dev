package syncing

import (
	"context"
	"errors"

	"postpock/internal/library"
)

// Collection is the request's set of online services, primary first. A run
// keeps only its owning Service, including that library's platform account.
type Collection []*Service

func (c Collection) Scope(ctx context.Context) ([]Platform, error) {
	out := []Platform{}
	byPlatform := map[string]int{}
	for _, s := range c {
		platforms, err := s.Scope(ctx)
		if err != nil {
			return nil, err
		}
		// The scope only lists built-in connectors. Their stable IDs preserve
		// the primary's display settings even if an attachment renamed one.
		for _, p := range platforms {
			if i, exists := byPlatform[p.ID]; exists {
				out[i].Authors = append(out[i].Authors, p.Authors...)
			} else {
				byPlatform[p.ID] = len(out)
				out = append(out, p)
			}
		}
	}
	return out, nil
}

// Resolve a whole selection in one read per library. In particular, never
// route by handle, name or a remote post number shared by two accounts.
func (c Collection) owners(ctx context.Context, ids []string) (map[string]*Service, error) {
	result := make(map[string]*Service, len(ids))
	if len(c) == 1 {
		for _, id := range ids {
			result[id] = c[0]
		}
		return result, nil
	}
	libs := make(library.Collection, len(c))
	for i, s := range c {
		libs[i] = s.lib
	}
	indices, err := libs.Owners(ctx, "author", ids)
	if errors.Is(err, library.ErrNotFound) {
		return nil, library.InvalidField("authorIds")
	}
	if err != nil {
		return nil, err
	}
	for id, i := range indices {
		result[id] = c[i]
	}
	return result, nil
}

func (c Collection) Checklists(ctx context.Context, ids []string) ([]Checklist, error) {
	if len(ids) == 0 {
		return nil, library.InvalidField("authorIds")
	}
	owners, err := c.owners(ctx, ids)
	if err != nil {
		return nil, err
	}
	groups := make(map[*Service][]string)
	for _, id := range ids {
		s := owners[id]
		groups[s] = append(groups[s], id)
	}
	var out []Checklist
	for _, s := range c {
		if len(groups[s]) == 0 {
			continue
		}
		list, err := s.Checklists(ctx, groups[s])
		if err != nil {
			return nil, err
		}
		out = append(out, list...)
	}
	return out, nil
}
