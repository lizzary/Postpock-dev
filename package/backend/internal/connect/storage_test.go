package connect

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connector"
	"postpock/internal/events"
	"postpock/internal/store"
)

const mixedState = `{
    "cookies":[
        {"name":"sid","domain":".fanbox.cc","value":"session-do-not-expose","path":"/","httpOnly":true,"secure":true},
        {"name":"login","domain":"API.FANBOX.CC","value":"api-token"},
        {"domain":".accounts.pixiv.net","value":"discard"},
        {"domain":"fanbox.cc.other.test","value":"discard"},
        {"domain":"notfanbox.cc","value":"discard"},
        {"domain":"..fanbox.cc","value":"discard"},
        {"domain":"fanbox.cc","partitionKey":"https://example.org","value":"discard"}
    ],
    "origins":[
        {"origin":"https://www.fanbox.cc","localStorage":[{"name":"k","value":"local-do-not-expose"}],"opfs":["discard"]},
        {"origin":"https://www.fanbox.cc:8080","localStorage":[{"name":"k","value":"discard"}]},
        {"origin":"http://www.fanbox.cc","localStorage":[{"name":"k","value":"discard"}]},
        {"origin":"https://accounts.pixiv.net","localStorage":[{"name":"k","value":"discard"}]},
        {"origin":"https://user@www.fanbox.cc","localStorage":[{"name":"k","value":"discard"}]}
    ],
    "credentials":["discard"]
}`

func TestStorageStateScope(t *testing.T) {
	site, _ := connector.Lookup("fanbox")
	raw, err := scopedState(site.Info(), []byte(mixedState))
	if err != nil {
		t.Fatal(err)
	}
	var state pw.OptionalStorageState
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Cookies) != 2 || len(state.Origins) != 1 || len(state.Origins[0].LocalStorage) != 1 ||
		state.Cookies[0].HttpOnly == nil || !*state.Cookies[0].HttpOnly || bytes.Contains(raw, []byte("discard")) {
		t.Fatal("unexpected contents of saved state")
	}
	x, _ := connector.Lookup("x")
	for _, raw := range []string{mixedState, "{}", "invalid"} {
		if _, err := scopedState(x.Info(), []byte(raw)); !errors.Is(err, connector.ErrIncomplete) {
			t.Fatalf("accepted invalid session: %v", err)
		}
	}
}

func testStorage(t *testing.T) *storage {
	t.Helper()
	return openTestStorage(t, filepath.Join(t.TempDir(), "postpock.db"))
}

func openTestStorage(t *testing.T, path string) *storage {
	t.Helper()
	db, err := store.Open(t.Context(), path, 2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return newStorage(db, &events.Bus{})
}

func TestStorageRestartProtectionAndUnreadableSession(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "postpock.db")
	s := openTestStorage(t, path)
	site, _ := connector.Lookup("fanbox")
	account := connector.Account{ID: "100", Name: "Me"}
	author := connector.Author{ID: "42", Handle: "artist", Name: "作家", Following: true, Supporting: true, AvatarURL: "https://example.org/image.jpg"}
	saved, err := s.save(ctx, site.Info(), 0, "chrome", account, []connector.Author{author}, []byte(mixedState))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		t.Fatalf("database not written: %v", err)
	}
	for _, secret := range []string{"session-do-not-expose", "local-do-not-expose", "api-token"} {
		if bytes.Contains(data, []byte(secret)) {
			t.Fatal("session data stored as plain text")
		}
	}
	s = openTestStorage(t, path)
	got, err := s.load(ctx, "fanbox")
	if err != nil || got.invalid || got.account != account || got.count != 1 || got.revision != saved.revision ||
		got.browser != "chrome" || !bytes.Equal(got.state, saved.state) || !bytes.Contains(got.state, []byte("session-do-not-expose")) {
		t.Fatalf("did not restore saved connection: %v", err)
	}
	if err := s.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE connections SET session=randomblob(100)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, err = s.load(ctx, "fanbox")
		if err != nil || !got.invalid || got.account != account || got.count != 1 || len(got.state) != 0 {
			t.Fatalf("expected expired connection: %v", err)
		}
	}
	list, err := s.authors(ctx, "fanbox")
	if err != nil || len(list) != 1 || list[0].Author != author || list[0].InLibrary {
		t.Fatalf("lost list: %+v, %v", list, err)
	}
}

