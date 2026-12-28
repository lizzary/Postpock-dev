package library

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"

	"postpock/internal/content"
	"postpock/internal/filestore"
)

// SnapshotRecord describes one manifest and its immutable originals. Neither
// local rowids nor derived state (indexes, last reads, etc.) belong in Data.
type SnapshotRecord struct {
	Kind, ID, AuthorID, PlatformID, Name string
	Revision                             int64
	Data                                 []byte
	Files                                []filestore.File
	unchanged                            bool
	favoritesOnly                        bool
	lastViewedAt                         *int64
	documents                            map[string]*filestore.Document
}

func (r SnapshotRecord) Digest() string {
	return plumbing.ComputeHash(plumbing.BlobObject, r.Data).String()
}

type savedViews map[string]json.RawMessage

type savedCatalog struct {
	Kind      string          `json:"kind"`
	Platforms []savedPlatform `json:"platforms"`
	Order     []string        `json:"authorOrder"`
	Views     savedViews      `json:"views"`
}

type savedPlatform struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	Icon      string `json:"icon"`
	URL       string `json:"url"`
	AuthorURL string `json:"authorUrl"`
	Position  int    `json:"position"`
	Builtin   bool   `json:"builtin"`
	Revision  int64  `json:"revision"`
}

type savedAuthor struct {
	Kind       string      `json:"kind"`
	ID         string      `json:"id"`
	PlatformID string      `json:"platformId"`
	Handle     string      `json:"handle"`
	RemoteID   *string     `json:"remoteId"`
	Name       string      `json:"name"`
	Bio        string      `json:"bio"`
	URL        string      `json:"url"`
	Avatar     string      `json:"avatar"`
	Header     string      `json:"header"`
	Cover      string      `json:"cover"`
	Crop       float64     `json:"crop"`
	Edited     []string    `json:"edited"`
	Revision   int64       `json:"revision"`
	Files      []savedFile `json:"files"`
	Views      savedViews  `json:"views"`
}

type savedFile struct {
	filestore.File
	Role          string  `json:"role"`
	Position      int     `json:"position"`
	ImagePosition *int    `json:"image_position"`
	Alt           string  `json:"alt"`
	SourceID      *string `json:"source_id"`
}

type savedPost struct {
	Kind     string `json:"kind"`
	AuthorID string `json:"authorId"`
	Article  struct {
		Posts []postFields `json:"posts"`
		Keys  []struct {
			Kind   string                       `json:"kind"`
			Key    string                       `json:"key"`
			Value  string                       `json:"value"`
			Labels map[string]map[string]string `json:"labels"`
		} `json:"post_keys"`
		Files     []savedFile `json:"files"`
		Favorites []struct {
			ID         string  `json:"id"`
			FileID     *string `json:"file_id"`
			AddedAt    int64   `json:"added_at"`
			BatchOrder int     `json:"batch_order"`
			Position   *int    `json:"position"`
		} `json:"favorites"`
		Notes []struct {
			FileID   string `json:"file_id"`
			Position int    `json:"position"`
			Data     Note   `json:"data"`
		} `json:"notes"`
	} `json:"article"`
}

type postFields struct {
	ID           string       `json:"id"`
	RemoteID     *string      `json:"remote_id"`
	SourceURL    *string      `json:"source_url"`
	Title        string       `json:"title"`
	Subtitle     string       `json:"subtitle"`
	Published    int64        `json:"published_at"`
	Archived     int64        `json:"archived_at"`
	Cover        *string      `json:"cover_id"`
	Body         content.Body `json:"body"`
	Language     string       `json:"language"`
	SourceHash   *string      `json:"source_hash"`
	Fingerprint  *string      `json:"fingerprint"`
	Updated      *int64       `json:"source_updated_at"`
	Parser       *int         `json:"parser_version"`
	Modified     int          `json:"local_modified"`
	Edited       *int64       `json:"edited_at"`
	Revision     int64        `json:"revision"`
	TextRevision int64        `json:"text_revision"`
}

func (r SnapshotRecord) encode(value any, files []savedFile) (SnapshotRecord, error) {
	var err error
	r.Data, err = json.MarshalIndent(value, "", "  ")
	for _, f := range files {
		r.Files = append(r.Files, f.File)
	}
	return r, err
}

func (c savedCatalog) record() (SnapshotRecord, error) {
	return SnapshotRecord{Kind: "library", ID: "library"}.encode(c, nil)
}

func (a savedAuthor) record() (SnapshotRecord, error) {
	return SnapshotRecord{Kind: "author", ID: a.ID, AuthorID: a.ID, PlatformID: a.PlatformID, Name: a.Name, Revision: a.Revision}.encode(a, a.Files)
}

