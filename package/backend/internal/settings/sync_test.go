package settings

import (
	"database/sql"
	"path/filepath"
	"testing"

	"postpock/internal/events"
	"postpock/internal/store"
)

func openForSync(t *testing.T, seed string) *Service {
	t.Helper()
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "postpock.db"), 2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s, err := Open(ctx, db, &events.Bus{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, seed, db.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSyncPortablePreferences(t *testing.T) {
	ctx := t.Context()
	source := openForSync(t, `
	INSERT INTO settings VALUES ('mcp.enabled','true'),('index','{"automatic":false}'),('model.text','model1'),('gpu','{"enabled":true}'),('private','skip');
	UPDATE platforms SET name='Custom X' WHERE id='x';
	INSERT INTO platforms(id,name,color) VALUES ('from','Shared','#123456'),('other','Source only','#123456');
	INSERT INTO view_prefs VALUES ('home','{"sort":"name"}'),('export:home','{"template":"{title}","postIds":["private"]}'),
	('media:platform:from','{"columns":4}'),('author:private','{"sort":"random"}');
	INSERT INTO mcp_keys(id,name,digest,suffix,permissions,created_at) VALUES ('source','source',x'01','0001','[]',10);
	INSERT INTO library_refs(kind,scope,database_id,object_id,value) VALUES ('view','home',?,'','{"sort":"recent","authorOrder":[],"authorIds":[]}');`)
	target := openForSync(t, `
	INSERT INTO settings VALUES ('model.image','old'),('private','target');
	INSERT INTO platforms(id,name,color,position) VALUES ('to','Shared','#654321',10),('own','Target only','#112233',11);
	INSERT INTO authors(id,name,platform_id) VALUES ('local','Local',(SELECT pk FROM platforms WHERE id='to'));
	INSERT INTO view_prefs VALUES ('home','{"sort":"posts","authorOrder":["local"]}'),('author:local','{"grid":true}');
	INSERT INTO app_state VALUES ('indexRules','progress');
	INSERT INTO mcp_keys(id,name,digest,suffix,permissions,created_at) VALUES ('target','target',x'02','0002','[]',10);
	INSERT INTO library_refs(kind,scope,database_id,object_id,value) VALUES ('view','media',?,'','{"local":true}');`)
	if err := source.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO library_refs(kind,scope,database_id,object_id,value)
			VALUES ('view','media:platform:own',?,'','{"columns":6}')`, target.db.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	want, err := source.Update(ctx, Patch{Language: new("en"), Theme: new("dark"), SyncThreads: new(7)})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := source.SyncTo(ctx, target); err != nil {
			t.Fatal(err)
		}
	}
	reopened, err := Open(ctx, target.db, target.bus, nil)
	if err != nil {
		t.Fatal(err)
	}
	if target.Snapshot() != want || reopened.Snapshot() != want {
		t.Fatalf("cached and persisted preferences: %v, %v", target.Snapshot(), reopened.Snapshot())
	}
	err = target.db.Read(ctx, func(tx *sql.Tx) error {
		for query, want := range map[string]string{
			"SELECT value FROM settings WHERE key='index'":                            `{"automatic":false}`,
			"SELECT value FROM settings WHERE key='gpu'":                              `{"enabled":true}`,
			"SELECT value FROM settings WHERE key='model.text'":                       "model1",
			"SELECT value FROM settings WHERE key='mcp.enabled'":                      "true",
			"SELECT count(*) FROM settings WHERE key='model.image'":                   "0",
			"SELECT value FROM settings WHERE key='private'":                          "target",
			"SELECT value FROM app_state WHERE key='indexRules'":                      "progress",
			"SELECT value FROM app_state WHERE key='database.id'":                     target.db.ID,
			"SELECT group_concat(id) FROM mcp_keys":                                   "target",
			"SELECT group_concat(scope) FROM library_refs":                            "media",
			"SELECT name FROM platforms WHERE id='x'":                                 "Custom X",
			"SELECT color||':'||position||':'||revision FROM platforms WHERE id='to'": "#123456:10:2",
			"SELECT count(*) FROM platforms WHERE id IN ('other','from')":             "0",
			"SELECT value FROM view_prefs WHERE scope='media:platform:to'":            `{"columns":4}`,
			"SELECT value FROM view_prefs WHERE scope='media:platform:own'":           `{"columns":6}`,
			"SELECT value FROM view_prefs WHERE scope='author:local'":                 `{"grid":true}`,
			"SELECT count(*) FROM view_prefs WHERE scope='author:private'":            "0",
			"SELECT value FROM view_prefs WHERE scope='export:home'":                  `{"template":"{title}"}`,
			"SELECT value FROM view_prefs WHERE scope='home'":                         `{"sort":"recent","authorOrder":["local"]}`,
		} {
			var got string
			if err := tx.QueryRowContext(ctx, query).Scan(&got); err != nil {
				return err
			}
			if got != want {
				t.Errorf("%s: got %s want %s", query, got, want)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSyncRollback(t *testing.T) {
	ctx := t.Context()
	source := openForSync(t, "UPDATE platforms SET name='Test' WHERE id='x' AND ?<>''")
	target := openForSync(t, `SELECT ?; CREATE TRIGGER block BEFORE UPDATE ON platforms BEGIN SELECT RAISE(ABORT,'blocked'); END;`)
	before := target.Snapshot()
	if _, err := source.Update(ctx, Patch{Language: new("en")}); err != nil {
		t.Fatal(err)
	}
	target.bus.OnChange(func(events.Change) { t.Error("published uncommitted changes") })
	if err := source.SyncTo(ctx, target); err == nil {
		t.Fatal("expected failure")
	}
	reopened, err := Open(ctx, target.db, target.bus, nil)
	if err != nil {
		t.Fatal(err)
	}
	if target.Snapshot() != before || reopened.Snapshot() != before {
		t.Fatal("failed sync changed settings")
	}
}
