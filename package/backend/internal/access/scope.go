package access

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"

	"postpock/internal/events"
	"postpock/internal/library"
	"postpock/internal/store"
)

// Keep concrete IDs per library. A new mount, a rename or a copied ID
// must never extend the selection made in the management API.
type queryScope struct {
	Platforms []string `json:"platformIds"`
	Authors   []string `json:"authorIds"`
}

func (s Keys) WithAttachments(attached []*store.DB) *Keys {
	s.attached = attached
	return &s
}

func (k Key) AllowsPlatform(db, id string) bool {
	scope := k.scopes[db]
	return slices.Contains(scope.Platforms, id)
}

func (k Key) AllowsAuthor(db, id string) bool {
	scope := k.scopes[db]
	return slices.Contains(scope.Authors, id)
}

// Filter is always a bound JSON value. An absent database matches nothing.
func (k Key) Filter(db string) string {
	data, _ := json.Marshal(k.scopes[db])
	return string(data)
}

// Only explicit platform IDs count. Same-name platforms may be merged
// for display, but selecting one never selects another by name.
func (scope queryScope) current(ctx context.Context, tx *sql.Tx) (queryScope, error) {
	data, err := json.Marshal(scope)
	if err != nil {
		return queryScope{}, err
	}
	var platforms, authors []byte
	err = tx.QueryRowContext(ctx, `SELECT
		(SELECT json_group_array(id) FROM platforms WHERE id IN (SELECT value FROM json_each(?, '$.platformIds'))),
		(SELECT json_group_array(id) FROM authors WHERE pk IN (`+library.ScopeAuthorsSQL+`))`,
		string(data), string(data)).Scan(&platforms, &authors)
	if err != nil {
		return queryScope{}, err
	}
	var current queryScope
	if err := json.Unmarshal(platforms, &current.Platforms); err != nil {
		return queryScope{}, err
	}
	err = json.Unmarshal(authors, &current.Authors)
	return current, err
}

// Re-evaluate both levels against current ownership. A platform-only PATCH
// keeps the intersection with the old authors, never all authors of a platform.
// Release each reader before acquiring another library's reader. Export jobs
// need the same pools in the opposite order.
func (s *Keys) resolve(ctx context.Context, k *Key, in KeyInput) error {
	members := append([]*store.DB{s.db}, s.attached...)
	saved := k.scopes
	k.scopes = absent(saved, members, in)
	k.PlatformIDs, k.AuthorIDs, k.Sources = []string{}, []string{}, nil
	for _, db := range members {
		scope := saved[db.ID]
		if in.PlatformIDs != nil {
			scope.Platforms = *in.PlatformIDs
		}
		if in.AuthorIDs != nil {
			scope.Authors = *in.AuthorIDs
		}
		if len(scope.Platforms) == 0 {
			continue
		}
		err := db.Read(ctx, func(tx *sql.Tx) error {
			var err error
			scope, err = scope.current(ctx, tx)
			return err
		})
		if err != nil {
			return err
		}
		if len(scope.Platforms) != 0 {
			k.scopes[db.ID] = scope
			k.PlatformIDs = append(k.PlatformIDs, scope.Platforms...)
			k.AuthorIDs = append(k.AuthorIDs, scope.Authors...)
		}
		if len(members) > 1 {
			for _, id := range scope.Platforms {
				k.Sources = append(k.Sources, library.PlatformSource{DatabaseID: db.ID, ID: id})
			}
		}
	}
	slices.Sort(k.PlatformIDs)
	k.PlatformIDs = slices.Compact(k.PlatformIDs)
	slices.Sort(k.AuthorIDs)
	if in.PlatformIDs != nil && !sameSelection(*in.PlatformIDs, k.PlatformIDs) {
		return library.InvalidField("platformIds")
	}
	if in.AuthorIDs != nil && !sameSelection(*in.AuthorIDs, k.AuthorIDs) {
		return library.InvalidField("authorIds")
	}
	return nil
}

// What was selected in libraries that are not open. Nobody can see it while
// editing the key, so a replacement leaves it alone. Two things still reach
// it, because a revoked right must not come back with a drive: an empty list,
// and a built-in platform that is taken out, since its ID is the same everywhere.
func absent(saved map[string]queryScope, members []*store.DB, in KeyInput) map[string]queryScope {
	rest := maps.Clone(saved)
	var shown []string
	for _, db := range members {
		shown = append(shown, saved[db.ID].Platforms...)
		delete(rest, db.ID)
	}
	for db, scope := range rest {
		if in.PlatformIDs != nil {
			kept := *in.PlatformIDs
			scope.Platforms = slices.DeleteFunc(scope.Platforms, func(id string) bool {
				return len(kept) == 0 || slices.Contains(shown, id) && !slices.Contains(kept, id)
			})
		}
		if in.AuthorIDs != nil && len(*in.AuthorIDs) == 0 {
			scope.Authors = []string{}
		}
		rest[db] = scope
		if len(scope.Platforms) == 0 {
			delete(rest, db)
		}
	}
	return rest
}

// Missing, out-of-scope, ambiguous and duplicate IDs all invalidate a replacement.
func sameSelection(ids, found []string) bool {
	sorted := slices.Clone(ids)
	slices.Sort(sorted)
	return slices.Equal(sorted, found) && len(slices.Compact(sorted)) == len(sorted)
}

func (k Key) saveScope(ctx context.Context, tx *sql.Tx) error {
	data, err := json.Marshal(k.scopes)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE mcp_keys SET scope=? WHERE id=?", string(data), k.ID)
	return err
}

// Re-read the key on the primary writer so concurrent creations and
// edits cannot overwrite each other. Only MCP creates supply this callback.
func (s *Keys) includeCreated(ctx context.Context, keyID, db, platform string) func(*sql.Tx, string) error {
	return func(local *sql.Tx, id string) error {
		update := func(tx *sql.Tx) error {
			k, err := scanKey(tx.QueryRowContext(ctx, keyQuery+" WHERE id=?", keyID))
			if err != nil {
				return err
			}
			scope := k.scopes[db]
			if platform == "" {
				if !k.Can(PlatformCreate) {
					return library.ErrNotFound
				}
				scope.Platforms = append(scope.Platforms, id)
			} else {
				if !k.Can(AuthorCreate) || !k.AllowsPlatform(db, platform) {
					return library.ErrNotFound
				}
				scope.Authors = append(scope.Authors, id)
			}
			k.scopes[db] = scope
			return k.saveScope(ctx, tx)
		}
		if db == s.db.ID {
			return update(local)
		}
		// A failed primary update must abort the pending attached insert.
		// The ID cannot match a resource until the local commit succeeds.
		return s.db.Write(ctx, update)
	}
}

func (s *Keys) CreatePlatform(ctx context.Context, keyID string, lib *library.Service, in library.PlatformInput) (library.Platform, error) {
	p, err := lib.CreatePlatformWith(ctx, in, s.includeCreated(ctx, keyID, lib.DatabaseID(), ""))
	if err == nil {
		s.bus.Publish(events.Change{Topic: events.MCPKeys})
	}
	return p, err
}

func (s *Keys) CreateAuthor(ctx context.Context, keyID string, lib *library.Service, in library.AuthorInput) (library.Author, error) {
	if in.PlatformID == nil || *in.PlatformID == "" {
		return library.Author{}, library.InvalidField("platformId")
	}
	a, err := lib.CreateAuthorWith(ctx, in, s.includeCreated(ctx, keyID, lib.DatabaseID(), *in.PlatformID))
	if err == nil {
		s.bus.Publish(events.Change{Topic: events.MCPKeys})
	}
	return a, err
}
