package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"time"

	"postpock/internal/events"
	"postpock/internal/filestore"
)

type Author struct {
	ID         string     `json:"id"`
	PlatformID string     `json:"platformId"`
	Handle     *string    `json:"handle"`
	Name       string     `json:"name"`
	Bio        *string    `json:"bio"`
	URL        *string    `json:"url"`
	Avatar     *string    `json:"avatar"`
	Header     *string    `json:"header"`
	Cover      *string    `json:"cover"`
	Crop       float64    `json:"crop"`
	PostCount  int        `json:"postCount"`
	LastPostAt *time.Time `json:"lastPostAt"`
	MediaCount int        `json:"mediaCount"`
	FileCount  int        `json:"fileCount"`
	Bytes      int64      `json:"bytes"`
}

type AuthorInput struct {
	PlatformID *string  `json:"platformId,omitempty"`
	Handle     *string  `json:"handle,omitempty"`
	Name       *string  `json:"name,omitempty"`
	Bio        *string  `json:"bio,omitempty"`
	URL        *string  `json:"url,omitempty"`
	Avatar     *string  `json:"avatar,omitempty"`
	Header     *string  `json:"header,omitempty"`
	Cover      *string  `json:"cover,omitempty"`
	Crop       *float64 `json:"crop,omitempty"`
}

// ArticleFileSQL is shared by counts, statistics and exports. Profile
// pictures, link previews and video posters only contribute to disk usage.
const ArticleFileSQL = `f.post_id IS NOT NULL AND f.role IN ('cover','image','video','audio','attachment')`

// The home page and the media query use the same author sort keys.
const (
	AuthorPostCountSQL = "(SELECT count(*) FROM posts WHERE author_id=a.pk)"
	AuthorLatestSQL    = "(SELECT max(published_at) FROM posts WHERE author_id=a.pk)"
	AuthorPositionSQL  = "coalesce(a.position,a.pk)"
)

