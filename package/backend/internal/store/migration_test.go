package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/mattn/go-sqlite3"

	"postpock"
)

func TestMigrationPlan(t *testing.T) {
	m := databaseMigration
	m.Minimum = "1.10.0"
	files := fstest.MapFS{}
	for _, v := range []string{"1.2.0", "1.9.0", "1.10.0-rc.2", "1.10.0-rc.10", "1.10.0", "1.11.0"} {
		files["migration/v"+v+".sql"] = &fstest.MapFile{}
	}
	m.Scripts = files
	steps, err := m.plan("1.2.0", "1.11.0")
	if err != nil || !slices.Equal(steps, []string{"v1.9.0", "v1.10.0-rc.2", "v1.10.0-rc.10", "v1.10.0"}) {
		t.Fatalf("steps: %v, %v", steps, err)
	}
	delete(files, "migration/v1.10.0.sql")
	if _, err := m.plan("1.2.0", "1.10.0"); err == nil {
		t.Fatal("selected a future migration")
	}
	for _, name := range []string{"1.2.0.sql", "v1.2.sql", "v1.2.0-extra.sql.bak", "v1.02.0.sql", "v1.2.0+build.sql"} {
		files["migration/"+name] = &fstest.MapFile{}
		if _, err := m.plan("1.2.0", "1.11.0"); err == nil {
			t.Errorf("accepted %s", name)
		}
		delete(files, "migration/"+name)
	}
}

func TestDatabaseVersion(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "postpock.db")
	db := openTestDB(t, path)
	var v string
	if err := db.reader.QueryRow(databaseMigration.ReadVersion).Scan(&v); err != nil || v != postpock.Version() {
		t.Fatalf("new database version %q: %v", v, err)
	}
	if _, err := db.writer.Exec("UPDATE app_state SET value='0.0.0' WHERE key='database.version'"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if minDatabaseVersion == "" {
		db = openTestDB(t, path)
		if err := db.reader.QueryRow(databaseMigration.ReadVersion).Scan(&v); err != nil || v != "0.0.0" {
			t.Fatalf("unexpected version rewrite %q: %v", v, err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct{ sql, reason, kind, found string }{
		{"UPDATE app_state SET value='999.0.0' WHERE key='database.version'; DELETE FROM app_state WHERE key='database.id'", "please update PostPock", versionNewer, "999.0.0"},
		{"UPDATE app_state SET value='bad' WHERE key='database.version'", "invalid database version", versionUnknown, ""},
		{"DELETE FROM app_state WHERE key='database.version'", "read database version", versionUnknown, ""},
	} {
		writer, err := sql.Open(driverName, fileURI(path)+"?mode=rw")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Exec(tt.sql); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Identity(ctx, path); !errors.Is(err, ErrDatabaseVersion) {
			t.Fatalf("identity: %v", err)
		}
		if db, err := Open(ctx, path, 4); db != nil || !errors.Is(err, ErrDatabaseVersion) || !strings.Contains(err.Error(), tt.reason) {
			t.Fatalf("expected %s: %v", tt.reason, err)
		} else if v := VersionOf(err); v == nil || v.Reason != tt.kind || v.Found != tt.found {
			t.Fatalf("expected %s %q: %+v", tt.kind, tt.found, v)
		}
		if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
			t.Fatalf("modified rejected database: %v", err)
		}
	}
}

func trialMigration(last string) Migration {
	m := databaseMigration
	m.Minimum = "0.0.1-rc.10"
	m.Scripts = fstest.MapFS{
		"migration/v0.0.0.sql":       {Data: []byte("INVALID already applied")},
		"migration/v0.0.1-rc.2.sql":  {Data: []byte("ALTER TABLE settings ADD COLUMN extra TEXT; INSERT INTO settings(key,value) VALUES('first','yes')")},
		"migration/v0.0.1-rc.10.sql": {Data: []byte(last)},
		"migration/v0.0.1.sql":       {Data: []byte("INVALID beyond minimum")},
	}
	return m
}

func TestDatabaseMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "迁移 % #.db")
	db := openTestDB(t, path)
	// Leave committed pages in the WAL and exercise more than one backup step.
	if _, err := db.writer.Exec(`PRAGMA wal_autocheckpoint=0;
        UPDATE app_state SET value='0.0.0' WHERE key='database.version';
        INSERT INTO settings VALUES('large',zeroblob(5000000));
        INSERT INTO authors(id,platform_id,name) VALUES('author',1,'kept');`); err != nil {
		t.Fatal(err)
	}
	m := trialMigration(`UPDATE settings SET extra=(SELECT value FROM app_state WHERE key='database.version') WHERE key='first'`)
	migrated, err := openDatabase(t.Context(), path, 4, m)
	if err != nil {
		t.Fatal(err)
	}
	defer migrated.Close()
	if err := migrated.Check(t.Context()); err != nil || migrated.ID != db.ID {
		t.Fatalf("identity %s: %v", migrated.ID, err)
	}
	var version, previous, name string
	var n int
	if err := migrated.reader.QueryRow(`SELECT (SELECT value FROM app_state WHERE key='database.version'),
        (SELECT extra FROM settings WHERE key='first'),(SELECT name FROM authors WHERE id='author'),
        (SELECT length(value) FROM settings WHERE key='large')`).Scan(&version, &previous, &name, &n); err != nil || version != m.Minimum || previous != "0.0.1-rc.2" || name != "kept" || n != 5000000 {
		t.Fatalf("migration result %s %s %s %d: %v", version, previous, name, n, err)
	}
	if err := errors.Join(db.Close(), migrated.Close()); err != nil {
		t.Fatal(err)
	}
	reopened, err := openDatabase(t.Context(), path, 4, m)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if err := reopened.reader.QueryRow(m.ReadVersion).Scan(&version); err != nil || version != m.Minimum {
		t.Fatalf("reopen %q: %v", version, err)
	}
}

func TestDatabaseMigrationFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "postpock.db")
	db := openTestDB(t, path)
	if _, err := db.writer.Exec("UPDATE app_state SET value='0.0.0' WHERE key='database.version'"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ script, reason string }{
		{"", "no migration path"},
		{"  ", "empty migration script"},
		{"INSERT INTO missing VALUES(1)", "v0.0.1-rc.10.sql"},
		{"DELETE FROM app_state WHERE key='database.version'", "version marker"},
		{"CREATE TRIGGER wrong_version AFTER UPDATE ON app_state BEGIN UPDATE app_state SET value='0.0.0' WHERE key='database.version'; END", "got version"},
		{"UPDATE app_state SET value='bad' WHERE key='database.id'", "identity"},
		{"PRAGMA application_id=0", "application ID"},
		{"DROP TABLE activity_days", "missing"},
	} {
		m := trialMigration(tt.script)
		if tt.script == "" {
			m.Scripts = fstest.MapFS{"migration/README.md": {}}
		}
		_, err := openDatabase(t.Context(), path, 4, m)
		if !errors.Is(err, ErrDatabaseVersion) || !strings.Contains(err.Error(), tt.reason) {
			t.Fatalf("expected %s: %v", tt.reason, err)
		} else if v := VersionOf(err); v == nil || v.Reason != versionMigration || v.Found != "0.0.0" {
			t.Fatalf("failed migration described as %+v", v)
		}
		if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
			t.Fatalf("modified original: %v", err)
		}
		if matches, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".postpock-migration-*")); err != nil || len(matches) > 0 {
			t.Fatalf("trial files: %v %v", matches, err)
		}
	}
}

// A full disk is the one failure a user can put right without another program.
func TestMigrationWithoutSpace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "postpock.db")
	db := openTestDB(t, path)
	if _, err := db.writer.Exec("UPDATE app_state SET value='0.0.0' WHERE key='database.version'"); err != nil {
		t.Fatal(err)
	}
	m := trialMigration("SELECT 1")
	err := m.Apply(t.Context(), path, "0.0.0", func(*sql.Tx) error { return sqlite3.Error{Code: sqlite3.ErrFull} })
	if v := VersionOf(err); !errors.Is(err, ErrDatabaseVersion) || v == nil || v.Reason != versionSpace || v.Found != "0.0.0" {
		t.Fatalf("%+v: %v", v, err)
	}
	if err := db.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestCancelledMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "postpock.db")
	db := openTestDB(t, path)
	if _, err := db.writer.Exec("UPDATE app_state SET value='0.0.0' WHERE key='database.version'"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m := trialMigration("SELECT 1")
	err := m.Apply(ctx, path, "0.0.0", func(*sql.Tx) error { cancel(); return ctx.Err() })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	var version string
	if err := db.reader.QueryRow(m.ReadVersion).Scan(&version); err != nil || version != "0.0.0" {
		t.Fatalf("cancelled migration: %s, %v", version, err)
	}
}
