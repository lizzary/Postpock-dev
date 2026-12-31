package library

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"postpock/internal/filestore"
)

func validSnapshotID(id, kind string) bool {
	raw, ok := strings.CutPrefix(id, kind+"_")
	if !ok {
		return false
	}
	u, err := ulid.ParseStrict(raw)
	return err == nil && u.String() == raw
}

// The snapshot schema and foreign keys have already been checked. Validate
// the remaining business rules before installing any originals.
func validateSnapshot(ctx context.Context, tx *sql.Tx) error {
	platforms := map[string]bool{}
	builtins := []string{"fanbox", "x", "fantia", "patreon"}
	err := checkSnapshotRows(ctx, tx, `SELECT id,name,color,nullif(icon,''),nullif(url,''),nullif(author_url,''),position,builtin,revision
		FROM platforms ORDER BY position`, func(rows *sql.Rows) error {
		var p Platform
		var revision int64
		if err := rows.Scan(&p.ID, &p.Name, &p.Color, &p.Icon, &p.URL, &p.AuthorURL, &p.Position, &p.Builtin, &revision); err != nil {
			return err
		}
		if p.Position != len(platforms) || revision < 1 || p.Builtin != slices.Contains(builtins, p.ID) || !p.Builtin && !validSnapshotID(p.ID, "platform") {
			return invalid("platform")
		}
		platforms[p.ID] = true
		return p.apply(PlatformInput{})
	})
	if err != nil {
		return err
	}
	for _, id := range builtins {
		if !platforms[id] {
			return invalid("platform")
		}
	}

	authors := map[string]bool{}
	pictures := map[profileSlot]string{}
	err = checkSnapshotRows(ctx, tx, `SELECT id,platform_id,name,url,crop,avatar,header,cover,position,revision,remote_id,edited
		FROM authors ORDER BY position`, func(rows *sql.Rows) error {
		var a AuthorInput
		var id string
		var position int
		var revision int64
		var remote *string
		var raw []byte
		if err := rows.Scan(&id, &a.PlatformID, &a.Name, &a.URL, &a.Crop, &a.Avatar, &a.Header, &a.Cover, &position, &revision, &remote, &raw); err != nil {
			return err
		}
		if !validSnapshotID(id, "author") || revision < 1 || remote != nil && *remote == "" {
			return invalid("author")
		}
		if position != len(authors)+1 {
			return invalid("authorOrder")
		}
		if err := a.validate(); err != nil {
			return err
		}
		var edited []string
		if json.Unmarshal(raw, &edited) != nil || edited == nil {
			return invalid("edited")
		}
		for role, ref := range a.Pictures() {
			if strings.HasPrefix(*ref, "upload_") {
				return invalid("profile")
			}
			if strings.HasPrefix(*ref, "file_") {
				pictures[profileSlot{id, role}] = *ref
			}
		}
		authors[id] = true
		return nil
	})
	if err != nil {
		return err
	}

	err = checkSnapshotRows(ctx, tx, "SELECT scope,value FROM view_prefs", func(rows *sql.Rows) error {
		var scope string
		var raw []byte
		if err := rows.Scan(&scope, &raw); err != nil {
			return err
		}
		return validateSnapshotView(scope, raw, platforms, authors)
	})
	if err != nil {
		return err
	}
	if err := validateSnapshotPosts(ctx, tx, pictures); err != nil {
		return err
	}
	if err := validateSnapshotNotes(ctx, tx); err != nil {
		return err
	}
	if err := checkSnapshotRows(ctx, tx, "SELECT kind,key,labels FROM post_keys", func(rows *sql.Rows) error {
		var kind, key string
		var raw []byte
		if err := rows.Scan(&kind, &key, &raw); err != nil {
			return err
		}
		var labels map[string]map[string]string
		if key == "" || kind != "aggregate" && kind != "data" || raw != nil && json.Unmarshal(raw, &labels) != nil {
			return invalid("keys")
		}
		return nil
	}); err != nil {
		return err
	}
	return checkSnapshotRows(ctx, tx, `SELECT v.id,v.post_id,v.file_id,v.added_at,v.batch_order,v.position,coalesce(f.role,'')
		FROM favorites v LEFT JOIN files f ON f.id=v.file_id AND f.post_id=v.post_id`, func(rows *sql.Rows) error {
		var id, post, role string
		var file *string
		var added, batch int64
		var position *int
		if err := rows.Scan(&id, &post, &file, &added, &batch, &position, &role); err != nil {
			return err
		}
		if batch < 0 || value(position) < 0 || added <= 0 || time.UnixMilli(added).Year() > 9999 ||
			file == nil && id != post || file != nil && (id != *file || !favoriteFile(role)) {
			return invalid("favorites")
		}
		return nil
	})
}

