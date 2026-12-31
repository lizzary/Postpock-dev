package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mattn/go-sqlite3"
	"golang.org/x/mod/semver"

	"postpock"
)

// Raise only for a schema change that requires migrating existing libraries.
const minDatabaseVersion = ""

//go:embed migration
var databaseScripts embed.FS

var ErrDatabaseVersion = errors.New("unsupported database version")

var databaseMigration = Migration{
	Kind:         "database",
	ErrVersion:   ErrDatabaseVersion,
	Minimum:      minDatabaseVersion,
	Scripts:      databaseScripts,
	ReadVersion:  "SELECT value FROM app_state WHERE key='database.version'",
	WriteVersion: "UPDATE app_state SET value=? WHERE key='database.version' AND value=?",
}

// Migration describes a version marker that stays readable across schema changes.
// Scripts are embedded in the owning package, never loaded from the user's library.
type Migration struct {
	Kind                      string
	ErrVersion                error
	Minimum                   string
	Scripts                   fs.FS
	ReadVersion, WriteVersion string
}

// VersionError carries in parts what its message says in a sentence. Only a newer
// file asks the user for another program, the other reasons need another remedy.
type VersionError struct {
	Reason string `json:"reason"`          // see the constants below
	Found  string `json:"found,omitempty"` // the version of the file, if it has a valid one
	err    error
}

const (
	versionNewer     = "newer"     // made for a later version of the program
	versionMigration = "migration" // older, and it could not be brought up to date
	versionSpace     = "space"     // the same, for lack of disk space
	versionUnknown   = "unknown"   // the marker is missing or damaged
)

func (e *VersionError) Error() string { return e.err.Error() }
func (e *VersionError) Unwrap() error { return e.err }

// VersionOf returns the outermost version problem of an error, or nil.
func VersionOf(err error) *VersionError {
	v, _ := errors.AsType[*VersionError](err)
	return v
}

func validVersion(v string) bool {
	core, _, _ := strings.Cut(v, "+")
	core, _, _ = strings.Cut(core, "-")
	return semver.IsValid("v"+v) && strings.Count(core, ".") == 2
}

// Version rejects newer files before the caller uses any version-specific tables.
func (m Migration) Version(ctx context.Context, tx *sql.Tx) (string, error) {
	var v string
	if err := tx.QueryRowContext(ctx, m.ReadVersion).Scan(&v); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", &VersionError{versionUnknown, "", fmt.Errorf("%w: cannot read %s version, expected exactly one version marker", m.ErrVersion, m.Kind)}
		}
		return "", &VersionError{versionUnknown, "", fmt.Errorf("%w: read %s version: %w", m.ErrVersion, m.Kind, err)}
	}
	if !validVersion(v) {
		return "", &VersionError{versionUnknown, "", fmt.Errorf("%w: invalid %s version %q", m.ErrVersion, m.Kind, v)}
	}
	current := postpock.Version()
	if !validVersion(current) || m.Minimum != "" && (!validVersion(m.Minimum) || semver.Compare("v"+m.Minimum, "v"+current) > 0) {
		return "", &VersionError{versionMigration, v, fmt.Errorf("%w: invalid %s version range %q to %q", m.ErrVersion, m.Kind, m.Minimum, current)}
	}
	if semver.Compare("v"+v, "v"+current) > 0 {
		return "", &VersionError{versionNewer, v, fmt.Errorf("%w: %s %s is newer than PostPock %s, please update PostPock", m.ErrVersion, m.Kind, v, current)}
	}
	return v, nil
}

func (m Migration) NeedsMigration(v string) bool {
	return m.Minimum != "" && semver.Compare("v"+v, "v"+m.Minimum) < 0
}

func (m Migration) plan(from, current string) ([]string, error) {
	entries, err := fs.ReadDir(m.Scripts, "migration")
	if err != nil {
		return nil, err
	}
	var versions []string
	for _, e := range entries {
		if e.Name() == "README.md" {
			continue
		}
		version, ok := strings.CutSuffix(e.Name(), ".sql")
		if !ok || e.IsDir() || version == "" || semver.Canonical(version) != version {
			return nil, fmt.Errorf("invalid migration filename %q (expected vX.Y.Z.sql)", e.Name())
		}
		if semver.Compare(version, "v"+from) > 0 && semver.Compare(version, "v"+current) <= 0 {
			versions = append(versions, version)
		}
	}
	slices.SortFunc(versions, semver.Compare)
	for i, v := range versions {
		if !m.NeedsMigration(v[1:]) {
			return versions[:i+1], nil
		}
	}
	return nil, fmt.Errorf("no migration path from %s to minimum %s", from, m.Minimum)
}

// Record the target and verify it in the same transaction as the SQL.
// A damaged or overwritten marker must stop the chain at this script.
func (m Migration) step(ctx context.Context, trial *sql.DB, from, to string) error {
	script, err := fs.ReadFile(m.Scripts, "migration/"+to+".sql")
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(script))) == 0 {
		return errors.New("empty migration script")
	}
	return transact(ctx, trial, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, string(script)); err != nil {
			return err
		}
		next := to[1:]
		r, err := tx.ExecContext(ctx, m.WriteVersion, next, from)
		if err != nil {
			return err
		}
		n, err := r.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("expected one version marker for %s, updated %d", from, n)
		}
		version, err := m.Version(ctx, tx)
		if err != nil {
			return err
		}
		if version != next {
			return fmt.Errorf("got version %q after migrating to %s", version, next)
		}
		return nil
	})
}

