package library

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"strings"

	"postpock"
	"postpock/internal/store"
)

//go:embed snapshot.sql
var snapshotSchema string

var ErrSnapshotVersion = errors.New("unsupported snapshot version")

// Set this to the first compatible release only when older snapshots need
// migration. Leave it empty until then, and keep it across routine releases.
const minSnapshotVersion = ""

//go:embed migration
var snapshotScripts embed.FS

var snapshotMigration = store.Migration{
	Kind:         "snapshot",
	ErrVersion:   ErrSnapshotVersion,
	Minimum:      minSnapshotVersion,
	Scripts:      snapshotScripts,
	ReadVersion:  "SELECT version FROM snapshot_meta WHERE (SELECT count(*) FROM snapshot_meta)=1",
	WriteVersion: "UPDATE snapshot_meta SET version=? WHERE version=?",
}

// The same projections drive INSERT SELECT and the working diff. Foreign
// keys are public IDs in snapshots. Never copy a live page or a local rowid.
type snapshotTable struct {
	name, columns, live, order string
	// For partial snapshots, identify the author that owns a projected row.
	owner string
}

var snapshotTables = []snapshotTable{
	{"platforms", "id,name,color,icon,url,author_url,position,builtin,revision",
		"SELECT id,name,color,icon,url,author_url,position,builtin,revision FROM live.platforms", "position", ""},
	{"authors", "id,platform_id,position,handle,remote_id,name,bio,url,avatar,header,cover,crop,edited,revision",
		`SELECT a.id,p.id,row_number() OVER (ORDER BY coalesce(a.position,a.pk),a.pk),
  a.handle,a.remote_id,a.name,a.bio,a.url,a.avatar,a.header,a.cover,a.crop,a.edited,a.revision
  FROM live.authors a JOIN live.platforms p ON p.pk=a.platform_id`, "position", "id"},
	{"posts", "id,author_id,remote_id,source_url,title,subtitle,published_at,archived_at,cover_id,body,language,source_hash,fingerprint,source_updated_at,parser_version,local_modified,edited_at,revision,text_revision",
		`SELECT p.id,a.id,p.remote_id,p.source_url,p.title,p.subtitle,p.published_at,p.archived_at,p.cover_id,p.body,
  p.language,p.source_hash,p.fingerprint,p.source_updated_at,p.parser_version,p.local_modified,p.edited_at,p.revision,p.text_revision
  FROM live.posts p JOIN live.authors a ON a.pk=p.author_id`, "id", "author_id"},
	{"post_keys", "post_id,kind,key,value,labels",
		`SELECT p.id,k.kind,k.key,k.value,k.labels FROM live.post_keys k JOIN live.posts p ON p.pk=k.post_id`, "post_id,key", ""},
	{"files", "id,author_id,post_id,role,kind,mime,name,extension,size,width,height,duration_ms,sample_hash,crc32,source_id,position,image_position,note_revision,alt",
		`SELECT f.id,a.id,p.id,f.role,f.kind,f.mime,f.name,f.extension,f.size,f.width,f.height,f.duration_ms,f.sample_hash,
	  f.crc32,f.source_id,f.position,f.image_position,f.note_revision,f.alt FROM live.files f JOIN live.authors a ON a.pk=f.author_id
  LEFT JOIN live.posts p ON p.pk=f.post_id`, "id", "author_id"},
	{"notes", "file_id,position,data",
		`SELECT f.id,n.position,n.data FROM live.notes n JOIN live.files f ON f.pk=n.file_id`, "file_id,position", ""},
	{"view_prefs", "scope,value", "SELECT scope,value FROM live.view_prefs", "scope", ""},
	{"favorites", "id,post_id,file_id,added_at,batch_order,position",
		`SELECT v.id,p.id,f.id,v.added_at,v.batch_order,v.position FROM live.favorites v
  JOIN live.posts p ON p.pk=v.post_id LEFT JOIN live.files f ON f.pk=v.file_id WHERE v.removed_at IS NULL`, "id", ""},
}

