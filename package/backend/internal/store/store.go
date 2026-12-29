// Package store owns the SQLite connections for a single PostPock library.
package store

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/mattn/go-sqlite3"
)

const (
	driverName    = "postpock-sqlite3"
	applicationID = 0x50504F4B
)

//go:embed schema.sql
var schema string

var ErrInvalidDatabase = errors.New("invalid PostPock database")

func DiskFull(err error) bool {
	var dbErr sqlite3.Error
	return errors.As(err, &dbErr) && dbErr.Code == sqlite3.ErrFull
}

// Vector tables use different rowid domains. Never mix file and chunk IDs.
var TextVectorTables = [...]string{"vec_qwen3_06b_int8", "vec_qwen3_06b", "vec_qwen3_4b_int8", "vec_qwen3_4b"}
var ImageVectorTables = [...]string{"vec_siglip2_224", "vec_siglip2_base", "vec_siglip2_large"}

// RemoveImageIndex also handles originals that remain attached but change
// role, so the file deletion trigger would never run.
func RemoveImageIndex(ctx context.Context, tx *sql.Tx, file int64) error {
	for _, table := range ImageVectorTables {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE rowid=?", file); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM index_entries WHERE file_id=?", file)
	return err
}

func init() {
	sql.Register(driverName, &sqlite3.SQLiteDriver{ConnectHook: func(c *sqlite3.SQLiteConn) error {
		// Avoid a Windows file read for every page during short-word scans.
		// This is a mapping ceiling, not a per-connection cache allocation.
		if _, err := c.Exec("PRAGMA mmap_size=1073741824", nil); err != nil {
			return fmt.Errorf("configure SQLite memory mapping: %w", err)
		}
		return c.RegisterFunc("local_date", func(ms int64) string {
			return time.UnixMilli(ms).In(time.Local).Format(time.DateOnly)
		}, false)
	}})
}

type DB struct {
	uri    string
	reader *sql.DB
	writer *sql.DB
}

// Open initializes only files it has created exclusively.
func Open(ctx context.Context, path string, parallelism int) (*DB, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil && !errors.Is(err, os.ErrExist) {
		return nil, fmt.Errorf("create database: %w", err)
	}
	fresh := err == nil
	if fresh {
		if err := file.Close(); err != nil {
			return nil, fmt.Errorf("close new database file: %w", err)
		}
	}

	// Escape the full Windows path so %, # and non-ASCII names survive
	// SQLite's URI parser unchanged.
	uri := url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(path)}
	dsn := uri.String() + "?_busy_timeout=5000&_foreign_keys=on"
	db := &DB{uri: uri.String()}
	if err := db.open(ctx, dsn, fresh, max(4, parallelism)); err != nil {
		_ = db.Close()
		if fresh {
			_ = os.Remove(path)
		}
		return nil, fmt.Errorf("open database %q: %w", path, err)
	}
	return db, nil
}

func (db *DB) open(ctx context.Context, dsn string, fresh bool, readers int) error {
	var err error
	db.reader, err = sql.Open(driverName, dsn+"&mode=ro&_query_only=on")
	if err != nil {
		return err
	}
	db.reader.SetMaxOpenConns(readers)
	db.reader.SetMaxIdleConns(readers)

	// Read the identity before opening a writable connection or changing
	// the journal mode of a file selected by the user.
	if !fresh {
		if err := db.checkApplicationID(ctx); err != nil {
			return err
		}
	}
	db.writer, err = sql.Open(driverName, dsn+"&mode=rw&_txlock=immediate")
	if err != nil {
		return err
	}
	db.writer.SetMaxOpenConns(1)
	var mode string
	if err := db.writer.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
		return fmt.Errorf("enable WAL: %w", err)
	}
	if mode != "wal" {
		return fmt.Errorf("SQLite refused WAL, journal mode is %s", mode)
	}
	if fresh {
		if err := db.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, schema)
			return err
		}); err != nil {
			return fmt.Errorf("initialize schema: %w", err)
		}
		return db.checkApplicationID(ctx)
	}
	return nil
}

func (db *DB) checkApplicationID(ctx context.Context) error {
	var app int
	err := db.reader.QueryRowContext(ctx, "PRAGMA application_id").Scan(&app)
	if err != nil {
		var sqliteErr sqlite3.Error
		if errors.As(err, &sqliteErr) && sqliteErr.Code == sqlite3.ErrNotADB {
			return fmt.Errorf("%w: not a SQLite file", ErrInvalidDatabase)
		}
		return fmt.Errorf("read database application ID: %w", err)
	}
	if app != applicationID {
		return fmt.Errorf("%w: missing PostPock application ID", ErrInvalidDatabase)
	}
	return nil
}

func (db *DB) Read(ctx context.Context, fn func(*sql.Tx) error) error {
	return transact(ctx, db.reader, fn)
}

func (db *DB) Write(ctx context.Context, fn func(*sql.Tx) error) error {
	return transact(ctx, db.writer, fn)
}

func transact(ctx context.Context, pool *sql.DB, fn func(*sql.Tx) error) error {
	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

func (db *DB) Close() error {
	var err error
	if db.reader != nil {
		err = db.reader.Close()
	}
	if db.writer != nil {
		err = errors.Join(err, db.writer.Close())
	}
	return err
}
