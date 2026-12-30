package settings

import (
	"context"
	"database/sql"
	"strings"

	"postpock/internal/events"
)

// An absent model, GPU choice or rule means "use the default". Reset only
// the known portable keys, leaving private state and future keys untouched.
const portableKeys = "('language','theme','syncThreads','index','model.text','model.image','gpu','mcp.enabled')"

type platformDisplay struct {
	id, name, color, icon, url, authorURL string
	builtin                               bool
}

// Builtin IDs are stable. Custom platforms share a display when the names
// match, even if their local IDs are different.
func (v platformDisplay) key() string {
	if v.builtin {
		return "builtin:" + v.id
	}
	return "custom:" + v.name
}

type preferences struct {
	settings  string
	views     map[string]string
	platforms map[string]platformDisplay
}

// SyncTo takes one consistent snapshot, releases the source, then updates
// one target in a local transaction. No credentials or membership travel.
func (s *Service) SyncTo(ctx context.Context, target *Service) error {
	if s.db.ID == target.db.ID {
		return InvalidField("ids")
	}
	var p preferences
	s.mu.RLock()
	values := s.value
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		return p.read(ctx, tx, s.db.ID, target.db.ID)
	})
	s.mu.RUnlock()
	if err != nil {
		return err
	}
	target.mu.Lock()
	err = target.db.Write(ctx, func(tx *sql.Tx) error {
		return p.apply(ctx, tx)
	})
	if err == nil {
		target.value = values
	}
	target.mu.Unlock()
	if err == nil {
		target.bus.Publish(events.Change{Topic: events.Settings})
		target.bus.Publish(events.Change{Topic: events.Library})
	}
	return err
}

func (p *preferences) read(ctx context.Context, tx *sql.Tx, id, target string) error {
	if err := tx.QueryRowContext(ctx, "SELECT json_group_object(key,value) FROM settings WHERE key IN "+portableKeys).Scan(&p.settings); err != nil {
		return err
	}
	// Prefer the active joint layout, stripping selections and manual
	// ordering. The target keeps its own lists and all author-scoped views.
	rows, err := tx.QueryContext(ctx, `WITH layouts AS (
		SELECT scope,value,0 AS joint FROM view_prefs
		UNION ALL
		SELECT scope,value,1 FROM library_refs WHERE kind='view' AND object_id=''
			AND (database_id=? OR (database_id=? AND scope GLOB 'media:platform:*'))
	)
	SELECT scope,json_remove(value,'$.authorIds','$.authorOrder','$.platformIds','$.platformOrder',
		'$.postIds','$.fileIds','$.favoriteOrder','$.databaseId','$.authorId','$.postId','$.platformId','$.fileId')
	FROM layouts WHERE scope IN ('home','media','favorites','export:home') OR scope GLOB 'media:platform:*'
	ORDER BY joint`, id, target)
	if err != nil {
		return err
	}
	defer rows.Close()
	p.views = make(map[string]string)
	for rows.Next() {
		var scope, value string
		if err := rows.Scan(&scope, &value); err != nil {
			return err
		}
		p.views[scope] = value
	}
	if err := rows.Err(); err != nil {
		return err
	}
	list, err := displays(ctx, tx)
	if err != nil {
		return err
	}
	p.platforms = make(map[string]platformDisplay)
	for _, v := range list {
		if _, exists := p.platforms[v.key()]; !exists {
			p.platforms[v.key()] = v
		}
	}
	return nil
}

func displays(ctx context.Context, tx *sql.Tx) ([]platformDisplay, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id,name,color,icon,url,author_url,builtin FROM platforms ORDER BY position,pk")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []platformDisplay
	for rows.Next() {
		var v platformDisplay
		if err := rows.Scan(&v.id, &v.name, &v.color, &v.icon, &v.url, &v.authorURL, &v.builtin); err != nil {
			return nil, err
		}
		list = append(list, v)
	}
	return list, rows.Err()
}

func (p *preferences) apply(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key IN "+portableKeys); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO settings(key,value) SELECT key,value FROM json_each(?)", p.settings); err != nil {
		return err
	}
	saveView := func(scope, value string) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO view_prefs(scope,value) VALUES(?,?)
			ON CONFLICT(scope) DO UPDATE SET value=json_patch(view_prefs.value,excluded.value)`, scope, value)
		return err
	}
	for scope, value := range p.views {
		if !strings.HasPrefix(scope, "media:platform:") {
			if err := saveView(scope, value); err != nil {
				return err
			}
		}
	}
	list, err := displays(ctx, tx)
	if err != nil {
		return err
	}
	for _, local := range list {
		sourceID := local.id
		if v, ok := p.platforms[local.key()]; ok {
			sourceID = v.id
			v.id = local.id
			if v != local {
				if _, err := tx.ExecContext(ctx, `UPDATE platforms SET name=?,color=?,icon=?,url=?,author_url=?,revision=revision+1
					WHERE id=?`, v.name, v.color, v.icon, v.url, v.authorURL, local.id); err != nil {
					return err
				}
			}
		}
		if value, ok := p.views["media:platform:"+sourceID]; ok {
			if err := saveView("media:platform:"+local.id, value); err != nil {
				return err
			}
		}
	}
	return nil
}