// BuildSnapshot populates a fresh file. A partial save reads the old and new
// values directly from their respective databases in the same transaction.
func BuildSnapshot(ctx context.Context, db *store.DB, filename, previous string, ids []string) error {
	return db.BuildSnapshot(ctx, filename, previous, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, snapshotSchema); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO snapshot_meta(version) VALUES(?)", postpock.Version()); err != nil {
			return err
		}
		if ids != nil {
			if err := selectSnapshotAuthors(ctx, tx, ids, previous != ""); err != nil {
				return err
			}
		}
		for _, table := range snapshotTables {
			query := "WITH source(" + table.columns + ") AS (" + table.live + ") INSERT INTO main." + table.name + "(" + table.columns + ") "
			if ids == nil || table.name == "platforms" {
				query += "SELECT " + table.columns + " FROM source"
			} else {
				query += table.selection("source", 1)
				if previous != "" {
					query += " UNION ALL " + table.selection("base."+table.name, 0)
				}
			}
			if _, err := tx.ExecContext(ctx, query); err != nil {
				return fmt.Errorf("copy %s: %w", table.name, err)
			}
		}
		if ids != nil {
			for _, key := range authorLists {
				if _, err := tx.ExecContext(ctx, `UPDATE main.view_prefs AS v SET value=json_set(value,?1,json((
     SELECT json_group_array(r.value ORDER BY r.key) FROM json_each(v.value,?1) r WHERE r.value IN (SELECT id FROM main.authors)
    ))) WHERE EXISTS(SELECT 1 FROM json_each(v.value,?1) r WHERE r.value NOT IN (SELECT id FROM main.authors))`, "$."+key); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func selectSnapshotAuthors(ctx context.Context, tx *sql.Tx, ids []string, hasBase bool) error {
	if _, err := tx.ExecContext(ctx, "CREATE TEMP TABLE chosen(id TEXT PRIMARY KEY) WITHOUT ROWID"); err != nil {
		return err
	}
	for _, id := range ids {
		res, err := tx.ExecContext(ctx, "INSERT INTO chosen SELECT id FROM live.authors WHERE id=?", id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return invalid("authorIds")
		}
	}
	// Keep the live order, skip newly excluded authors and honor deletions.
	query := `CREATE TEMP TABLE included AS SELECT id,row_number() OVER (ORDER BY coalesce(position,pk),pk) AS ordinal,
  id IN chosen AS current FROM live.authors WHERE id IN chosen`
	if hasBase {
		query += " OR id IN (SELECT id FROM base.authors)"
	}
	if _, err := tx.ExecContext(ctx, query); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "CREATE UNIQUE INDEX temp.included_id ON included(id)")
	return err
}

func (t snapshotTable) selection(source string, current int) string {
	cols, owner := t.columns, t.owner
	switch t.name {
	case "authors":
		cols = strings.Replace(cols, ",position,", ",(SELECT ordinal FROM included WHERE included.id=r.id),", 1)
	case "post_keys", "favorites":
		owner = "(SELECT author_id FROM main.posts WHERE id=r.post_id)"
	case "notes":
		owner = "(SELECT author_id FROM main.files WHERE id=r.file_id)"
	case "view_prefs":
		owner = "substr(scope,instr(scope,'author:')+7)"
	}
	condition := fmt.Sprintf("%s IN (SELECT id FROM included WHERE current=%d)", owner, current)
	if t.name == "view_prefs" && current == 1 {
		condition = "instr(scope,'author:')=0 OR " + condition
	}
	return "SELECT " + cols + " FROM " + source + " r WHERE " + condition
}

// CheckSnapshotVersion lets the timeline detect a newer snapshot without
// building a catalog or running migrations on every historical blob.
func CheckSnapshotVersion(ctx context.Context, filename string) error {
	return store.ReadSnapshot(ctx, filename, func(tx *sql.Tx) error {
		_, err := snapshotVersion(ctx, tx, snapshotMigration)
		return err
	})
}

func snapshotVersion(ctx context.Context, tx *sql.Tx, m store.Migration) (string, error) {
	// The version marker is the only table read before matching the full
	// schema. Never resolve it through a view or virtual table from an import.
	var plain bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_schema
        WHERE name='snapshot_meta' AND type='table' AND sql LIKE 'CREATE TABLE %')`).Scan(&plain); err != nil {
		return "", err
	}
	if !plain {
		return "", errors.New("invalid snapshot metadata schema")
	}
	return m.Version(ctx, tx)
}

// ReadSnapshot only accepts plain tables with the declared constraints.
// In particular an imported file cannot supply views, triggers or virtual
// tables that might run SQL on the library's writer during a restore.
func ReadSnapshot(ctx context.Context, filename string, visit func(SnapshotRecord) error) error {
	return readSnapshot(ctx, filename, snapshotMigration, visit)
}

func readSnapshot(ctx context.Context, filename string, m store.Migration, visit func(SnapshotRecord) error) error {
	validate := func(tx *sql.Tx) error {
		if err := checkSnapshotSchema(ctx, tx); err != nil {
			return err
		}
		if err := store.CheckIntegrity(ctx, tx); err != nil {
			return fmt.Errorf("snapshot: %w", err)
		}
		if err := validateSnapshot(ctx, tx); err != nil {
			return fmt.Errorf("validate snapshot: %w", err)
		}
		return snapshotRecordsFrom(ctx, tx, false, visit)
	}
	var from string
	err := store.ReadSnapshot(ctx, filename, func(tx *sql.Tx) error {
		version, err := snapshotVersion(ctx, tx, m)
		if err != nil {
			return err
		}
		if !m.NeedsMigration(version) {
			return validate(tx)
		}
		// Old columns may differ, but the migration must never fire SQL
		// supplied by an archive when it updates tables in the trial copy.
		var unsafe bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_schema
            WHERE sql IS NOT NULL AND (type!='table' OR sql NOT LIKE 'CREATE TABLE %'))`).Scan(&unsafe); err != nil {
			return err
		}
		if unsafe {
			return errors.New("unexpected snapshot database schema before migration")
		}
		from = version
		return nil
	})
	if err != nil || from == "" {
		return err
	}
	return m.Apply(ctx, filename, from, validate)
}

// Match each declared table independently of creation order or line endings.
// The schema contains only CREATE TABLE statements, one per semicolon.
func checkSnapshotSchema(ctx context.Context, tx *sql.Tx) error {
	expected := map[string]bool{}
	canonical := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	for stmt := range strings.SplitSeq(snapshotSchema, ";") {
		if ddl := canonical(stmt); ddl != "" {
			expected[ddl] = true
		}
	}
	err := checkSnapshotRows(ctx, tx, "SELECT name,sql FROM sqlite_schema WHERE sql IS NOT NULL", func(rows *sql.Rows) error {
		var name, ddl string
		if err := rows.Scan(&name, &ddl); err != nil {
			return err
		}
		key := canonical(ddl)
		if !expected[key] {
			return fmt.Errorf("unexpected snapshot database schema for %q", name)
		}
		delete(expected, key)
		return nil
	})
	if err != nil {
		return err
	}
	if len(expected) > 0 {
		return errors.New("incomplete snapshot database schema")
	}
	return nil
}