func TestStorageAtomicRefreshAndRevision(t *testing.T) {
	ctx := t.Context()
	s := testStorage(t)
	site, _ := connector.Lookup("fanbox")
	me := connector.Account{ID: "100", Name: "Me"}
	author := connector.Author{ID: "200", Handle: "handle", Name: "Name", Following: true}
	raw := []byte(mixedState)
	first, err := s.save(ctx, site.Info(), 0, "chrome", me, []connector.Author{author}, raw)
	if err != nil {
		t.Fatal(err)
	}
	renewed := bytes.ReplaceAll(raw, []byte("session-do-not-expose"), []byte("updated-token"))
	if _, err := s.save(ctx, site.Info(), first.revision, "chrome", me, []connector.Author{author, author}, renewed); err == nil {
		t.Fatal("duplicate primary key should abort the whole refresh")
	}
	if _, err := s.save(ctx, site.Info(), first.revision, "chrome", connector.Account{ID: "101"}, nil, renewed); !errors.Is(err, ErrConflict) {
		t.Fatalf("account changed: %v", err)
	}
	got, err := s.load(ctx, "fanbox")
	if err != nil || got.account != me || got.count != 1 || !bytes.Equal(got.state, first.state) {
		t.Fatalf("partial refresh committed: %v", err)
	}
	if _, err := s.save(ctx, site.Info(), first.revision, "chrome", me, nil, raw); err != nil {
		t.Fatal(err)
	}
	list, err := s.authors(ctx, "fanbox")
	if err != nil || list == nil || len(list) != 0 {
		t.Fatalf("empty list: %+v, %v", list, err)
	}
	if err := s.writeState(ctx, site.Info(), first.revision, renewed); err != nil {
		t.Fatal(err)
	}
	got, err = s.load(ctx, "fanbox")
	if err != nil || !bytes.Contains(got.state, []byte("updated-token")) {
		t.Fatalf("updated cookies not stored: %v", err)
	}
	if err := s.disconnect(ctx, "fanbox"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.load(ctx, "fanbox"); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("disconnected: %v", err)
	}
	second, err := s.save(ctx, site.Info(), 0, "msedge", me, []connector.Author{author}, raw)
	if err != nil || second.revision == first.revision {
		t.Fatalf("reused a revision: %v", err)
	}
	if err := s.expire(ctx, "fanbox", first.revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale expiry: %v", err)
	}
	if err := s.writeState(ctx, site.Info(), first.revision, renewed); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale cookies: %v", err)
	}
	if _, err := s.save(ctx, site.Info(), first.revision, "chrome", me, nil, renewed); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale list: %v", err)
	}
	got, err = s.load(ctx, "fanbox")
	if err != nil || got.invalid || got.browser != "msedge" || got.count != 1 || !bytes.Equal(got.state, second.state) {
		t.Fatalf("stale session overwrote new login: %v", err)
	}
}

func TestStorageAuthorMembershipAndAtomicAdd(t *testing.T) {
	s := testStorage(t)
	ctx := t.Context()
	site, _ := connector.Lookup("fanbox")
	authors := []connector.Author{
		{ID: "1", Name: "Renamed", Handle: "different", Following: true},
		{ID: "2", Name: "Manual", Handle: "artist", Following: true},
		{ID: "3", Name: "New", Handle: "reused", Supporting: true},
		{ID: "creator:no-id", Name: "No ID", Handle: "no-id", Supporting: true},
	}
	if _, err := s.save(ctx, site.Info(), 0, "msedge", connector.Account{ID: "42"}, authors, []byte(mixedState)); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO authors(id,platform_id,remote_id,name,handle) VALUES
            ('author_first',1,'1','First','reused'),('author_manual',1,NULL,'Edited manually','ARTIST'),
            ('author_other',2,'3','Other site','reused')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	sub := s.bus.Subscribe()
	defer sub.Close()
	for _, ids := range [][]string{nil, {"3", "invalid"}, {"3", "3"}} {
		if _, err := s.add(ctx, "fanbox", ids); !errors.Is(err, ErrInvalidIDs) {
			t.Fatalf("invalid list: %v", err)
		}
	}
	list, err := s.authors(ctx, "fanbox")
	if err != nil || len(list) != 4 || !list[0].InLibrary || *list[0].AuthorID != "author_first" ||
		!list[1].InLibrary || *list[1].AuthorID != "author_manual" || list[2].InLibrary || list[3].InLibrary || len(sub.Drain()) != 0 {
		t.Fatalf("membership %+v: %v", list, err)
	}
	const n = 4
	var wg sync.WaitGroup
	results := make([][]string, n)
	for i := range n {
		wg.Go(func() {
			added, err := s.add(ctx, "fanbox", []string{"3", "1", "2", "creator:no-id"})
			if err != nil {
				t.Error(err)
			}
			results[i] = added
		})
	}
	wg.Wait()
	for _, ids := range results {
		if len(ids) != 4 || !slices.Equal(results[0], ids) || !strings.HasPrefix(ids[0], "author_") || ids[1] != "author_first" || ids[2] != "author_manual" {
			t.Fatalf("not idempotent: %v", results)
		}
	}
	changes := sub.Drain()
	if len(changes) != 2 || changes[0].Topic != events.Library || changes[1].Topic != events.Stats ||
		!slices.Equal(changes[0].AuthorIDs, []string{results[0][0], results[0][3]}) || !slices.Equal(changes[1].AuthorIDs, changes[0].AuthorIDs) {
		t.Fatalf("unexpected author events: %+v", changes)
	}
	if err := s.disconnect(ctx, "fanbox"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.authors(ctx, "fanbox"); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("list survived disconnect: %v", err)
	}
	var total, unchanged, listed int
	if err := s.db.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRow(`SELECT count(*),sum(name='Edited manually' OR name='First'),(SELECT count(*) FROM account_authors)
            FROM authors WHERE platform_id=1 AND (remote_id IS NULL OR remote_id IN ('1','3'))`).Scan(&total, &unchanged, &listed)
	}); err != nil || total != 4 || unchanged != 2 || listed != 0 {
		t.Fatalf("local authors lost or edited: %d, %d, %d, %v", total, unchanged, listed, err)
	}
}
