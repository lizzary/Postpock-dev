package connect

import (
	"database/sql"
	"errors"
	"slices"
	"testing"

	"postpock/internal/store"
)

func TestBatchRosterIDRequiresUniqueMatchAndSameLogin(t *testing.T) {
	s, _, _ := serviceForTest(t)
	if v := signIn(t, s, "x"); v.State != Connected {
		t.Fatal(v)
	}
	ctx := t.Context()
	b, err := s.Batch(ctx, "x")
	if err != nil {
		t.Fatal(err)
	}
	check := func(handle, want string) {
		t.Helper()
		if got, err := b.RosterID(ctx, handle); err != nil || got != want {
			t.Fatalf("lookup %q: got %q, %v; want %q", handle, got, err, want)
		}
	}
	check("ALICE", "1")
	check("unknown", "")
	err = s.db.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO account_authors(platform_id,remote_id,handle,name,profile)
			SELECT pk,'2','Alice','Another','{}' FROM platforms WHERE id='x'`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	check("alice", "")
	if v := signIn(t, s, "x"); v.State != Connected {
		t.Fatal(v)
	}
	if got, err := b.RosterID(ctx, "alice"); got != "" || !errors.Is(err, ErrConflict) {
		t.Fatalf("previous batch accessed replacement roster: %q %v", got, err)
	}
}

func TestPrimaryRosterAndAttachedMembership(t *testing.T) {
	ctx := t.Context()
	primary, attached := testStorage(t), testStorage(t)
	attached.db.Primary.Store(primary.db)
	s := &Service{db: primary, sites: map[string]*site{"x": {}}}
	seed := func(db *storage, query string) {
		t.Helper()
		err := db.db.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, query)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	seed(primary, `INSERT INTO connections(platform_id,account,invalid) VALUES(2,'{"id":"main"}',1);
 INSERT INTO account_authors VALUES (2,'101','artist','Writer','{}'),(2,'102','another','Second','{}');
 INSERT INTO authors(id,platform_id,name,handle,remote_id) VALUES ('main_writer',2,'Primary Writer','artist','101');
 INSERT INTO mcp_keys(id,name,digest,suffix,permissions,created_at,all_authors) VALUES('main_key','A',x'01','0001','[]',1,1)`)
	// Deliberately use a different platform PK and an overlapping remote ID.
	seed(attached, `UPDATE platforms SET pk=99 WHERE id='x';
 INSERT INTO connections(platform_id,account,invalid) VALUES(99,'{"id":"dormant"}',1);
 INSERT INTO account_authors VALUES(99,'101','old','Old roster','{}'),(99,'103','archive','Archive only','{}');
 INSERT INTO authors(id,platform_id,name,handle) VALUES('manual',99,'Already here','ANOTHER');
 INSERT INTO mcp_keys(id,name,digest,suffix,permissions,created_at,all_authors) VALUES('secondary_key','B',x'02','0002','[]',2,1)`)
	local, err := s.AuthorsIn(ctx, "x", nil)
	if err != nil || len(local) != 2 || !local[0].InLibrary || *local[0].AuthorID != "main_writer" || local[1].InLibrary {
		t.Fatalf("primary membership %+v: %v", local, err)
	}
	list, err := s.AuthorsIn(ctx, "x", attached.db)
	if err != nil || len(list) != 2 || list[0].Name != "Writer" || list[0].InLibrary || !list[1].InLibrary || *list[1].AuthorID != "manual" {
		t.Fatalf("target membership %+v: %v", list, err)
	}
	// 101 is in the primary, 102 only has a handle in the attached one.
	for _, target := range []*store.DB{nil, attached.db} {
		list, err := s.AuthorsIn(ctx, "x", target, primary.db, attached.db)
		if err != nil || !slices.Equal(list[0].DatabaseIDs, []string{primary.db.ID}) || !slices.Equal(list[1].DatabaseIDs, []string{attached.db.ID}) {
			t.Fatalf("open libraries %+v: %v", list, err)
		}
	}
	add := func(ids ...string) ([]string, error) { return s.AddTo(ctx, "x", ids, attached.db, attached.bus) }
	for _, ids := range [][]string{nil, {"101", "103"}, {"101", "101"}} {
		if _, err := add(ids...); !errors.Is(err, ErrInvalidIDs) {
			t.Fatalf("invalid IDs %v: %v", ids, err)
		}
	}
	if attached.bus.Revision() != 0 {
		t.Fatal("rejected selection changed target")
	}
	ids, err := add("102", "101")
	if err != nil || len(ids) != 2 || ids[0] != "manual" || ids[1] == "main_writer" {
		t.Fatalf("add authors %v: %v", ids, err)
	}
	again, err := add("102", "101")
	if err != nil || !slices.Equal(ids, again) || attached.bus.Revision() != 1 || primary.bus.Revision() != 0 {
		t.Fatalf("repeated add %v: %v", again, err)
	}
	list, err = s.AuthorsIn(ctx, "x", attached.db)
	if err != nil || !list[0].InLibrary || *list[0].AuthorID != ids[1] {
		t.Fatalf("new membership %+v: %v", list, err)
	}
	var grants, untouched bool
	err = primary.db.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRow(`SELECT (SELECT count(*) FROM authors)=1 AND EXISTS(
   SELECT 1 FROM library_refs WHERE kind='mcp' AND scope='main_key' AND database_id=? AND object_id=?)`, attached.db.ID, ids[1]).Scan(&grants)
	})
	if err != nil || !grants {
		t.Fatalf("incorrect destination or primary grant: %v", err)
	}
	if err := primary.disconnect(ctx, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AuthorsIn(ctx, "x", attached.db); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("used attached account: %v", err)
	}
	if _, err := add("103"); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("imported from attached account: %v", err)
	}
	err = attached.db.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRow(`SELECT NOT EXISTS(SELECT 1 FROM mcp_key_authors)
   AND EXISTS(SELECT 1 FROM account_authors WHERE remote_id='101' AND name='Old roster')
   AND EXISTS(SELECT 1 FROM authors WHERE id=? AND name='Writer' AND platform_id=99)`, ids[1]).Scan(&untouched)
	})
	if err != nil || !untouched {
		t.Fatalf("changed attached account or grants: %v", err)
	}
}