func (p savedPost) record() (SnapshotRecord, error) {
	if len(p.Article.Posts) != 1 {
		return SnapshotRecord{}, invalid("article")
	}
	f := p.Article.Posts[0]
	return SnapshotRecord{Kind: "post", ID: f.ID, AuthorID: p.AuthorID, Name: f.Title, Revision: f.Revision}.encode(p, p.Article.Files)
}

var snapshotPostSQL = `SELECT a.id,` + packTables(articleTables, true) + ` FROM posts p JOIN authors a ON a.pk=p.author_id ORDER BY p.id`

// SnapshotRecords uses a single read transaction for all manifests. The caller
// can discard unchanged records as they arrive, before opening any originals.
func SnapshotRecords(ctx context.Context, tx *sql.Tx, visit func(SnapshotRecord) error) error {
	catalog, authors, err := readCatalog(ctx, tx)
	if err != nil {
		return err
	}
	emit := func(r SnapshotRecord, err error) error {
		if err != nil {
			return err
		}
		return visit(r)
	}
	if err := emit(catalog.record()); err != nil {
		return err
	}
	for _, a := range authors {
		if err := emit(a.record()); err != nil {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, snapshotPostSQL)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		p := savedPost{Kind: "post"}
		var data []byte
		if err := rows.Scan(&p.AuthorID, &data); err != nil {
			return err
		}
		if err := json.Unmarshal(data, &p.Article); err != nil {
			return fmt.Errorf("read saved article: %w", err)
		}
		if err := emit(p.record()); err != nil {
			return err
		}
	}
	return rows.Err()
}

