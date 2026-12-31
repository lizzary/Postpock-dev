package stats

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"

	"postpock/internal/filestore"
)

type Disk struct {
	Files     int64 `json:"files"`
	Snapshots int64 `json:"snapshots"`
	Index     int64 `json:"index"`
	Posts     int64 `json:"posts"`
	Other     int64 `json:"other"`
	Total     int64 `json:"total"`
}

// Two directories and even two drive letters can share one free-space pool.
func volume(path string) string {
	p, err := windows.UTF16PtrFromString(path)
	var root [32768]uint16
	var name [64]uint16
	if err == nil && windows.GetVolumePathName(p, &root[0], uint32(len(root))) == nil &&
		windows.GetVolumeNameForVolumeMountPoint(&root[0], &name[0], uint32(len(name))) == nil {
		return windows.UTF16ToString(name[:])
	}
	return strings.ToUpper(filepath.VolumeName(path))
}

// dbstat reads every page in each B-tree. Include secondary indexes by their
// owner table, including the shadow tables behind FTS5 and vec1.
func (s *Service) indexSize(ctx context.Context, tx *sql.Tx) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if !s.measuredAt.IsZero() && now.Sub(s.measuredAt) < 10*time.Minute {
		return s.indexBytes, nil
	}
	var n int64
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(sum(d.pgsize),0)
		FROM dbstat d JOIN sqlite_schema s ON s.name=d.name
		WHERE d.aggregate=1 AND (s.tbl_name GLOB 'fts_*' OR s.tbl_name GLOB 'vec_*'
			OR s.tbl_name IN ('text_chunks','image_sources','index_entries','file_texts'))`).Scan(&n); err != nil {
		return 0, err
	}
	s.indexBytes, s.measuredAt = n, now
	return n, nil
}

func originals(ctx context.Context, tx *sql.Tx) (map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT f.id,f.extension,a.id,coalesce(p.id,'') FROM files f
		JOIN authors a ON f.author_id=a.pk LEFT JOIN posts p ON f.post_id=p.pk`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	live := map[string]bool{}
	for rows.Next() {
		var f filestore.File
		var author, post string
		if err := rows.Scan(&f.ID, &f.Extension, &author, &post); err != nil {
			return nil, err
		}
		path, err := f.Path(author, post)
		if err != nil {
			return nil, err
		}
		live[path] = true
	}
	return live, rows.Err()
}

// DirectorySize is the terminal's total, without joining individual files
// against SQLite. It opens an independent handle for the duration of the walk.
func DirectorySize(ctx context.Context, path string) (int64, error) {
	root, err := os.OpenRoot(path)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	var disk Disk
	err = disk.measure(ctx, root, nil)
	return disk.Total, err
}

// Files awaiting undo remain under media/. Count only actual live originals,
// so those files and abandoned temporary copies are charged to Other.
func (d *Disk) measure(ctx context.Context, root *os.Root, live map[string]bool) error {
	var database int64
	err := fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if live != nil && name == "history" && entry.IsDir() {
			return fs.SkipDir
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		// Windows directory entries can report stale sizes until an open
		// writer closes the file, especially for the SQLite WAL.
		dbFile := name == "postpock.db" || name == "postpock.db-wal" || name == "postpock.db-shm"
		var info fs.FileInfo
		if dbFile || strings.HasPrefix(name, "temp/") {
			info, err = root.Lstat(name)
		} else {
			info, err = entry.Info()
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		switch {
		case dbFile:
			database += info.Size()
		case live[name]:
			d.Files += info.Size()
		default:
			d.Other += info.Size()
		}
		return nil
	})
	if err != nil {
		return err
	}
	// The cached page count can outlive a checkpoint or file shrink.
	d.Index = min(d.Index, database)
	d.Posts = database - d.Index
	d.Total = database + d.Snapshots + d.Files + d.Other
	return nil
}
