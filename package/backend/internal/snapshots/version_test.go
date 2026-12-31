package snapshots

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"postpock/internal/events"
	"postpock/internal/library"
	"postpock/internal/store"
	"postpock/internal/tasks"
	"postpock/internal/workspace"
)

func versionService(t *testing.T) *Service {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	if err := root.Mkdir("temp", 0700); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), filepath.Join(root.Name(), "postpock.db"), 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	bus := new(events.Bus)
	scheduler := tasks.New(1, bus, slog.Default())
	t.Cleanup(func() { scheduler.Shutdown(context.Background()) })
	return New(db, root, library.New(db, root, bus, slog.Default()), workspace.NewGate(), scheduler, bus, slog.Default())
}

func TestNewerSnapshotWithoutAnchor(t *testing.T) {
	ctx, s := t.Context(), versionService(t)
	repo, err := s.repository(true)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "snapshot.db")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := library.BuildSnapshot(ctx, s.db, file, "", nil); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite3", file)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("UPDATE snapshot_meta SET version='99999.0.0'; CREATE TABLE future(id INTEGER)")
	if err := errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
	tree, err := makeTree(ctx, repo, file, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	x := newSnapshot("Future", plan{}, Counts{})
	created := x.CreatedAt
	if err := s.publish(ctx, repo, x, tree, plan{}); err != nil {
		t.Fatal(err)
	}
	x, err = s.lookup(ctx, x.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a newer client importing a snapshot without loading it.
	if err := s.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM app_state WHERE key IN ('snapshotAnchor','snapshotCurrent');
			INSERT OR REPLACE INTO app_state VALUES('snapshotCheckedWith','99999.0.0')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s.RecoverInterrupted(ctx)
	if s.ready || s.db.Check(ctx) != nil {
		t.Fatal("snapshot history affected startup")
	}
	check := func(err error) {
		t.Helper()
		if ErrorCode(err) != "snapshotVersion" || !strings.Contains(err.Error(), "update PostPock") {
			t.Fatalf("expected update prompt, got %v", err)
		}
	}
	// The page names the snapshot and the version, and must not parse messages.
	describe := func(details any) {
		t.Helper()
		data, _ := details.(map[string]any)
		v, _ := data["version"].(*store.VersionError)
		if v == nil || v.Reason != "newer" || v.Found != "99999.0.0" {
			t.Fatalf("version details %+v", v)
		}
		if about, _ := data["snapshot"].(*unreadable); about == nil || about.ID != x.ID || about.Name != "Future" || !about.CreatedAt.Equal(created) {
			t.Fatalf("snapshot details %+v", about)
		}
	}
	_, err = s.List(ctx)
	check(err)
	describe(Details(err))
	_, err = s.Changes(ctx, "working")
	check(err)
	_, err = s.Load(ctx, x.ID, true)
	check(err)
	_, err = s.Visibility(ctx, x.ID, true, true)
	check(err)
	_, err = s.Transfer(ctx, ArchiveRequest{Path: t.TempDir(), IDs: []string{x.ID}}, false)
	check(err)
	_, err = s.Inspect(ctx, "unused")
	check(err)
	if _, err := s.Create(CreateRequest{Name: "Blocked"}, nil); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		v := s.tasks.List()[0]
		if v.Finished != nil {
			if v.Error != "snapshotVersion" || !strings.Contains(v.Message, "update PostPock") {
				t.Fatal(v)
			}
			describe(v.Data)
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("snapshot creation stalled")
		}
	}
	archive, err := exportArchive(ctx, s.history, t.TempDir(), []string{x.hash.String()}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	other := versionService(t)
	_, err = other.Inspect(ctx, archive)
	check(err)
	_, err = other.Transfer(ctx, ArchiveRequest{Path: archive}, true)
	check(err)
	if line, err := other.List(ctx); err != nil || len(line.Snapshots) != 0 {
		t.Fatalf("failed import changed destination: %v %v", line, err)
	}
	for _, svc := range []*Service{s, other} {
		if files, err := os.ReadDir(filepath.Join(svc.root.Name(), "temp")); err != nil || len(files) != 0 {
			t.Fatalf("temporary files left behind: %v %v", files, err)
		}
	}
	if _, err := s.lookup(ctx, x.ID); err != nil {
		t.Fatalf("original projection changed: %v", err)
	}
	// An unsupported ref can be removed externally. Its unreferenced pack
	// must not prevent retrying on the same open library.
	x.Source = "created"
	if err := repo.Storer.RemoveReference(x.ref()); err != nil {
		t.Fatal(err)
	}
	if line, err := s.List(ctx); err != nil || len(line.Snapshots) != 0 {
		t.Fatalf("recovery failed: %v %v", line, err)
	}
}
