package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
)

func snapshotURI(filename string) string {
	u := url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(filename)}
	return u.String() + "?mode=ro&immutable=1"
}

// A dedicated connection writes only the new database. The live WAL remains
// readable at a consistent revision while normal writers continue to work.
func (db *DB) BuildSnapshot(ctx context.Context, filename, previous string, fn func(*sql.Tx) error) error {
	u := url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(filename)}
	target, err := sql.Open(driverName, u.String()+"?mode=rw&_foreign_keys=on&_busy_timeout=5000")
	if err != nil {
		return err
	}
	defer target.Close()
	return transact(ctx, target, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "ATTACH DATABASE ? AS live", db.uri+"?mode=ro"); err != nil {
			return fmt.Errorf("attach library: %w", err)
		}
		if previous != "" {
			if _, err := tx.ExecContext(ctx, "ATTACH DATABASE ? AS base", snapshotURI(previous)); err != nil {
				return fmt.Errorf("attach baseline: %w", err)
			}
		}
		return fn(tx)
	})
}

func ReadSnapshot(ctx context.Context, filename string, fn func(*sql.Tx) error) error {
	db, err := sql.Open(driverName, snapshotURI(filename)+"&_query_only=on")
	if err != nil {
		return err
	}
	defer db.Close()
	return transact(ctx, db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "PRAGMA trusted_schema=OFF"); err != nil {
			return err
		}
		return fn(tx)
	})
}

// The attachment belongs to the physical writer connection, not the
// transaction. Discard that connection if cancellation prevents detaching.
func (db *DB) RestoreSnapshot(ctx context.Context, filename string, fn func(*sql.Tx) error) (result error) {
	conn, err := db.writer.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "ATTACH DATABASE ? AS snap", snapshotURI(filename)); err != nil {
		return fmt.Errorf("attach snapshot: %w", err)
	}
	defer func() {
		if _, err := conn.ExecContext(context.WithoutCancel(ctx), "DETACH DATABASE snap"); err != nil {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			result = errors.Join(result, fmt.Errorf("detach snapshot: %w", err))
		}
	}()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = db.authorChanges(ctx, tx, fn); err != nil {
		return err
	}
	return tx.Commit()
}
