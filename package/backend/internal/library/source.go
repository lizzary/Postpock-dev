package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"postpock/internal/connector"
	"postpock/internal/content"
	"postpock/internal/filestore"
)

var ErrKeepLocal = errors.New("local changes require explicit consent")

// IgnoredPostKeySQL identifies a checklist item (alias i) within this library.
const IgnoredPostKeySQL = `'ignored:'||i.author_id||':'||i.remote_id`

// Ignore preferences follow the author/platform pair. An unfinished date
// range belongs to a specific checklist and is discarded along with it.
func pruneSyncState(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM app_state
		WHERE (key GLOB 'ignored:*' AND value NOT IN (SELECT pk||':'||platform_id FROM authors))
		OR (key GLOB 'checkGap:*' AND key NOT IN (SELECT 'checkGap:'||author_id FROM checklists))`)
	return err
}

type Source struct {
	Platform, Hash string
	ParserVersion  int
	Post           connector.Post
	Keys           []connector.Key
	Files          map[string]connector.File // indexed by local ID
	Overwrite      bool
	fingerprint    string
}

func editedMillis(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UnixMilli()
}

// PrepareRemote goes through the same validation, file ordering, notes and FTS
// maintenance as an editor save. Only an import can set the original.
func (s *Service) PrepareRemote(ctx context.Context, id, author string, in PostPatch, added []filestore.File, source Source) (*Edit, error) {
	edit, err := s.preparePost(ctx, id, author, in, added, &source)
	if err != nil {
		return nil, err
	}
	p := &edit.post
	for _, f := range p.Files {
		if f.Role == "attachment" && f.Name != source.Files[f.ID].Name {
			edit.textChanged = true
		}
	}
	source.fingerprint = content.Original{Title: p.Title, Subtitle: p.Subtitle, PublishedAt: p.PublishedAt.UnixMilli(), CoverID: p.explicitCover, Body: p.bodyJSON}.Fingerprint()
	p.LocalModified, p.EditedAt = false, nil
	edit.source = &source
	return edit, nil
}

// The checklist, article identity and overwrite decision must still be valid
// after waiting in the queue, downloading files, and preparing the edit.
func (e *Edit) checkSource(ctx context.Context, tx *sql.Tx) error {
	s, p := e.source, &e.post
	var current int64
	var modified bool
	var reason string
	err := tx.QueryRowContext(ctx, `SELECT coalesce(p.pk,0),coalesce(p.local_modified,0),coalesce(i.reason,'')
 FROM authors a JOIN platforms pl ON a.platform_id=pl.pk
 JOIN checklist_items i ON i.author_id=a.pk
 LEFT JOIN posts p ON p.author_id=a.pk AND p.remote_id=i.remote_id
 WHERE a.id=? AND pl.id=? AND i.remote_id=?
 AND NOT EXISTS (SELECT 1 FROM app_state WHERE key=`+IgnoredPostKeySQL+`)`, p.AuthorID, s.Platform, s.Post.ID).Scan(&current, &modified, &reason)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if current != p.pk {
		return ErrConflict
	}
	if modified && !s.Overwrite {
		return ErrKeepLocal
	}
	switch reason {
	case "gone":
		return connector.ErrGone
	case "noAccess":
		return connector.ErrNoAccess
	}
	return nil
}

func (e *Edit) writeSource(ctx context.Context, tx *sql.Tx) error {
	s, p := e.source, &e.post
	m := s.Post
	var updated *int64
	if !m.UpdatedAt.IsZero() {
		updated = new(m.UpdatedAt.UnixMilli())
	}
	_, err := tx.ExecContext(ctx, `UPDATE posts SET remote_id=?,source_url=?,source_hash=?,fingerprint=?,source_updated_at=?,parser_version=? WHERE pk=?`,
		m.ID, m.URL, s.Hash, s.fingerprint, updated, s.ParserVersion, p.pk)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM post_keys WHERE post_id=?", p.pk); err != nil {
		return err
	}
	for _, k := range s.Keys {
		labels, err := json.Marshal(map[string]map[string]string{"key": k.Labels, "value": k.ValueLabels})
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO post_keys(post_id,kind,key,value,labels) VALUES(?,?,?,?,?)", p.pk, k.Kind, k.ID, k.Value, string(labels)); err != nil {
			return err
		}
	}
	for _, f := range p.Files {
		ref := s.Files[f.ID]
		if ref.SourceID == "" {
			return invalid("fileId")
		}
		if _, err = tx.ExecContext(ctx, "UPDATE files SET source_id=?,name=? WHERE post_id=? AND id=?", ref.SourceID, ref.Name, p.pk, f.ID); err != nil {
			return err
		}
		if f.Name != ref.Name {
			// Document embeddings include the filename. Originals are immutable,
			// so revision zero only marks a renamed document for reindexing.
			if _, err = tx.ExecContext(ctx, "UPDATE index_entries SET text_revision=0 WHERE file_id IN (SELECT f.pk FROM files f JOIN file_texts d ON d.file_id=f.pk WHERE f.id=?)", f.ID); err != nil {
				return err
			}
			f.Name = ref.Name
			if _, err = tx.ExecContext(ctx, "UPDATE fts_files SET name=? WHERE rowid=(SELECT pk FROM files WHERE id=?)", f.indexName(), f.ID); err != nil {
				return err
			}
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE checklist_items SET status='synced',reason=NULL,title=?,published_at=?,source_url=?,plan=NULLIF(?,''),source_updated_at=?
 WHERE author_id=(SELECT author_id FROM posts WHERE pk=?) AND remote_id=?`, p.Title, p.PublishedAt.UnixMilli(), m.URL, m.Plan, updated, p.pk, m.ID)
	return err
}

// FillProfile runs in the first checklist transaction. A concurrent edit
// invalidates the prepared pictures, so no unused files can be committed.
func FillProfile(ctx context.Context, tx *sql.Tx, id string, revision int64, profile connector.Profile, pictures map[string]filestore.File) error {
	var edited string
	err := tx.QueryRowContext(ctx, "SELECT edited FROM authors WHERE id=? AND revision=? AND (remote_id IS NULL OR remote_id=?)", id, revision, profile.ID).Scan(&edited)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	var fields []string
	if err = json.Unmarshal([]byte(edited), &fields); err != nil {
		return err
	}
	var bio, website *string
	if !slices.Contains(fields, "bio") {
		bio = &profile.Bio
	}
	if !slices.Contains(fields, "url") {
		website = &profile.URL
	}
	for role, f := range pictures {
		if f.Kind != "image" || slices.Contains(fields, role) {
			return ErrConflict
		}
		if err := insertFile(ctx, tx, id, 0, File{File: f, Role: role}, nil); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE authors SET remote_id=?,bio=coalesce(?,bio),url=coalesce(?,url),
 avatar=coalesce(nullif(?,''),avatar),header=coalesce(nullif(?,''),header),revision=revision+1 WHERE id=?`, profile.ID, bio, website, pictures["avatar"].ID, pictures["header"].ID, id)
	return err
}
