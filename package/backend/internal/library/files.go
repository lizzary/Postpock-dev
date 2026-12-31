package library

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"

	"postpock/internal/content"
	"postpock/internal/filestore"
	"postpock/internal/store"
)

// File is the public metadata of one immutable original. Text extracted
// from a document is not part of the article response.
type File struct {
	filestore.File
	Role          string  `json:"role"`
	Position      int     `json:"position"`
	ImagePosition *int    `json:"imagePosition"`
	Alt           string  `json:"alt"`
	TextStatus    *string `json:"textStatus"`
	TextReason    *string `json:"textReason"`
}

const fileColumns = `f.id,f.name,f.extension,f.size,f.kind,f.mime,coalesce(f.width,0),coalesce(f.height,0),
 coalesce(f.duration_ms,0),coalesce(f.sample_hash,''),coalesce(f.crc32,0),f.role,coalesce(f.position,0),f.image_position,f.alt,t.status,t.reason`

func (f *File) columns() []any {
	return []any{&f.ID, &f.Name, &f.Extension, &f.Size, &f.Kind, &f.MIME, &f.Width, &f.Height, &f.DurationMS, &f.SampleHash, &f.CRC32, &f.Role, &f.Position, &f.ImagePosition, &f.Alt, &f.TextStatus, &f.TextReason}
}

func postFiles(ctx context.Context, tx *sql.Tx, pk int64) ([]File, error) {
	rows, err := tx.QueryContext(ctx, "SELECT "+fileColumns+` FROM files f LEFT JOIN file_texts t ON f.pk=t.file_id WHERE f.post_id=? ORDER BY f.position`, pk)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	files := []File{}
	for rows.Next() {
		var f File
		if err := rows.Scan(f.columns()...); err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, rows.Err()
}

func (s *Service) OpenFile(ctx context.Context, id string) (*os.File, File, error) {
	var f File
	var author, post string
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, "SELECT "+fileColumns+`,a.id,coalesce(p.id,'') FROM files f JOIN authors a ON f.author_id=a.pk
   LEFT JOIN posts p ON f.post_id=p.pk LEFT JOIN file_texts t ON f.pk=t.file_id WHERE f.id=?`, id).Scan(append(f.columns(), &author, &post)...)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, f, ErrNotFound
	}
	if err != nil {
		return nil, f, err
	}
	filename, err := f.Path(author, post)
	if err != nil {
		return nil, f, err
	}
	src, err := filestore.Open(s.root, filename)
	if errors.Is(err, os.ErrNotExist) {
		err = ErrNotFound
	}
	return src, f, err
}

func (s *Service) Duplicate(ctx context.Context, f filestore.File) (bool, error) {
	var found bool
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM files WHERE sample_hash=? AND size=?)", f.SampleHash, f.Size).Scan(&found)
	})
	return found, err
}

// A slow preview may have finished after its author's deletion cleared
// the cache. In that case there is no owner for the newly encoded file.
func (s *Service) FileExists(ctx context.Context, id string) (bool, error) {
	var exists bool
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM files WHERE id=?)", id).Scan(&exists)
	})
	return exists, err
}