func readCatalog(ctx context.Context, tx *sql.Tx) (savedCatalog, []savedAuthor, error) {
	c := savedCatalog{Kind: "library", Order: []string{}, Views: savedViews{}}
	var data []byte
	err := tx.QueryRowContext(ctx, `SELECT json_group_array(json_object(
		'id',id,'name',name,'color',color,'icon',icon,'url',url,'authorUrl',author_url,
		'position',position,'builtin',json(iif(builtin,'true','false')),'revision',revision) ORDER BY position)
		FROM platforms`).Scan(&data)
	if err != nil {
		return c, nil, err
	}
	if err := json.Unmarshal(data, &c.Platforms); err != nil {
		return c, nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT a.id,p.id,a.handle,a.remote_id,a.name,a.bio,a.url,a.avatar,a.header,a.cover,a.crop,a.edited,a.revision
		FROM authors a JOIN platforms p ON p.pk=a.platform_id ORDER BY coalesce(a.position,a.pk)`)
	if err != nil {
		return c, nil, err
	}
	defer rows.Close()
	var authors []savedAuthor
	indices := map[string]int{}
	for rows.Next() {
		a := savedAuthor{Kind: "author", Files: []savedFile{}, Views: savedViews{}}
		if err := rows.Scan(&a.ID, &a.PlatformID, &a.Handle, &a.RemoteID, &a.Name, &a.Bio, &a.URL, &a.Avatar, &a.Header, &a.Cover, &a.Crop, &data, &a.Revision); err != nil {
			return c, nil, err
		}
		if err := json.Unmarshal(data, &a.Edited); err != nil {
			return c, nil, err
		}
		indices[a.ID] = len(authors)
		c.Order = append(c.Order, a.ID)
		authors = append(authors, a)
	}
	if err := rows.Err(); err != nil {
		return c, nil, err
	}
	pics, err := tx.QueryContext(ctx, `SELECT a.id,f.id,f.name,f.extension,f.size,f.kind,f.mime,coalesce(f.width,0),coalesce(f.height,0),
		coalesce(f.duration_ms,0),coalesce(f.sample_hash,''),coalesce(f.crc32,0),f.role,f.source_id
		FROM files f JOIN authors a ON a.pk=f.author_id WHERE f.post_id IS NULL ORDER BY f.id`)
	if err != nil {
		return c, nil, err
	}
	defer pics.Close()
	for pics.Next() {
		var id string
		var f savedFile
		if err := pics.Scan(&id, &f.ID, &f.Name, &f.Extension, &f.Size, &f.Kind, &f.MIME, &f.Width, &f.Height, &f.DurationMS, &f.SampleHash, &f.CRC32, &f.Role, &f.SourceID); err != nil {
			return c, nil, err
		}
		a := &authors[indices[id]]
		a.Files = append(a.Files, f)
	}
	if err := pics.Err(); err != nil {
		return c, nil, err
	}
	views, err := tx.QueryContext(ctx, `SELECT scope,value FROM view_prefs`)
	if err != nil {
		return c, nil, err
	}
	defer views.Close()
	for views.Next() {
		var scope string
		var v []byte
		if err := views.Scan(&scope, &v); err != nil {
			return c, nil, err
		}
		// Page preferences are supplied as arbitrary JSON. Canonicalize nested
		// object keys too, without rounding large integers through float64.
		var value map[string]any
		decoder := json.NewDecoder(bytes.NewReader(v))
		decoder.UseNumber()
		if err := decoder.Decode(&value); err != nil {
			return c, nil, err
		}
		v, err = json.Marshal(value)
		if err != nil {
			return c, nil, err
		}
		if _, id, ok := strings.Cut(scope, "author:"); ok {
			index, found := indices[id]
			if !found {
				return c, nil, invalid("scope")
			}
			authors[index].Views[scope] = v
		} else {
			c.Views[scope] = v
		}
	}
	return c, authors, views.Err()
}

// FilterSnapshot keeps library-wide preferences while dropping references to
// authors that have never been saved and were excluded by this selection.
func FilterSnapshot(r SnapshotRecord, keep map[string]bool) (SnapshotRecord, error) {
	if r.Kind == "author" {
		var a savedAuthor
		if err := json.Unmarshal(r.Data, &a); err != nil {
			return SnapshotRecord{}, err
		}
		if err := a.Views.filter(keep); err != nil {
			return SnapshotRecord{}, err
		}
		return a.record()
	}
	var c savedCatalog
	if err := json.Unmarshal(r.Data, &c); err != nil {
		return SnapshotRecord{}, err
	}
	c.Order = slices.DeleteFunc(c.Order, func(id string) bool { return !keep[id] })
	if err := c.Views.filter(keep); err != nil {
		return SnapshotRecord{}, err
	}
	return c.record()
}

func (views savedViews) filter(keep map[string]bool) error {
	for scope, v := range views {
		var prefs map[string]json.RawMessage
		if err := json.Unmarshal(v, &prefs); err != nil {
			return err
		}
		changed := false
		for _, key := range authorLists {
			raw, ok := prefs[key]
			if !ok {
				continue
			}
			var ids []string
			if err := json.Unmarshal(raw, &ids); err != nil {
				return err
			}
			filtered := slices.DeleteFunc(ids, func(id string) bool { return !keep[id] })
			if len(filtered) != len(ids) {
				prefs[key], _ = json.Marshal(filtered)
				changed = true
			}
		}
		if changed {
			views[scope], _ = json.Marshal(prefs)
		}
	}
	return nil
}

func SnapshotPlatforms(r SnapshotRecord) []SnapshotRecord {
	var c savedCatalog
	if json.Unmarshal(r.Data, &c) != nil {
		return nil
	}
	out := make([]SnapshotRecord, 0, len(c.Platforms))
	for _, p := range c.Platforms {
		data := struct {
			savedPlatform
			View json.RawMessage `json:"view"`
		}{p, c.Views["media:platform:"+p.ID]}
		rec, _ := SnapshotRecord{Kind: "platform", ID: p.ID, PlatformID: p.ID, Name: p.Name, Revision: p.Revision}.encode(data, nil)
		out = append(out, rec)
	}
	return out
}

func EmptySnapshot(r SnapshotRecord) bool {
	var c savedCatalog
	if json.Unmarshal(r.Data, &c) != nil || len(c.Order) != 0 || len(c.Views) != 0 || len(c.Platforms) != 4 {
		return false
	}
	for _, p := range c.Platforms {
		if !p.Builtin || p.Revision != 1 {
			return false
		}
	}
	return true
}

// ParseSnapshot reconstructs all identifiers and referenced originals from the
// manifest itself. The repository must match these to its actual tree entries.
func ParseSnapshot(data []byte) (SnapshotRecord, error) {
	var h struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(data, &h); err != nil {
		return SnapshotRecord{}, err
	}
	var r SnapshotRecord
	var err error
	switch h.Kind {
	case "library":
		var c savedCatalog
		if err = json.Unmarshal(data, &c); err == nil {
			r, err = c.record()
		}
	case "author":
		var a savedAuthor
		if err = json.Unmarshal(data, &a); err == nil {
			r, err = a.record()
		}
	case "post":
		var p savedPost
		if err = json.Unmarshal(data, &p); err == nil {
			r, err = p.record()
		}
	default:
		return SnapshotRecord{}, invalid("kind")
	}
	if err != nil {
		return SnapshotRecord{}, err
	}
	if !bytes.Equal(data, r.Data) {
		return SnapshotRecord{}, invalid("manifest")
	}
	return r, nil
}
