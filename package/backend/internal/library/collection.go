package library

import (
	"cmp"
	"context"
	"database/sql"
	"slices"

	"postpock/internal/events"
)

// Collection is the ordered set of libraries leased by one request, primary
// first. A local Service never needs a reference to the other libraries.
type Collection []*Service

func (s *Service) DatabaseID() string { return s.db.ID }

type PlatformMap struct {
	Platforms []Platform
	display   map[string]string
}

func (m *PlatformMap) DisplayID(id string) string {
	return cmp.Or(m.display[id], id)
}

func (m *PlatformMap) LocalIDs(databaseID string, ids []string) []string {
	if m.display == nil {
		return slices.Clone(ids)
	}
	var local []string
	seen := make(map[string]bool)
	for _, id := range ids {
		visible := m.DisplayID(id)
		if seen[visible] {
			continue
		}
		seen[visible] = true
		for _, p := range m.Platforms {
			if p.ID != visible {
				continue
			}
			for _, source := range p.Sources {
				if source.DatabaseID == databaseID {
					local = append(local, source.ID)
				}
			}
		}
	}
	return local
}

// LocalPlatform resolves a merged platform selection without ever using an
// unrelated library's row as the target of an author write.
func (m *PlatformMap) LocalPlatform(databaseID, id string) (string, error) {
	ids := m.LocalIDs(databaseID, []string{id})
	if slices.Contains(ids, id) {
		return id, nil
	}
	switch len(ids) {
	case 0:
		return "", invalid("platformId")
	case 1:
		return ids[0], nil
	default:
		return "", ErrConflict
	}
}

// Missing returns a merged platform that is not in a library yet.
func (m *PlatformMap) Missing(databaseID, id string) *Platform {
	if len(m.LocalIDs(databaseID, []string{id})) > 0 {
		return nil
	}
	i := slices.IndexFunc(m.Platforms, func(p Platform) bool { return p.ID == m.DisplayID(id) })
	if i < 0 {
		return nil
	}
	return &m.Platforms[i]
}

func (c Collection) VisiblePlatforms(ctx context.Context) (*PlatformMap, error) {
	return c.PlatformsInScope(ctx, nil)
}

// Filter the sources before merging. Otherwise a same-name platform from
// outside the selection could supply the displayed ID or metadata.
func (c Collection) PlatformsInScope(ctx context.Context, allow func(string, string) bool) (*PlatformMap, error) {
	lists := make([][]Platform, len(c))
	for i, s := range c {
		list, err := s.Platforms(ctx)
		if err != nil {
			return nil, err
		}
		if allow != nil {
			list = slices.DeleteFunc(list, func(p Platform) bool { return !allow(s.DatabaseID(), p.ID) })
			for j := range list {
				list[j].Position = j
			}
		}
		lists[i] = list
	}
	return c.mergePlatforms(ctx, lists)
}

func (c Collection) mergePlatforms(ctx context.Context, lists [][]Platform) (*PlatformMap, error) {
	if len(c) == 1 {
		return &PlatformMap{Platforms: lists[0]}, nil
	}
	m := &PlatformMap{Platforms: []Platform{}, display: make(map[string]string)}
	names := map[string]string{}
	indices := map[string]int{}
	for i, list := range lists {
		for _, p := range list {
			// Builtins share an ID even if the user customized their name.
			id := cmp.Or(m.display[p.ID], names[p.Name], p.ID)
			m.display[p.ID] = id
			if _, ok := indices[id]; !ok {
				names[p.Name] = id
				indices[id] = len(m.Platforms)
				p.DatabaseID = c[i].DatabaseID()
				m.Platforms = append(m.Platforms, p)
			}
			entry := &m.Platforms[indices[id]]
			entry.Sources = append(entry.Sources, PlatformSource{c[i].DatabaseID(), p.ID})
		}
	}
	order, err := c[0].readOrder(ctx, "platform")
	if err != nil {
		return nil, err
	}
	for i := range m.Platforms {
		p := &m.Platforms[i]
		p.Position = unranked
		for _, s := range p.Sources {
			if pos, ok := order[orderRef{db: s.DatabaseID, id: s.ID}]; ok {
				p.Position = min(p.Position, pos)
			}
		}
	}
	slices.SortStableFunc(m.Platforms, func(a, b Platform) int { return cmp.Compare(a.Position, b.Position) })
	for i := range m.Platforms {
		m.Platforms[i].Position = i
	}
	return m, nil
}

