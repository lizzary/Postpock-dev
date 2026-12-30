package exporting

import (
	"context"
	"database/sql"
	"errors"

	"postpock/internal/library"
	"postpock/internal/tasks"
	"postpock/internal/workspace"
	"postpock/internal/zipstream"
)

// Collection is ordered primary first. A submitted job retains only its
// participating services so detaching unrelated storage cannot cancel it.
type Collection []*Service

func single(lib *library.Service) Collection { return Collection{{lib: lib}} }

// Partition by public ID in one query per library. Never use a row number
// from one library to look up an object in another.
func (c Collection) partition(ctx context.Context, ids []string, kind, field string) ([][]string, error) {
	libs := make(library.Collection, len(c))
	for i, s := range c {
		libs[i] = s.lib
	}
	groups, err := libs.Partition(ctx, kind, field, ids)
	if errors.Is(err, library.ErrNotFound) && kind != "file" {
		err = library.InvalidField(field)
	}
	return groups, err
}

type part struct {
	service *Service
	req     Request
	tx      *sql.Tx
	keys    catalog
}

type selection []part

func (c Collection) selectAuthors(ctx context.Context, r Request) (selection, error) {
	r.Mode = ResolveMode(r.Mode)
	if !validMode(r.Mode) {
		return nil, library.InvalidField("mode")
	}
	if len(r.AuthorIDs) == 0 {
		return nil, library.InvalidField("authorIds")
	}
	authors, err := c.partition(ctx, r.AuthorIDs, "author", "authorIds")
	if err != nil {
		return nil, err
	}
	posts, err := c.partition(ctx, r.PostIDs, "post", "postIds")
	if err != nil {
		return nil, err
	}
	var sel selection
	for i, s := range c {
		if len(authors[i]) == 0 {
			if len(posts[i]) != 0 {
				return nil, library.InvalidField("postIds")
			}
			continue
		}
		local := r
		local.AuthorIDs = authors[i]
		if r.PostIDs != nil {
			// An empty selection excludes this library's posts, nil would select all.
			local.PostIDs = append([]string{}, posts[i]...)
		}
		sel = append(sel, part{service: s, req: local})
	}
	return sel, nil
}

// Keep one read snapshot per selected library until all Markdown has
// been rendered. Enter the primary last: checking an attached author's
// grants may need a separate primary reader. No cross-library writes.
func (sel selection) read(ctx context.Context, lang string, values bool, run func(template) error) error {
	var read func(int) error
	read = func(i int) error {
		if i < 0 {
			keys := sel[0].keys
			for _, p := range sel[1:] {
				keys.merge(p.keys)
			}
			t, err := compile(sel[0].req.Template, keys.keys, keys.reason)
			if err != nil {
				return err
			}
			if values && len(keys.keys) > len(builtins) {
				if err := sel.translate(ctx, keys.keys); err != nil {
					return err
				}
			}
			return run(t)
		}
		p := &sel[i]
		lib := p.service.lib
		return lib.Read(ctx, func(tx *sql.Tx) error {
			keys, err := p.req.prepare(ctx, lib, tx, lang, values)
			if err != nil {
				return err
			}
			p.tx, p.keys = tx, keys
			defer func() { p.tx, p.keys = nil, catalog{} }()
			return read(i - 1)
		})
	}
	return read(len(sel) - 1)
}

func (sel selection) check(ctx context.Context, ids []string) ([]tasks.Author, error) {
	byID := make(map[string]tasks.Author, len(ids))
	err := sel.read(ctx, "", false, func(template) error {
		for _, p := range sel {
			rows, err := p.tx.QueryContext(ctx, "SELECT a.id,a.name FROM authors a WHERE "+selectedAuthors, jsonList(p.req.AuthorIDs))
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var a tasks.Author
				if err := rows.Scan(&a.ID, &a.Name); err != nil {
					return err
				}
				byID[a.ID] = a
			}
			if err := rows.Err(); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	authors := make([]tasks.Author, len(ids))
	for i, id := range ids {
		authors[i] = byID[id]
	}
	return authors, nil
}

// Keep only the source and its generation. Holding Service here would also
// retain its download cache, including references to earlier attachments.
type owner struct {
	lib        *library.Service
	gate       *workspace.Gate
	generation uint64
}

type owners map[string]owner

func (files owners) record(s *Service, entries []zipstream.Entry) error {
	source := owner{lib: s.lib, gate: s.gate}
	if s.gate != nil {
		source.generation = s.gate.Generation()
	}
	for _, entry := range entries {
		if _, ok := files[entry.FileID]; ok {
			return library.ErrConflict
		}
		files[entry.FileID] = source
	}
	return nil
}
