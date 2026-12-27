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
	schemaVersion = 1
)

//go:embed schema.sql
var schema string

var ErrVersion = errors.New("incompatible PostPock database")

// Vector tables use different rowid domains. Never mix file and chunk IDs.
var TextVectorTables = [...]string{"vec_qwen3_06b_int8", "vec_qwen3_06b", "vec_qwen3_4b_int8", "vec_qwen3_4b"}
var ImageVectorTables = [...]string{"vec_siglip2_224", "vec_siglip2_base", "vec_siglip2_large"}

func init() {
	sql.Register(driverName, &sqlite3.SQLiteDriver{ConnectHook: func(c *sqlite3.SQLiteConn) error {
		return c.RegisterFunc("local_date", func(ms int64) string {
			return time.UnixMilli(ms).In(time.Local).Format(time.DateOnly)
		}, false)
	}})
}

type DB struct {
	reader *sql.DB
	writer *sql.DB
}

// Open initializes only files it has created exclusively. An existing empty,
// foreign or incompatible database must never be reinitialized.
func Open(ctx context.Context, path string) (*DB, error) {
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
	db := new(DB)
	if err := db.open(ctx, dsn, fresh); err != nil {
		_ = db.Close()
		if fresh {
			_ = os.Remove(path)
		}
		return nil, fmt.Errorf("open database %q: %w", path, err)
	}
	return db, nil
}

func (db *DB) open(ctx context.Context, dsn string, fresh bool) error {
	var err error
	db.reader, err = sql.Open(driverName, dsn+"&mode=ro&_query_only=on")
	if err != nil {
		return err
	}
	db.reader.SetMaxOpenConns(64)
	db.reader.SetMaxIdleConns(8)

	// Read the identity before opening a writable connection or changing
	// the journal mode of a file selected by the user.
	if !fresh {
		if err := db.checkVersion(ctx); err != nil {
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
		return db.checkVersion(ctx)
	}
	return nil
}

func (db *DB) checkVersion(ctx context.Context) error {
	var app, version int
	err := db.reader.QueryRowContext(ctx,
		"SELECT application_id, user_version FROM pragma_application_id, pragma_user_version").Scan(&app, &version)
	if err != nil {
		var sqliteErr sqlite3.Error
		if errors.As(err, &sqliteErr) && sqliteErr.Code == sqlite3.ErrNotADB {
			return fmt.Errorf("%w: not a SQLite file", ErrVersion)
		}
		return fmt.Errorf("read database version: %w", err)
	}
	if app != applicationID {
		return fmt.Errorf("%w: missing PostPock application ID", ErrVersion)
	}
	if version != schemaVersion {
		return fmt.Errorf("%w: schema version %d, expected %d", ErrVersion, version, schemaVersion)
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