// Apply runs the entire chain on a private database. The workspace lock excludes
// other writers, and extracted snapshots are already private to their reader.
func (m Migration) Apply(ctx context.Context, path, from string, validate func(*sql.Tx) error) (err error) {
	defer func() {
		if err != nil {
			reason := versionMigration
			if DiskFull(err) {
				reason = versionSpace
			}
			err = &VersionError{reason, from, fmt.Errorf("%w: migrate %s from %s (minimum %s): %w", m.ErrVersion, m.Kind, from, m.Minimum, err)}
		}
	}()
	steps, err := m.plan(from, postpock.Version())
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".postpock-migration-*.db")
	if err != nil {
		return err
	}
	name := file.Name()
	defer func() {
		for _, suffix := range []string{"", "-journal", "-wal", "-shm"} {
			_ = os.Remove(name + suffix)
		}
	}()
	if err := file.Close(); err != nil {
		return err
	}
	trial, err := sql.Open(driverName, fileURI(name)+"?mode=rw&_foreign_keys=on")
	if err != nil {
		return err
	}
	defer trial.Close()
	trial.SetMaxOpenConns(1)
	original, err := sql.Open(driverName, fileURI(path)+"?mode=ro&_busy_timeout=5000")
	if err != nil {
		return err
	}
	err = errors.Join(copySQLite(ctx, trial, original), original.Close())
	if err != nil {
		return fmt.Errorf("clone: %w", err)
	}
	if _, err := trial.ExecContext(ctx, "PRAGMA trusted_schema=OFF"); err != nil {
		return err
	}
	previous := from
	for _, step := range steps {
		if err := m.step(ctx, trial, previous, step); err != nil {
			return fmt.Errorf("migration/%s.sql: %w", step, err)
		}
		previous = step[1:]
	}
	if err := transact(ctx, trial, validate); err != nil {
		return fmt.Errorf("validate migrated %s: %w", m.Kind, err)
	}

	// SQLite commits the replacement in a single transaction. Copying pages
	// through SQLite in both directions includes committed WAL frames and
	// never pairs a replaced file with a stale -wal or -shm on Windows.
	target, err := sql.Open(driverName, fileURI(path)+"?mode=rw&_busy_timeout=5000")
	if err != nil {
		return err
	}
	defer target.Close()
	if err := copySQLite(ctx, target, trial); err != nil {
		return fmt.Errorf("replace %s: %w", m.Kind, err)
	}
	return nil
}

func copySQLite(ctx context.Context, dst, src *sql.DB) error {
	source, err := src.Conn(ctx)
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := dst.Conn(ctx)
	if err != nil {
		return err
	}
	defer target.Close()
	return source.Raw(func(s any) error {
		return target.Raw(func(d any) (err error) {
			b, err := d.(*sqlite3.SQLiteConn).Backup("main", s.(*sqlite3.SQLiteConn), "main")
			if err != nil {
				return err
			}
			defer func() { err = errors.Join(err, b.Finish()) }()
			for {
				if err := ctx.Err(); err != nil {
					return err
				}
				before := b.Remaining()
				done, err := b.Step(1024)
				if err != nil || done {
					return err
				}
				// The driver also returns (false, nil) for SQLITE_BUSY/LOCKED.
				if b.Remaining() == before {
					return errors.New("SQLite backup made no progress (busy or locked)")
				}
			}
		})
	})
}

// Ensure a successful script didn't omit a table, index, trigger or column.
// Accept additional objects and different creation order in upgraded files.
func checkDatabaseSchema(ctx context.Context, tx *sql.Tx) error {
	reference, err := sql.Open(driverName, ":memory:")
	if err != nil {
		return err
	}
	defer reference.Close()
	if _, err := reference.ExecContext(ctx, schema); err != nil {
		return err
	}
	const objects = `SELECT type,name,'' FROM sqlite_schema WHERE name NOT LIKE 'sqlite_%'
        UNION ALL SELECT 'column',s.name,c.name FROM sqlite_schema s,pragma_table_info(s.name) c
        WHERE s.type='table' AND s.name NOT LIKE 'sqlite_%'`
	type object struct{ kind, name, column string }
	required := make(map[object]bool)
	for _, db := range []interface {
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	}{reference, tx} {
		rows, err := db.QueryContext(ctx, objects)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var o object
			if err := rows.Scan(&o.kind, &o.name, &o.column); err != nil {
				return err
			}
			if db == reference {
				required[o] = true
			} else {
				delete(required, o)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	for o := range required {
		return fmt.Errorf("missing %s %s", o.kind, strings.TrimSuffix(o.name+"."+o.column, "."))
	}
	return nil
}

// CheckIntegrity runs after migrating a library and on every full snapshot read.
func CheckIntegrity(ctx context.Context, tx *sql.Tx) error {
	var result string
	if err := tx.QueryRowContext(ctx, "PRAGMA integrity_check(1)").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return fmt.Errorf("integrity check: %s", result)
	}
	var table string
	if err := tx.QueryRowContext(ctx, `SELECT "table" FROM pragma_foreign_key_check LIMIT 1`).Scan(&table); err == nil {
		return fmt.Errorf("broken reference in %s", table)
	} else if err != sql.ErrNoRows {
		return err
	}
	return nil
}