func (m *PlatformMap) Present(a *Author, db string) {
	a.DatabaseID = db
	if display := m.DisplayID(a.PlatformID); display != a.PlatformID {
		a.LocalPlatformID, a.PlatformID = a.PlatformID, display
	}
}

func (c Collection) OrderPlatforms(ctx context.Context, ids []string) ([]Platform, error) {
	if len(c) == 1 {
		return c[0].OrderPlatforms(ctx, ids)
	}
	m, err := c.VisiblePlatforms(ctx)
	if err != nil {
		return nil, err
	}
	if len(ids) != len(m.Platforms) {
		return nil, invalid("ids")
	}
	pending := make(map[string]Platform, len(ids))
	for _, p := range m.Platforms {
		pending[p.ID] = p
	}
	positions := make(map[orderRef]int)
	for i, id := range ids {
		p, ok := pending[id]
		if !ok {
			return nil, invalid("ids")
		}
		delete(pending, id)
		p.Position = i
		m.Platforms[i] = p
		// If the representative is detached the remaining aliases keep rank.
		for _, s := range p.Sources {
			positions[orderRef{db: s.DatabaseID, id: s.ID}] = i
		}
	}
	if err := c[0].replaceOrder(ctx, "platform", positions); err != nil {
		return nil, err
	}
	c[0].changed(nil, nil)
	return m.Platforms, nil
}

const unranked = int(^uint(0) >> 1)

type orderRef struct {
	db, id, version string
}

func (s *Service) readOrder(ctx context.Context, kind string) (map[orderRef]int, error) {
	order := map[orderRef]int{}
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT database_id,object_id,value,position FROM library_refs WHERE kind=? AND scope=''`, kind)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var ref orderRef
			var position int
			if err := rows.Scan(&ref.db, &ref.id, &ref.version, &position); err != nil {
				return err
			}
			order[ref] = position
		}
		return rows.Err()
	})
	return order, err
}

func (s *Service) replaceOrder(ctx context.Context, kind string, order map[orderRef]int) error {
	return s.db.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM library_refs WHERE kind=? AND scope=''`, kind); err != nil {
			return err
		}
		stmt, err := tx.PrepareContext(ctx, `INSERT INTO library_refs(kind,scope,database_id,object_id,value,position) VALUES(?,'',?,?,?,?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for ref, position := range order {
			if _, err := stmt.ExecContext(ctx, kind, ref.db, ref.id, ref.version, position); err != nil {
				return err
			}
		}
		return nil
	})
}

func (c Collection) OrderFavorites(ctx context.Context, ids []string) error {
	if len(c) == 1 {
		return c[0].OrderFavorites(ctx, ids)
	}
	if ids == nil {
		return invalid("ids")
	}
	items, err := c.favoriteRows(ctx, "", "")
	if err != nil {
		return err
	}
	if len(items) != len(ids) {
		return ErrConflict
	}
	pending := make(map[string]orderRef, len(items))
	for _, item := range items {
		pending[item.ref.id] = item.ref
	}
	positions := make(map[orderRef]int, len(ids))
	for i, id := range ids {
		ref, ok := pending[id]
		if !ok {
			return invalid("ids")
		}
		delete(pending, id)
		positions[ref] = i
	}
	if err := c[0].replaceOrder(ctx, "favorite", positions); err != nil {
		return err
	}
	c[0].bus.Publish(events.Change{Topic: events.Favorites})
	return nil
}