func insertFile(ctx context.Context, tx *sql.Tx, author string, post int64, f File, doc *filestore.Document) error {
	var pk int64
	err := tx.QueryRowContext(ctx, `INSERT INTO files (id,author_id,post_id,name,extension,size,kind,mime,width,height,duration_ms,sample_hash,crc32,role,position,image_position,alt)
 VALUES(?,(SELECT pk FROM authors WHERE id=?),nullif(?,0),?,?,?,?,?,nullif(?,0),nullif(?,0),nullif(?,0),?,?,?,nullif(?,0),?,?) RETURNING pk`,
		f.ID, author, post, f.Name, f.Extension, f.Size, f.Kind, f.MIME, f.Width, f.Height, f.DurationMS, f.SampleHash, f.CRC32, f.Role, f.Position, f.ImagePosition, f.Alt).Scan(&pk)
	if err != nil || post == 0 {
		return err
	}
	text := ""
	if doc != nil {
		status := "ready"
		if doc.Reason != "" {
			status = "failed"
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO file_texts(file_id,text,status,reason) VALUES(?,?,?,nullif(?,''))", pk, doc.Text, status, doc.Reason)
		if err != nil {
			return err
		}
		text = doc.Indexed
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO fts_files(rowid,name,text) VALUES(?,?,?)", pk, f.indexName(), text)
	return err
}

func (f File) indexName() string {
	return content.Normalize(f.Filename() + " " + f.Alt)
}

// arrange gives one original one position, even if an image is both
// the explicit cover and a body image. Only top-level blocks allow files.
func (e *Edit) arrange(added []filestore.File) error {
	p := &e.post
	all := make(map[string]File, len(p.Files)+len(added))
	for _, f := range p.Files {
		all[f.ID] = f
	}
	for _, f := range added {
		if !f.Valid() || all[f.ID].ID != "" {
			return invalid("fileId")
		}
		all[f.ID] = File{File: f}
	}
	images := 0
	ordered := []File{}
	var firstImage, firstVideo, unprobedVideo string
	add := func(f File, role, alt string) {
		f.Role, f.Alt, f.Position, f.ImagePosition = role, alt, len(ordered)+1, nil
		if f.Kind == "image" && role != "linkImage" && role != "videoCover" {
			images++
			f.ImagePosition = new(images)
			firstImage = cmp.Or(firstImage, f.ID)
		} else if f.Kind == "video" {
			// A damaged container can still be recognized as video. Prefer
			// known dimensions, but allow frame extraction without ffprobe.
			if f.Width > 0 && f.Height > 0 {
				firstVideo = cmp.Or(firstVideo, f.ID)
			} else {
				unprobedVideo = cmp.Or(unprobedVideo, f.ID)
			}
		}
		ordered = append(ordered, f)
		delete(all, f.ID)
	}
	for _, b := range p.Body {
		if b.FileID == "" {
			continue
		}
		f, ok := all[b.FileID]
		if !ok {
			return invalid("body")
		}
		role := b.Type
		switch role {
		case "file":
			role = "attachment"
		case "linkCard":
			if f.Kind != "image" {
				return invalid("body")
			}
			role = "linkImage"
		default:
			if f.Kind != role {
				return invalid("body")
			}
		}
		if f.ID == p.explicitCover && f.Kind != "image" {
			return invalid("coverId")
		}
		add(f, role, b.Description)
		if b.PosterID != "" {
			poster, ok := all[b.PosterID]
			if !ok || poster.Kind != "image" {
				return invalid("body")
			}
			add(poster, "videoCover", "")
		}
	}
	if f, ok := all[p.explicitCover]; ok {
		if f.Kind != "image" {
			return invalid("coverId")
		}
		add(f, "cover", "")
	} else if p.explicitCover != "" && !e.bodyFiles[p.explicitCover] {
		return invalid("coverId")
	}
	for _, f := range added {
		if _, unused := all[f.ID]; unused {
			return invalid("fileId")
		}
	}
	for _, f := range all {
		e.removed = append(e.removed, f.File)
	}
	p.Files = ordered
	p.CoverID = optionalText(cmp.Or(p.explicitCover, firstImage, firstVideo, unprobedVideo))
	return nil
}

func (e *Edit) writeFiles(ctx context.Context, tx *sql.Tx) error {
	p := &e.post
	refreshNotes := len(e.removed) > 0
	for _, f := range e.removed {
		if _, err := tx.ExecContext(ctx, "DELETE FROM files WHERE post_id=? AND id=?", p.pk, f.ID); err != nil {
			return err
		}
	}
	for _, f := range p.Files {
		old, exists := e.previous[f.ID]
		if !exists {
			if err := insertFile(ctx, tx, p.AuthorID, p.pk, f, e.Documents[f.ID]); err != nil {
				return err
			}
			continue
		}
		if old.Role == f.Role && old.Alt == f.Alt && old.Position == f.Position && value(old.ImagePosition) == value(f.ImagePosition) {
			continue
		}
		refreshNotes = refreshNotes || old.Position != f.Position
		if old.Role != f.Role && !favoriteFile(f.Role) {
			if err := changeFavoriteRole(ctx, tx, f, p.ID); err != nil {
				return err
			}
		}
		if old.ImagePosition != nil && f.ImagePosition == nil {
			var pk int64
			if err := tx.QueryRowContext(ctx, "SELECT pk FROM files WHERE id=?", f.ID).Scan(&pk); err != nil {
				return err
			}
			if err := store.RemoveImageIndex(ctx, tx, pk); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE files SET role=?,position=?,image_position=?,alt=? WHERE id=?", f.Role, f.Position, f.ImagePosition, f.Alt, f.ID); err != nil {
			return err
		}
		if old.Alt != f.Alt {
			if _, err := tx.ExecContext(ctx, "UPDATE fts_files SET name=? WHERE rowid=(SELECT pk FROM files WHERE id=?)", f.indexName(), f.ID); err != nil {
				return err
			}
		}
	}
	if refreshNotes {
		changed, err := refreshNoteText(ctx, tx, p.pk)
		if err != nil {
			return err
		}
		// A cover-only edit can remove a former body file without changing the body.
		if changed && !e.textChanged {
			return tx.QueryRowContext(ctx, "UPDATE posts SET text_revision=text_revision+1 WHERE pk=? RETURNING text_revision", p.pk).Scan(&p.TextRevision)
		}
	}
	return nil
}

func value(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}

func (s *Service) removeFiles(author, post string, files []filestore.File) {
	if len(files) == 0 {
		return
	}
	s.cleanup.Go(func() {
		for _, f := range files {
			name, err := f.Path(author, post)
			if err == nil {
				err = filestore.Remove(s.root, name, f.ID)
			}
			if err != nil {
				s.logger.Warn("Remove unreferenced file", "fileId", f.ID, "error", err)
			}
		}
	})
}

// Protect pending undos by directory without decoding archived text or vectors.
func (s *Service) MediaReferences(ctx context.Context) (map[string]bool, error) {
	keep := map[string]bool{}
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id FROM files UNION ALL SELECT 'media/'||a.id||'/'||d.post_id FROM deleted_posts d JOIN authors a ON d.author_id=a.pk`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var key string
			if err := rows.Scan(&key); err != nil {
				return err
			}
			keep[key] = true
		}
		return rows.Err()
	})
	return keep, err
}

func (s *Service) Receipts(ctx context.Context) (map[string]bool, error) {
	ids := map[string]bool{}
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT key FROM app_state WHERE key GLOB 'ingest:*'")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var key string
			if err := rows.Scan(&key); err != nil {
				return err
			}
			ids[strings.TrimPrefix(key, "ingest:")] = true
		}
		return rows.Err()
	})
	return ids, err
}

func (s *Service) ForgetReceipt(ctx context.Context, id string) error {
	return s.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM app_state WHERE key=?", "ingest:"+id)
		return err
	})
}