func checkSnapshotRows(ctx context.Context, tx *sql.Tx, query string, check func(*sql.Rows) error) error {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := check(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func validateSnapshotView(scope string, raw []byte, platforms, authors map[string]bool) error {
	switch scope {
	case "home", "media", "favorites", "export:home":
	default:
		if id, ok := strings.CutPrefix(scope, "media:platform:"); ok {
			if !platforms[id] {
				return invalid("scope")
			}
		} else if prefix, id, ok := strings.Cut(scope, "author:"); !ok || !authors[id] || prefix != "" && prefix != "media:" && prefix != "export:" {
			return invalid("scope")
		}
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return invalid("view")
	}
	for _, key := range authorLists {
		if list, ok := fields[key]; ok {
			var ids []string
			if json.Unmarshal(list, &ids) != nil || ids == nil {
				return invalid(key)
			}
			seen := map[string]bool{}
			for _, id := range ids {
				if !authors[id] || seen[id] {
					return invalid(key)
				}
				seen[id] = true
			}
		}
	}
	return nil
}

type profileSlot struct{ author, role string }

// Merge the two ordered scans so that neither a per-article query nor a
// second in-memory copy of all originals is needed. Profiles sort first.
func validateSnapshotPosts(ctx context.Context, tx *sql.Tx, pictures map[profileSlot]string) error {
	files, err := tx.QueryContext(ctx, `SELECT author_id,coalesce(post_id,''),id,name,extension,size,kind,mime,
		coalesce(width,0),coalesce(height,0),coalesce(duration_ms,0),sample_hash,crc32,role,coalesce(position,0),image_position,note_revision,alt
		FROM files ORDER BY post_id,position`)
	if err != nil {
		return err
	}
	defer files.Close()
	var owner, post string
	var f File
	var noteRevision int64
	next := func() error {
		if !files.Next() {
			f = File{}
			post = ""
			return files.Err()
		}
		if err := files.Scan(&owner, &post, &f.ID, &f.Name, &f.Extension, &f.Size, &f.Kind, &f.MIME,
			&f.Width, &f.Height, &f.DurationMS, &f.SampleHash, &f.CRC32, &f.Role, &f.Position, &f.ImagePosition, &noteRevision, &f.Alt); err != nil {
			return err
		}
		if !f.Valid() || noteRevision < 1 || f.Width < 0 || f.Height < 0 || f.DurationMS < 0 || strings.ContainsAny(f.MIME, "\r\n") {
			return invalid("file")
		}
		switch f.Kind {
		case "image", "video", "audio", "attachment":
		default:
			return invalid("fileKind")
		}
		if len(f.SampleHash) != 32 || f.SampleHash != strings.ToLower(f.SampleHash) {
			return invalid("sampleHash")
		}
		if _, err := hex.DecodeString(f.SampleHash); err != nil {
			return invalid("sampleHash")
		}
		_, err := filestore.New(f.Filename())
		return err
	}
	if err := next(); err != nil {
		return err
	}
	for f.ID != "" && post == "" {
		slot := profileSlot{owner, f.Role}
		if pictures[slot] != f.ID || f.Kind != "image" || f.Position != 0 || f.ImagePosition != nil {
			return invalid("profile")
		}
		delete(pictures, slot)
		if err := next(); err != nil {
			return err
		}
	}
	if len(pictures) != 0 {
		return invalid("profile")
	}

	err = checkSnapshotRows(ctx, tx, `SELECT id,author_id,remote_id,title,published_at,archived_at,source_url,coalesce(cover_id,''),
		revision,text_revision,body FROM posts ORDER BY id`, func(rows *sql.Rows) error {
		var id, author, title, cover string
		var remote, source *string
		var published, archived, revision, textRevision int64
		var body []byte
		if err := rows.Scan(&id, &author, &remote, &title, &published, &archived, &source, &cover, &revision, &textRevision, &body); err != nil {
			return err
		}
		if !validSnapshotID(id, "post") || revision < 1 || textRevision < 1 || strings.TrimSpace(title) == "" ||
			remote != nil && *remote == "" || source != nil && !website(*source) {
			return invalid("post")
		}
		for _, ms := range []int64{published, archived} {
			if y := time.UnixMilli(ms).Year(); y < 1 || y > 9999 {
				return invalid("date")
			}
		}
		var saved []File
		for post == id {
			if owner != author {
				return invalid("fileAuthor")
			}
			saved = append(saved, f)
			if err := next(); err != nil {
				return err
			}
		}
		if err := validateSnapshotBody(body, cover, saved); err != nil {
			return fmt.Errorf("snapshot post %s: %w", id, err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if f.ID != "" {
		return invalid("filePost")
	}
	return nil
}

func validateSnapshotBody(body []byte, cover string, saved []File) error {
	edit := Edit{bodyFiles: make(map[string]bool, len(saved))}
	edit.post.explicitCover = cover
	if len(body) > 2<<20 || json.Unmarshal(body, &edit.post.Body) != nil || edit.post.Body == nil {
		return invalid("body")
	}
	originals := make([]filestore.File, len(saved))
	for i, file := range saved {
		edit.bodyFiles[file.ID] = true
		originals[i] = file.File
	}
	if _, err := edit.post.Body.Encode(edit.bodyFiles); err != nil {
		return err
	}
	if err := edit.arrange(originals); err != nil {
		return err
	}
	for i, file := range edit.post.Files {
		s := saved[i]
		if s.ID != file.ID || s.Role != file.Role || s.Position != file.Position || s.Alt != file.Alt ||
			(s.ImagePosition == nil) != (file.ImagePosition == nil) || value(s.ImagePosition) != value(file.ImagePosition) {
			return invalid("files")
		}
	}
	return nil
}

func validateSnapshotNotes(ctx context.Context, tx *sql.Tx) error {
	var previous, kind string
	var duration int64
	var notes []Note
	flush := func() error {
		if len(notes) == 0 {
			return nil
		}
		cleaned, err := cleanNotes(notes, kind, duration)
		if err != nil {
			return err
		}
		if len(cleaned) != len(notes) {
			return invalid("notes")
		}
		notes = nil
		return nil
	}
	err := checkSnapshotRows(ctx, tx, `SELECT n.file_id,n.position,n.data,f.kind,coalesce(f.duration_ms,0),f.post_id IS NOT NULL
		FROM notes n JOIN files f ON f.id=n.file_id ORDER BY n.file_id,n.position`, func(rows *sql.Rows) error {
		var id, fileKind string
		var position int
		var raw []byte
		var ms int64
		var article bool
		if err := rows.Scan(&id, &position, &raw, &fileKind, &ms, &article); err != nil {
			return err
		}
		if previous != id {
			if err := flush(); err != nil {
				return err
			}
			previous, kind, duration = id, fileKind, ms
		}
		var note Note
		if !article || position != len(notes)+1 || json.Unmarshal(raw, &note) != nil {
			return invalid("notes")
		}
		notes = append(notes, note)
		return nil
	})
	if err != nil {
		return err
	}
	return flush()
}
