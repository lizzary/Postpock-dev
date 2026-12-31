package mcpserver

import (
	"context"

	"postpock/internal/access"
	"postpock/internal/library"
	"postpock/internal/search"
)

type byID struct {
	ID string `json:"id"`
}

type createPlatform struct {
	DatabaseID string `json:"databaseId,omitempty"`
	library.PlatformInput
}

type createAuthor struct {
	DatabaseID string `json:"databaseId,omitempty"`
	library.AuthorInput
}

type editPlatform struct {
	ID string `json:"id"`
	library.PlatformInput
}

type editAuthor struct {
	ID string `json:"id"`
	library.AuthorInput
}

func (s *server) catalog() {
	add(s, "list_platforms", "List platforms.", access.PlatformRead, func(ctx context.Context, o Scope, _ struct{}) (any, error) {
		platforms, err := o.libraries().VisiblePlatforms(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]any{"platforms": platforms.Platforms, "total": len(platforms.Platforms)}, nil
	})
	add(s, "create_platform", "Create a custom platform with a name.", access.PlatformCreate, func(ctx context.Context, o Scope, in createPlatform) (any, error) {
		p, err := o.Library.CreatePlatform(ctx, in.PlatformInput)
		return byID{p.ID}, err
	})
	add(s, "update_platform", "Edit a platform.", access.PlatformEdit, func(ctx context.Context, o Scope, in editPlatform) (any, error) {
		p, err := o.Library.UpdatePlatform(ctx, in.ID, in.PlatformInput)
		return byID{p.ID}, err
	})
	add(s, "delete_platform", "Delete an empty custom platform.", access.PlatformDelete, func(ctx context.Context, o Scope, in byID) (any, error) {
		return in, o.Library.DeleteEmptyPlatform(ctx, in.ID)
	})
	add(s, "list_authors", "List accessible authors with post and file counts.", access.AuthorRead, func(ctx context.Context, o Scope, _ struct{}) (any, error) {
		list, err := o.authors(ctx)
		return map[string]any{"authors": list, "total": len(list)}, err
	})
	add(s, "get_author", "Read one accessible author.", access.AuthorRead, func(ctx context.Context, o Scope, in byID) (any, error) {
		a, err := o.Library.Author(ctx, in.ID)
		if err != nil || len(o.Members) == 1 {
			return a, err
		}
		platforms, err := o.libraries().VisiblePlatforms(ctx)
		if err != nil {
			return nil, err
		}
		platforms.Present(&a, o.Library.DatabaseID())
		return a, nil
	})
	add(s, "create_author", "Create an author using name and platformId. Grants access to the new author.", access.AuthorCreate, func(ctx context.Context, o Scope, in createAuthor) (any, error) {
		if err := o.localPlatform(ctx, in.PlatformID); err != nil {
			return nil, err
		}
		a, err := o.Library.CreateAuthorForKey(ctx, o.Key.ID, in.AuthorInput)
		return byID{a.ID}, err
	})
	add(s, "update_author", "Edit an accessible author.", access.AuthorEdit, func(ctx context.Context, o Scope, in editAuthor) (any, error) {
		if err := o.localPlatform(ctx, in.PlatformID); err != nil {
			return nil, err
		}
		a, err := o.Library.SaveAuthor(ctx, in.ID, false, in.AuthorInput, nil)
		return byID{a.ID}, err
	})
	add(s, "delete_author", "Permanently delete this author and all their posts and files.", access.AuthorDelete, func(ctx context.Context, o Scope, in byID) (any, error) {
		return in, o.Library.Delete(ctx, "author", in.ID)
	})
}

type keyword struct {
	Text        string   `json:"text"`
	Fields      []string `json:"fields,omitempty" jsonschema:"Post fields: title, body, notes, file, image. All of them by default."`
	PlatformIDs []string `json:"platformIds,omitempty" jsonschema:"Search only these platforms and the authors in authorIds."`
	AuthorIDs   []string `json:"authorIds,omitempty" jsonschema:"Search only these authors and the platforms in platformIds."`
}

func searchLibrary(ctx context.Context, o Scope, in keyword) (any, error) {
	query := search.WordQuery{Text: in.Text, Fields: in.Fields, PlatformIDs: in.PlatformIDs, AuthorIDs: in.AuthorIDs}
	words, err := query.Prepare()
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	platforms, err := o.libraries().VisiblePlatforms(ctx)
	if err != nil {
		return nil, err
	}
	if o.Key.Can(access.PlatformRead) {
		all := platforms.Platforms
		hits := []library.Platform{}
		for _, p := range all {
			if words.MatchesPlatform(p) {
				hits = append(hits, p)
			}
		}
		out["platforms"] = hits
	}
	authors, posts := o.Key.Can(access.AuthorRead), o.Key.Can(access.PostRead)
	if authors || posts {
		parts := make([]search.WordResult, 0, len(o.Members))
		for _, m := range o.Members {
			db := m.Library.DatabaseID()
			q := words
			if len(o.Members) > 1 {
				q = q.ForDatabase(db, platforms)
			}
			part, err := q.RunForKey(ctx, m.Library, o.Key.Filter(db), authors, posts)
			if err != nil {
				return nil, err
			}
			parts = append(parts, part)
		}
		hits := search.MergeWords(parts)
		if authors {
			out["authors"] = hits.Authors
		}
		if posts {
			out["posts"], out["total"] = hits.Posts, hits.Total
		}
	}
	return out, nil
}
