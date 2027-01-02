package mcpserver

import (
	"context"
	"errors"
	"strings"

	"postpock/internal/ingest"
	"postpock/internal/library"
)

func (o Scope) libraries() library.Collection {
	members := make(library.Collection, len(o.Members))
	for i, m := range o.Members {
		members[i] = m.Library
	}
	return members
}

func (o Scope) filter() string { return o.Key.Filter(o.Library.DatabaseID()) }

// Select the owning service once, before a tool touches any content. Never
// reveal whether an inaccessible ID is missing, ambiguous or in another DB.
func (o *Scope) route(ctx context.Context, permission string, in any) error {
	var kind, id, target string
	switch value := in.(type) {
	case byID:
		kind, _, _ = strings.Cut(permission, ".")
		id = value.ID
	case editPlatform:
		kind, id = "platform", value.ID
	case editAuthor:
		kind, id = "author", value.ID
	case postInfo:
		kind, id = "post", value.ID
	case postContent:
		kind, id = "post", value.ID
	case newPost:
		kind, id = "author", value.AuthorID
	case postList:
		if value.AuthorID == "" {
			return nil
		}
		kind, id = "author", value.AuthorID
	case ingest.ImportRequest:
		kind, id = "author", value.AuthorID
	case createAuthor:
		target = value.DatabaseID
	case createPlatform:
		target = value.DatabaseID
	default:
		return nil
	}
	if kind != "" {
		var err error
		target, err = o.Owner(ctx, kind, id)
		if errors.Is(err, library.ErrConflict) {
			return library.ErrNotFound
		}
		if err != nil {
			return err
		}
		if kind == "platform" && !o.Key.AllowsPlatform(target, id) ||
			kind == "author" && !o.Key.AllowsAuthor(target, id) {
			return library.ErrNotFound
		}
	}
	if target == "" {
		return nil
	}
	for _, m := range o.Members {
		if m.Library.DatabaseID() == target {
			o.Member = m
			return nil
		}
	}
	return library.ErrNotFound
}

func (o Scope) platforms(ctx context.Context) (*library.PlatformMap, error) {
	return o.libraries().PlatformsInScope(ctx, o.Key.AllowsPlatform)
}

func (o Scope) localPlatform(ctx context.Context, id *string) error {
	if id == nil || o.Key.AllowsPlatform(o.Library.DatabaseID(), *id) {
		return nil
	}
	if len(o.Members) == 1 {
		return library.ErrNotFound
	}
	platforms, err := o.platforms(ctx)
	if err != nil {
		return err
	}
	*id, err = platforms.LocalPlatform(o.Library.DatabaseID(), *id)
	if err != nil {
		return library.ErrNotFound
	}
	return nil
}

func (o Scope) authors(ctx context.Context) ([]library.Author, error) {
	platforms, err := o.platforms(ctx)
	if err != nil {
		return nil, err
	}
	all := []library.Author{}
	for _, m := range o.Members {
		db := m.Library.DatabaseID()
		list, err := m.Library.AuthorsForKey(ctx, o.Key.Filter(db))
		if err != nil {
			return nil, err
		}
		if len(o.Members) > 1 {
			for i := range list {
				platforms.Present(&list[i], db)
			}
		}
		all = append(all, list...)
	}
	return all, nil
}
