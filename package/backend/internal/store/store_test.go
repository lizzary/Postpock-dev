package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func openTestDB(t *testing.T, path string) *DB {
	t.Helper()
	db, err := Open(t.Context(), path, 4)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func TestRejectExistingDatabase(t *testing.T) {
	ctx := t.Context()
	for _, name := range []string{"empty", "foreign", "otherApplication"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "postpock.db")
			switch name {
			case "otherApplication":
				db := openTestDB(t, path)
				if err := db.Write(ctx, func(tx *sql.Tx) error {
					_, err := tx.Exec("PRAGMA application_id=1234")
					return err
				}); err != nil {
					t.Fatal(err)
				}
				if err := db.Close(); err != nil {
					t.Fatal(err)
				}
			default:
				var data []byte
				if name == "foreign" {
					data = bytes.Repeat([]byte("unrelated file "), 10)
				}
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			db, err := Open(ctx, path, 4)
			if db != nil {
				_ = db.Close()
			}
			if !errors.Is(err, ErrInvalidDatabase) {
				t.Fatalf("expected invalid database, got %v", err)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("rejected file modified: %v", err)
			}
		})
	}
}

func TestTransactionRules(t *testing.T) {
	db := openTestDB(t, filepath.Join(t.TempDir(), "postpock.db"))
	ctx := t.Context()
	stop := errors.New("abort transaction")
	if err := db.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO app_state VALUES('key','value')"); err != nil {
			return err
		}
		return stop
	}); !errors.Is(err, stop) {
		t.Fatalf("rollback: %v", err)
	}
	if err := db.Read(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO app_state VALUES('x','y')"); err == nil {
			return errors.New("read transaction accepted a write")
		}
		var n int
		if err := tx.QueryRow("SELECT count(*) FROM app_state WHERE key IN ('key','x')").Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return fmt.Errorf("rollback left %d rows", n)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestWALWithFiftyReaders(t *testing.T) {
	db := openTestDB(t, filepath.Join(t.TempDir(), "postpock.db"))
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	now := time.Now()
	checkConn := func(tx *sql.Tx) error {
		var date, mode string
		var foreignKeys, wait int
		err := tx.QueryRowContext(ctx, `SELECT local_date(?),journal_mode,foreign_keys,timeout
			FROM pragma_journal_mode,pragma_foreign_keys,pragma_busy_timeout`, now.UnixMilli()).Scan(&date, &mode, &foreignKeys, &wait)
		if err != nil {
			return err
		}
		if date != now.Format(time.DateOnly) || mode != "wal" || foreignKeys != 1 || wait != 5000 {
			return fmt.Errorf("unexpected settings %s %s %d %d", date, mode, foreignKeys, wait)
		}
		return nil
	}
	if err := db.Write(ctx, checkConn); err != nil {
		t.Fatal(err)
	}
	checkSnapshot := func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM app_state WHERE key='key'").Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return errors.New("reader saw changes outside its snapshot")
		}
		return nil
	}
	const readers = 50
	// This stress case holds 50 simultaneous snapshots behind a barrier.
	// Use a larger pool than the application's bounded queue.
	db.reader.SetMaxOpenConns(readers)
	start := make(chan struct{})
	ready := make(chan struct{}, readers)
	committed := make(chan struct{})
	done := make(chan error, readers)
	for range readers {
		go func() {
			select {
			case <-start:
			case <-ctx.Done():
				done <- ctx.Err()
				return
			}
			done <- db.Read(ctx, func(tx *sql.Tx) error {
				err := errors.Join(checkConn(tx), checkSnapshot(tx))
				ready <- struct{}{}
				<-committed
				return errors.Join(err, checkSnapshot(tx))
			})
		}()
	}
	// Force all readers to hold distinct snapshots across repeated commits.
	err := db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO app_state VALUES('key','uncommitted')")
		close(start)
		for range readers {
			select {
			case <-ready:
			case readErr := <-done: // failed before starting the transaction
				done <- readErr
				return readErr
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return err
	})
	if err != nil {
		cancel()
	}
	for i := 0; err == nil && i < 20; i++ {
		err = db.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE app_state SET value=? WHERE key='key'", i)
			return err
		})
	}
	close(committed)
	for range readers {
		err = errors.Join(err, <-done)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestSchemaAndIndexes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "文章库 #1 %3F.db")
	db := openTestDB(t, path)
	ctx := t.Context()
	if err := db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`
			INSERT INTO authors(id,platform_id,name) VALUES('author',1,'Name');
			INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language)
				VALUES('post',1,'Title','title',1,2,'[]','en');
			INSERT INTO files(id,author_id,post_id,size) VALUES('file',1,1,5);
			INSERT INTO image_sources(file_id) VALUES(1);
			INSERT INTO text_chunks(post_id,field,position,text,hash) VALUES(1,1,0,'Text','hash');
			INSERT INTO fts_posts(rowid,title,body) VALUES(1,'title','正文测试内容');
			INSERT INTO fts_files(rowid,name,text,notes) VALUES(1,'file','文档测试内容','');`)
		if err != nil {
			return err
		}
		for _, table := range append(TextVectorTables[:], ImageVectorTables[:]...) {
			if _, err := tx.Exec("INSERT INTO " + table + `(rowid,vector,author_id,field)
				VALUES(1,vec1_from_json('[0,10,0,0]'),1,1)`); err != nil {
				return fmt.Errorf("insert %s: %w", table, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db = openTestDB(t, path)
	if err := db.Read(ctx, func(tx *sql.Tx) error {
		var fts, pages int
		if err := tx.QueryRow(`SELECT
			(SELECT count(*) FROM fts_posts WHERE fts_posts MATCH '测试内') +
			(SELECT count(*) FROM fts_files WHERE fts_files MATCH '测试内'),
			(SELECT count(*) FROM dbstat WHERE name = 'posts')`).Scan(&fts, &pages); err != nil {
			return err
		}
		if fts != 2 || pages < 1 {
			return fmt.Errorf("FTS hits = %d, dbstat pages = %d", fts, pages)
		}
		for _, table := range append(TextVectorTables[:], ImageVectorTables[:]...) {
			var rowID int
			var distance float64
			err := tx.QueryRow("SELECT rowid,distance FROM "+table+`(vec1_from_json('[0,1,0,0]'), '{"K":1}')
				WHERE author_id=1 AND field=1`).Scan(&rowID, &distance)
			if err != nil {
				return fmt.Errorf("query %s: %w", table, err)
			}
			if rowID != 1 || distance > 1e-6 {
				return fmt.Errorf("%s rowid=%d, cosine distance=%f", table, rowID, distance)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("DELETE FROM authors")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Read(ctx, func(tx *sql.Tx) error {
		tables := []string{"posts", "files", "text_chunks", "image_sources", "fts_posts", "fts_files"}
		tables = append(tables, TextVectorTables[:]...)
		tables = append(tables, ImageVectorTables[:]...)
		for _, table := range tables {
			var n int
			if err := tx.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				return fmt.Errorf("%s still has %d rows", table, n)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