func authors(ctx context.Context, tx *sql.Tx, id, keyID string) ([]Author, error) {
	q := `SELECT a.id,p.id,NULLIF(a.handle,''),a.name,NULLIF(a.bio,''),NULLIF(a.url,''),p.author_url,
        NULLIF(a.avatar,''),NULLIF(a.header,''),NULLIF(a.cover,''),a.crop,
        ` + AuthorPostCountSQL + `,` + AuthorLatestSQL + `,
        (SELECT count(*) FROM files f WHERE f.author_id=a.pk AND ` + MediaFileSQL + `),
        (SELECT count(*) FROM files f WHERE f.author_id=a.pk AND ` + ArticleFileSQL + `),
        (SELECT coalesce(sum(size),0) FROM files f WHERE f.author_id=a.pk AND ` + ArticleFileSQL + `)
        FROM authors a JOIN platforms p ON a.platform_id=p.pk`
	var args []any
	if id != "" {
		q += " WHERE a.id=?"
		args = append(args, id)
	} else if keyID != "" {
		q += " WHERE a.pk IN (" + KeyAuthorsSQL + ")"
		args = append(args, keyID)
	}
	rows, err := tx.QueryContext(ctx, q+" ORDER BY p.position,"+AuthorPositionSQL, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Author{}
	for rows.Next() {
		var a Author
		var format string
		var last sql.NullInt64
		if err := rows.Scan(&a.ID, &a.PlatformID, &a.Handle, &a.Name, &a.Bio, &a.URL, &format, &a.Avatar, &a.Header, &a.Cover, &a.Crop, &a.PostCount, &last, &a.MediaCount, &a.FileCount, &a.Bytes); err != nil {
			return nil, err
		}
		if last.Valid {
			t := time.UnixMilli(last.Int64)
			a.LastPostAt = &t
		}
		if a.URL == nil && a.Handle != nil && format != "" {
			link := strings.Replace(format, "{id}", url.PathEscape(*a.Handle), 1)
			if website(link) {
				a.URL = &link
			}
		}
		result = append(result, a)
	}
	return result, rows.Err()
}

func (s *Service) Authors(ctx context.Context) (list []Author, err error) {
	return s.AuthorsForKey(ctx, "")
}

const KeyAuthorsSQL = `SELECT m.author_id FROM mcp_key_authors m
	JOIN mcp_keys k ON k.pk=m.key_id WHERE k.id=?`

func (s *Service) AuthorsForKey(ctx context.Context, keyID string) (list []Author, err error) {
	err = s.db.Read(ctx, func(tx *sql.Tx) error {
		var e error
		list, e = authors(ctx, tx, "", keyID)
		return e
	})
	return list, err
}

func author(ctx context.Context, tx *sql.Tx, id string) (Author, error) {
	if id == "" {
		return Author{}, ErrNotFound
	}
	list, err := authors(ctx, tx, id, "")
	if err != nil {
		return Author{}, err
	}
	if len(list) == 0 {
		return Author{}, ErrNotFound
	}
	return list[0], nil
}

func (s *Service) Author(ctx context.Context, id string) (a Author, err error) {
	err = s.db.Read(ctx, func(tx *sql.Tx) error {
		var e error
		a, e = author(ctx, tx, id)
		return e
	})
	return a, err
}

func (in AuthorInput) Pictures() map[string]*string {
	return map[string]*string{"avatar": in.Avatar, "header": in.Header, "cover": in.Cover}
}

func (in AuthorInput) validate() error {
	if in == (AuthorInput{}) {
		return invalid("body")
	}
	if in.Name != nil && strings.TrimSpace(*in.Name) == "" {
		return invalid("name")
	}
	if in.PlatformID != nil && *in.PlatformID == "" {
		return invalid("platformId")
	}
	if in.URL != nil && !website(*in.URL) {
		return invalid("url")
	}
	if in.Crop != nil && (*in.Crop < 0 || *in.Crop > 1) {
		return invalid("crop")
	}
	for field, pattern := range in.Pictures() {
		if pattern != nil && *pattern != "" && !patternName.MatchString(*pattern) {
			return invalid(field)
		}
	}
	return nil
}

func (in AuthorInput) edited(previous string) (string, error) {
	fields := []string{}
	if err := json.Unmarshal([]byte(previous), &fields); err != nil {
		return "", err
	}
	for name, value := range map[string]*string{"name": in.Name, "handle": in.Handle, "url": in.URL, "bio": in.Bio, "avatar": in.Avatar, "header": in.Header, "cover": in.Cover} {
		if value != nil {
			fields = append(fields, name)
		}
	}
	if in.Crop != nil {
		fields = append(fields, "crop")
	}
	slices.Sort(fields)
	data, err := json.Marshal(slices.Compact(fields))
	return string(data), err
}

func (s *Service) SaveAuthor(ctx context.Context, id string, create bool, in AuthorInput, pictures map[string]filestore.File) (Author, error) {
	return s.saveAuthor(ctx, id, create, in, pictures, "")
}

func (s *Service) CreateAuthorForKey(ctx context.Context, keyID string, in AuthorInput) (Author, error) {
	return s.saveAuthor(ctx, newID("author"), true, in, nil, keyID)
}

func (s *Service) saveAuthor(ctx context.Context, id string, create bool, in AuthorInput, pictures map[string]filestore.File, keyID string) (Author, error) {
	if create && in.PlatformID == nil {
		return Author{}, invalid("platformId")
	}
	if create && in.Name == nil {
		return Author{}, invalid("name")
	}
	if err := in.validate(); err != nil {
		return Author{}, err
	}
	var result Author
	var granted bool
	var removed []filestore.File
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		var oldPlatform, platform, pk int64
		var name string
		edited := "[]"
		if !create {
			err := tx.QueryRowContext(ctx, "SELECT pk,platform_id,name,edited FROM authors WHERE id=?", id).Scan(&pk, &oldPlatform, &name, &edited)
			if err == sql.ErrNoRows {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
		}
		platform = oldPlatform
		if in.PlatformID != nil {
			err := tx.QueryRowContext(ctx, "SELECT pk FROM platforms WHERE id=?", *in.PlatformID).Scan(&platform)
			if err == sql.ErrNoRows {
				return invalid("platformId")
			}
			if err != nil {
				return err
			}
		}
		edited, err := in.edited(edited)
		if err != nil {
			return err
		}
		updatedName := changeText(name, in.Name)
		if create {
			_, err = tx.ExecContext(ctx, `INSERT INTO authors(id,platform_id,name,handle,bio,url,avatar,header,cover,crop,edited)
                VALUES(?,?,?,trim(coalesce(?,'')),coalesce(?,''),coalesce(?,''),coalesce(?,''),coalesce(?,''),coalesce(?,''),coalesce(?,0.5),?)`,
				id, platform, updatedName, in.Handle, in.Bio, in.URL, in.Avatar, in.Header, in.Cover, in.Crop, edited)
		} else {
			if name != updatedName {
				if _, err := tx.ExecContext(ctx, "UPDATE posts SET text_revision=text_revision+1 WHERE author_id=?", pk); err != nil {
					return err
				}
			}
			if oldPlatform != platform {
				// Imported IDs, links and custom keys belong to the original platform.
				var linked bool
				err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM posts WHERE author_id=?1 AND remote_id IS NOT NULL)
					OR EXISTS(SELECT 1 FROM deleted_posts WHERE author_id=?1 AND expires_at>?2
					 AND json_extract(data,'$.article.posts[0].remote_id') IS NOT NULL)`, pk, s.now().UnixMilli()).Scan(&linked)
				if err != nil {
					return err
				}
				if linked {
					return ErrConflict
				}
				if _, err := tx.ExecContext(ctx, "DELETE FROM checklists WHERE author_id=?", pk); err != nil {
					return err
				}
			}
			_, err = tx.ExecContext(ctx, `UPDATE authors SET platform_id=?,name=?,handle=coalesce(trim(?),handle),bio=coalesce(?,bio),
                url=coalesce(?,url),avatar=coalesce(?,avatar),header=coalesce(?,header),cover=coalesce(?,cover),crop=coalesce(?,crop),edited=?,
                remote_id=CASE WHEN platform_id=? THEN remote_id END,revision=revision+1 WHERE pk=?`,
				platform, updatedName, in.Handle, in.Bio, in.URL, in.Avatar, in.Header, in.Cover, in.Crop, edited, platform, pk)
			if err == nil && oldPlatform != platform {
				err = pruneSyncState(ctx, tx)
			}
		}
		if err != nil {
			return err
		}
		if keyID != "" {
			// The trigger may already have granted the key access.
			if _, err := tx.ExecContext(ctx, `INSERT INTO mcp_key_authors(key_id,author_id)
				VALUES((SELECT pk FROM mcp_keys WHERE id=?),(SELECT pk FROM authors WHERE id=?))
				ON CONFLICT DO NOTHING`, keyID, id); err != nil {
				return err
			}
		}
		for role, ref := range in.Pictures() {
			if ref == nil {
				continue
			}
			var old filestore.File
			err = tx.QueryRowContext(ctx, `SELECT id,extension FROM files WHERE post_id IS NULL AND role=?
				AND author_id=(SELECT pk FROM authors WHERE id=?)`, role, id).Scan(&old.ID, &old.Extension)
			if err != nil && err != sql.ErrNoRows {
				return err
			}
			if old.ID == *ref {
				continue
			}
			if old.ID != "" {
				if _, err = tx.ExecContext(ctx, "DELETE FROM files WHERE id=?", old.ID); err != nil {
					return err
				}
				removed = append(removed, old)
			}
			if f, ok := pictures[role]; ok {
				if f.ID != *ref || f.Kind != "image" {
					return invalid(role)
				}
				if err = insertFile(ctx, tx, id, 0, File{File: f, Role: role}, nil); err != nil {
					return err
				}
			} else if strings.HasPrefix(*ref, "file_") || strings.HasPrefix(*ref, "upload_") {
				return invalid(role)
			}
		}
		result, err = author(ctx, tx, id)
		if err == nil && create {
			err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM mcp_key_authors WHERE
				author_id=(SELECT pk FROM authors WHERE id=?))`, id).Scan(&granted)
		}
		return err
	})
	if err == nil {
		s.removeFiles(id, "", removed)
		s.changed([]string{id}, nil)
		if granted {
			s.bus.Publish(events.Change{Topic: events.MCPKeys, AuthorIDs: []string{id}})
		}
		if !create && (in.Handle != nil || in.PlatformID != nil) {
			s.checklistChanged([]string{id}, nil)
		}
	}
	return result, err
}
