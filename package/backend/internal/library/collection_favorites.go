package library

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
)

const favoriteLookup = `SELECT id,pk,NULL FROM posts WHERE id=?1
	UNION ALL SELECT iif(f.role='cover',p.id,f.id),p.pk,iif(f.role='cover',NULL,f.pk)
	FROM files f JOIN posts p ON p.pk=f.post_id WHERE f.id=?1 AND ` + ArticleFileSQL

// Resolve the full batch first, including the cover-to-post normalization.
// An invalid or ambiguous target must not partially apply a batch.
func (c Collection) ChangeFavorites(ctx context.Context, in FavoriteChange) error {
	if len(c) == 1 {
		return c[0].ChangeFavorites(ctx, in)
	}
	n := len(in.Add) + len(in.Remove)
	if n == 0 || n > 500 {
		return invalid("ids")
	}
	groups := make([]FavoriteChange, len(c))
	positions := make([][]int, len(c))
	ids := slices.Concat(in.Add, in.Remove)
	found := make([]bool, n)
	for i, s := range c {
		err := s.db.Read(ctx, func(tx *sql.Tx) error {
			lookup, err := tx.PrepareContext(ctx, favoriteLookup)
			if err != nil {
				return err
			}
			defer lookup.Close()
			seen := map[string]bool{}
			for j, id := range ids {
				if id == "" {
					return invalid("ids")
				}
				var normalized string
				var post int64
				var file *int64
				err := lookup.QueryRowContext(ctx, id).Scan(&normalized, &post, &file)
				if errors.Is(err, sql.ErrNoRows) {
					continue
				}
				if err != nil {
					return err
				}
				if found[j] {
					return ErrConflict
				}
				found[j] = true
				add := j < len(in.Add)
				if previous, ok := seen[normalized]; ok && previous != add {
					return invalid("ids")
				}
				seen[normalized] = add
				if add {
					groups[i].Add = append(groups[i].Add, id)
					positions[i] = append(positions[i], j)
				} else {
					groups[i].Remove = append(groups[i].Remove, id)
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	if slices.Contains(found, false) {
		return ErrNotFound
	}
	// One click has one timestamp and one input order across drives.
	now := c[0].now().UnixMilli()
	for i, group := range groups {
		if len(group.Add)+len(group.Remove) != 0 {
			if err := c[i].changeFavorites(ctx, group, now, positions[i]); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c Collection) FavoriteItems(ctx context.Context, ids []string) ([]Favorite, error) {
	if len(c) == 1 {
		return c[0].FavoriteItems(ctx, ids)
	}
	m, err := c.VisiblePlatforms(ctx)
	if err != nil {
		return nil, err
	}
	hits := make(map[string]Favorite)
	for _, s := range c {
		items, err := s.FavoriteItems(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if _, ok := hits[item.ID]; ok {
				return nil, ErrConflict
			}
			item.DatabaseID = s.DatabaseID()
			m.PresentMedia(&item.Platform)
			hits[item.ID] = item
		}
	}
	items := make([]Favorite, 0, len(hits))
	for _, id := range ids {
		if item, ok := hits[id]; ok {
			items = append(items, item)
		}
	}
	return items, nil
}

type favoriteRow struct {
	ref              orderRef
	position, batch  int
	added, published int64
	name             string
}

// Only the keys required by this sort are loaded. File metadata, notes and
// post contents are fetched on demand by FavoriteItems.
func (c Collection) favoriteRows(ctx context.Context, sort, kind string) ([]favoriteRow, error) {
	var rows []favoriteRow
	cols := "0,''"
	switch sort {
	case "published-desc":
		cols = "p.published_at,''"
	case "author":
		cols = "p.published_at,lower(a.name)"
	case "name":
		cols = "0,lower(iif(f.kind='attachment',f.name,p.title_key))"
	case "", "added-asc", "added-desc", "custom":
	default:
		return nil, invalid("sort")
	}
	query := "SELECT v.id,v.added_at,v.batch_order," + cols + " FROM favorites v "
	if cols != "0,''" || kind != "" {
		query += "JOIN posts p ON p.pk=v.post_id JOIN authors a ON a.pk=p.author_id LEFT JOIN files f ON f.pk=v.file_id "
	}
	query += "WHERE v.removed_at IS NULL"
	var args []any
	switch kind {
	case "":
	case "post":
		query += " AND v.file_id IS NULL"
	case "video", "audio", "image", "attachment":
		query += " AND f.kind=?"
		args = append(args, kind)
	default:
		return nil, invalid("kind")
	}
	seen := map[string]bool{}
	for _, s := range c {
		err := s.db.Read(ctx, func(tx *sql.Tx) error {
			result, err := tx.QueryContext(ctx, query, args...)
			if err != nil {
				return err
			}
			defer result.Close()
			for result.Next() {
				var r favoriteRow
				if err := result.Scan(&r.ref.id, &r.added, &r.batch, &r.published, &r.name); err != nil {
					return err
				}
				if seen[r.ref.id] {
					return ErrConflict
				}
				seen[r.ref.id] = true
				r.ref.db = s.DatabaseID()
				// Restoring a recent removal preserves its date. Re-adding an
				// expired item gives it a new date and clears its custom rank.
				r.ref.version = strconv.FormatInt(r.added, 10)
				rows = append(rows, r)
			}
			return result.Err()
		})
		if err != nil {
			return nil, err
		}
	}
	return rows, nil
}

func (c Collection) Favorites(ctx context.Context, sort, kind string) (FavoriteList, error) {
	if len(c) == 1 {
		return c[0].Favorites(ctx, sort, kind)
	}
	rows, err := c.favoriteRows(ctx, sort, kind)
	if err != nil {
		return FavoriteList{}, err
	}
	if sort == "custom" {
		order, err := c[0].readOrder(ctx, "favorite")
		if err != nil {
			return FavoriteList{}, err
		}
		for i, r := range rows {
			position, ok := order[r.ref]
			if !ok {
				position = unranked
			}
			rows[i].position = position
		}
	}
	slices.SortFunc(rows, func(a, b favoriteRow) int {
		date := cmp.Compare(b.added, a.added)
		if sort == "added-asc" {
			date = -date
		}
		return cmp.Or(cmp.Compare(a.position, b.position), cmp.Compare(a.name, b.name), cmp.Compare(b.published, a.published),
			date, cmp.Compare(a.batch, b.batch), cmp.Compare(a.ref.id, b.ref.id))
	})
	out := FavoriteList{IDs: make([]string, len(rows))}
	for i, r := range rows {
		out.IDs[i] = r.ref.id
	}
	out.View, err = c.View(ctx, "favorites")
	return out, err
}
