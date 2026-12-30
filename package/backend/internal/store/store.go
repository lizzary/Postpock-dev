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
	"sync/atomic"
	"time"

	"github.com/mattn/go-sqlite3"
	"github.com/oklog/ulid/v2"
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
	path     string
	identity os.FileInfo
	closed   atomic.Bool
	ID       string
	Primary  atomic.Pointer[DB] // non-nil only while attached to another primary
	uri      string
	reader   *sql.DB
	writer   *sql.DB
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
	db := &DB{uri: uri.String(), path: path}
	db.identity, err = os.Stat(path)
	if err != nil {
		return nil, err
	}
	if err := db.open(ctx, dsn, fresh, max(4, parallelism)); err != nil {
		_ = db.Close()
		if fresh {
			_ = os.Remove(path)
		}
		return nil, fmt.Errorf("open database %q: %w", path, err)
	}
	if err := db.identify(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("read library identity: %w", err), db.Close())
	}
	return db, nil
}

// Identity reads the ID of a library without opening it for use. Files from
// before the ID was introduced get one when they are opened, and have "" here.
func Identity(ctx context.Context, path string) (string, error) {
	if _, err := os.Stat(path); err != nil {
		return "", err
	}
	uri := url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(path)}
	reader, err := sql.Open(driverName, uri.String()+"?_busy_timeout=5000&mode=ro&_query_only=on")
	if err != nil {
		return "", err
	}
	db := &DB{reader: reader}
	defer db.Close()
	if err := db.checkApplicationID(ctx); err != nil {
		return "", err
	}
	var id string
	err = reader.QueryRowContext(ctx, "SELECT coalesce((SELECT value FROM app_state WHERE key='database.id'),'')").Scan(&id)
	return id, err
}

// A live SQLite handle can still serve cached pages after its disk has
// gone away. Check that the path still names the file we opened.
func (db *DB) Available() bool {
	if db.closed.Load() {
		return false
	}
	info, err := os.Stat(db.path)
	return err == nil && os.SameFile(info, db.identity)
}

func (db *DB) Check(ctx context.Context) error {
	if !db.Available() {
		return os.ErrNotExist
	}
	var id string
	if err := db.reader.QueryRowContext(ctx, "SELECT value FROM app_state WHERE key='database.id'").Scan(&id); err != nil {
		return err
	}
	if id != db.ID {
		return ErrInvalidDatabase
	}
	return nil
}

// Use a persistent identity: a detached disk may later have a different
// drive letter. Snapshot restores deliberately leave app_state identity alone.
func (db *DB) identify(ctx context.Context) error {
	return db.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO app_state(key,value) VALUES('database.id',?) ON CONFLICT DO NOTHING`, "db_"+ulid.Make().String()); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, "SELECT value FROM app_state WHERE key='database.id'").Scan(&db.ID); err != nil {
			return err
		}
		if len(db.ID) != 29 || db.ID[:3] != "db_" {
			return ErrInvalidDatabase
		}
		if _, err := ulid.ParseStrict(db.ID[3:]); err != nil {
			return ErrInvalidDatabase
		}
		_, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS library_refs (
            kind TEXT NOT NULL, scope TEXT NOT NULL, database_id TEXT NOT NULL, object_id TEXT NOT NULL,
            value TEXT NOT NULL DEFAULT '', position INTEGER NOT NULL DEFAULT 0,
            PRIMARY KEY(kind, scope, database_id, object_id)
        ) WITHOUT ROWID`)
		return err
	})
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
	db.closed.Store(true)
	var err error
	if db.reader != nil {
		err = db.reader.Close()
	}
	if db.writer != nil {
		err = errors.Join(err, db.writer.Close())
	}
	return err
}
