package library

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"path"
	"path/filepath"
	"postpock"
	"postpock/internal/store"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"postpock/internal/content"
	"postpock/internal/doctext"
	"postpock/internal/filestore"
)

func TestMain(m *testing.M) {
	if doctext.IsWorker() {
		os.Exit(doctext.RunWorker())
	}
	os.Exit(m.Run())
}

func snapshotRecords(t *testing.T, s *Service) []SnapshotRecord {
	t.Helper()
	var records []SnapshotRecord
	if err := s.Read(t.Context(), func(tx *sql.Tx) error {
		return SnapshotRecords(t.Context(), tx, func(r SnapshotRecord) error { records = append(records, r); return nil })
	}); err != nil {
		t.Fatal(err)
	}
	return records
}

func buildSnapshot(t *testing.T, s *Service, ids []string) (string, []SnapshotRecord) {
	t.Helper()
	filename := filepath.Join(t.TempDir(), "测试 % # snapshot.db")
	if err := os.WriteFile(filename, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := BuildSnapshot(t.Context(), s.db, filename, "", ids); err != nil {
		t.Fatal(err)
	}
	var records []SnapshotRecord
	if err := ReadSnapshot(t.Context(), filename, func(r SnapshotRecord) error { records = append(records, r); return nil }); err != nil {
		t.Fatal(err)
	}
	if ids == nil && !reflect.DeepEqual(records, snapshotRecords(t, s)) {
		t.Fatal("snapshot and live digests differ")
	}
	return filename, records
}

func snapshotFile(t *testing.T, s *Service, author, post, name, kind, text string) filestore.File {
	t.Helper()
	f, err := filestore.New(name)
	if err != nil {
		t.Fatal(err)
	}
	f.Kind = kind
	f.MIME = "application/octet-stream"
	if kind == "image" {
		f.Width, f.Height, f.MIME = 10, 20, "image/png"
	}
	if kind == "audio" {
		f.DurationMS, f.MIME = 1234, "audio/wav"
	}
	f.Size = int64(len(text))
	f.SampleHash, err = content.SampleHash(strings.NewReader(text), f.Size)
	if err != nil {
		t.Fatal(err)
	}
	f.CRC32 = crc32.ChecksumIEEE([]byte(text))
	filename, err := f.Path(author, post)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.root.MkdirAll(path.Dir(filename), 0700); err != nil {
		t.Fatal(err)
	}
	if err = s.root.WriteFile(filename, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestSnapshotRestoreContentsAndIndexes(t *testing.T) {
	ctx := t.Context()
	s := testLibrary(t)
	if _, records := buildSnapshot(t, s, nil); len(records) != 5 || !records[0].Empty {
		t.Fatal("default catalog")
	}
	platform, err := s.CreatePlatform(ctx, PlatformInput{Name: new("Another")})
	if err != nil {
		t.Fatal(err)
	}
	a := testAuthor(t, s)
	q := testAuthor(t, s)
	unchanged, err := s.CreatePost(ctx, q.ID, NewPost{Title: "Unchanged"})
	if err != nil {
		t.Fatal(err)
	}
	picture := snapshotFile(t, s, a.ID, "", "avatar.png", "image", "profileBytes")
	a, err = s.SaveAuthor(ctx, a.ID, false, AuthorInput{Avatar: &picture.ID, PlatformID: &platform.ID}, map[string]filestore.File{"avatar": picture})
	if err != nil {
		t.Fatal(err)
	}
	postID := newID("post")
	image := snapshotFile(t, s, a.ID, postID, "插画.png", "image", "imageBytes")
	audio := snapshotFile(t, s, a.ID, postID, "audio.wav", "audio", "audioBytes")
	document := snapshotFile(t, s, a.ID, postID, "说明.txt", "attachment", "extractable document body")
	blobs := map[string]string{picture.ID: "profileBytes", image.ID: "imageBytes", audio.ID: "audioBytes", document.ID: "extractable document body"}
	input := NewPost{Title: "Sample title", CoverID: image.ID, Body: content.Body{
		{Type: "paragraph", Runs: []content.Run{{Text: "before <&> after", Bold: true}}},
		{Type: "audio", FileID: audio.ID}, {Type: "image", FileID: image.ID, Description: "Image alt"},
		{Type: "file", FileID: document.ID}}}
	edit, err := s.PreparePost(ctx, postID, a.ID, input.Patch(), []filestore.File{image, audio, document})
	if err != nil {
		t.Fatal(err)
	}
	post, err := s.SavePost(ctx, edit, "")
	if err != nil {
		t.Fatal(err)
	}
	archiveOriginal(t, s, post, "remote")
	imageNotes := []Note{{Text: "Sample annotation", Strokes: []Stroke{{Width: .3, Points: [][2]float64{{.1, .2}, {.3, .4}}}}}}
	if _, err = s.SaveNotes(ctx, image.ID, imageNotes); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveNotes(ctx, audio.ID, []Note{{Title: "Chapter", AtMS: new(int64(500))}}); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{"home", "media", "export:home", "media:platform:" + platform.ID, "author:" + a.ID, "media:author:" + a.ID, "export:author:" + a.ID} {
		if err = s.SaveView(ctx, scope, json.RawMessage(`{"authorOrder":["`+a.ID+`","`+q.ID+`"],"columns":2}`)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE files SET source_id='poster' WHERE role='image';
		INSERT INTO post_keys SELECT pk,'data','custom','key','{"key":{"en":"Title"}}' FROM posts WHERE remote_id='remote';
		INSERT INTO index_entries(post_id,model,text_revision,status,updated_at) SELECT pk,'qwen',text_revision,'indexed',1 FROM posts;
		INSERT INTO text_chunks(post_id,field,position,text,hash) SELECT pk,2,1,'text','hash' FROM posts;
		INSERT INTO vec_qwen3_06b(rowid,vector,author_id,field) SELECT c.pk,vec1_from_json('[0,1,2,3]'),p.author_id,2 FROM text_chunks c JOIN posts p ON p.pk=c.post_id;
		INSERT INTO connections(platform_id,account,session) VALUES(1,'{"name":"privateAccount"}',x'CAFE');
		INSERT INTO settings VALUES('key','privateSetting');
		INSERT INTO mcp_keys(id,name,digest,suffix,permissions,created_at) VALUES('privateToken','Key',x'01','001','[]',10);
		INSERT INTO post_lists VALUES(1,1);
		INSERT INTO post_updates SELECT pk,'update_'||pk,5,'hash','{}','[]','{}' FROM posts;`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	filename, before := buildSnapshot(t, s, nil)
	data, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"privateAccount", "privateSetting", "privateToken", "extractable document body", "last_viewed_at", "file_texts", "fts_posts", "index_entries", "connections", "mcp_keys", "vec_qwen", "app_state"} {
		if bytes.Contains(data, []byte(secret)) {
			t.Fatalf("unexpected %q in snapshot", secret)
		}
	}
	if err := store.ReadSnapshot(ctx, filename, func(tx *sql.Tx) error {
		var v, original, copied string
		if err := tx.QueryRow("SELECT version FROM snapshot_meta").Scan(&v); err != nil || v != postpock.Version() {
			t.Fatal(v, err)
		}
		if err := s.Read(ctx, func(live *sql.Tx) error {
			return live.QueryRow("SELECT body FROM posts WHERE id=?", post.ID).Scan(&original)
		}); err != nil {
			return err
		}
		if err := tx.QueryRow("SELECT body FROM posts WHERE id=?", post.ID).Scan(&copied); err != nil {
			return err
		}
		if original != copied {
			t.Fatal("body changed during SQL copy")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err = s.RecordView(ctx, post.ID); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, snapshotRecords(t, s)) {
		t.Fatal("view changed snapshot content")
	}

	// Restoring a favorite-only edit must keep the existing vector rows.
	if err := s.ChangeFavorites(ctx, FavoriteChange{Add: []string{unchanged.ID}}); err != nil {
		t.Fatal(err)
	}
	// Keep both active and pending-deletion rows in the original library.
	if _, err = s.DeletePosts(ctx, []string{post.ID}); err != nil {
		t.Fatal(err)
	}
	if err = s.Delete(ctx, "platform", platform.ID); err != nil {
		t.Fatal(err)
	}
	extra, err := s.CreatePost(ctx, q.ID, NewPost{Title: "Pending undo"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.DeletePosts(ctx, []string{extra.ID}); err != nil {
		t.Fatal(err)
	}
	for _, target := range []*Service{s, testLibrary(t)} {
		records := append([]SnapshotRecord(nil), before...)
		opens := 0
		var processed int64
		err := target.RestoreMedia(ctx, records, func(f filestore.File) (io.ReadCloser, error) {
			opens++
			return io.NopCloser(strings.NewReader(blobs[f.ID])), nil
		}, func(done, total int64) {
			if total != int64(len(blobs)) || done != processed+1 {
				t.Fatal("restore progress", done, total)
			}
			processed = done
		})
		if err != nil || opens != len(blobs) || processed != int64(len(blobs)) {
			t.Fatal("restore originals", err, opens)
		}
		if err := target.db.RestoreSnapshot(ctx, filename, func(tx *sql.Tx) error { return RestoreSnapshot(ctx, tx, records) }); err != nil {
			t.Fatal(err)
		}
		if err := target.SweepSnapshot(ctx); err != nil {
			t.Fatal(err)
		}
		got := snapshotRecords(t, target)
		if !reflect.DeepEqual(before, got) {
			t.Fatal("restored rows differ")
		}
		media, err := target.MediaItems(ctx, []string{image.ID, audio.ID})
		if err != nil || len(media) != 2 || !reflect.DeepEqual(media[0].Notes, imageNotes) || media[1].DurationMS != 1234 {
			t.Fatal(media, err)
		}
		assertRecordCount(t, target, 0, "deleted_posts", "post_lists", "post_updates")
		assertRecordCount(t, target, 1, "fts_files WHERE fts_files MATCH 'annotation'", "fts_files WHERE fts_files MATCH 'extractable'", "files WHERE source_id='poster'")
		count := 0
		if target == s {
			count = 1
		}
		assertRecordCount(t, target, count, "connections", "settings", "mcp_keys", "index_entries", "text_chunks", "vec_qwen3_06b")
		if target == s {
			assertRecordCount(t, target, 1, "index_entries JOIN posts ON posts.pk=index_entries.post_id WHERE posts.id='"+unchanged.ID+"'")
		}
		if err := target.RestoreMedia(ctx, got, func(f filestore.File) (io.ReadCloser, error) {
			t.Errorf("unexpected blob read: %s", f.ID)
			return nil, io.ErrUnexpectedEOF
		}, nil); err != nil {
			t.Fatal(err)
		}
	}
}

func TestIgnoreMarkersStayLocalThroughRestore(t *testing.T) {
	ctx := t.Context()
	s := testLibrary(t)
	author := testAuthor(t, s)
	post, err := s.CreatePost(ctx, author.ID, NewPost{Title: "Archived"})
	if err != nil {
		t.Fatal(err)
	}
	archiveOriginal(t, s, post, "saved")
	filename, records := buildSnapshot(t, s, nil)
	if _, err := s.DeletePosts(ctx, []string{post.ID}); err != nil {
		t.Fatal(err)
	}
	// The second author is absent from the snapshot. Only the first author's
	// unsaved entry should still be ignored after restoring the saved post.
	testAuthor(t, s)
	if err := s.db.RestoreSnapshot(ctx, filename, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO post_lists SELECT pk,1000 FROM authors;
			INSERT INTO app_state SELECT 'listGap:'||pk,'500' FROM authors;
			WITH ids(id) AS (VALUES('saved'),('pending'))
			INSERT INTO app_state SELECT 'ignored:'||a.pk||':'||ids.id,a.pk||':'||a.platform_id
			FROM authors a CROSS JOIN ids`)
		if err != nil {
			return err
		}
		return RestoreSnapshot(ctx, tx, records)
	}); err != nil {
		t.Fatal(err)
	}
	assertRecordCount(t, s, 1, "app_state WHERE key GLOB 'ignored:*'", "app_state WHERE key GLOB 'ignored:*:pending'")
	assertRecordCount(t, s, 0, "app_state WHERE key GLOB 'listGap:*'")
	if !reflect.DeepEqual(records, snapshotRecords(t, s)) {
		t.Fatal("local ignore markers changed snapshot contents")
	}
	if err := s.Delete(ctx, "author", author.ID); err != nil {
		t.Fatal(err)
	}
	assertRecordCount(t, s, 0, "app_state WHERE key GLOB 'ignored:*'")
}

func TestSnapshotSelectionValidationAndFailedRestore(t *testing.T) {
	s := testLibrary(t)
	ctx := t.Context()
	a, b := testAuthor(t, s), testAuthor(t, s)
	for _, scope := range []string{"home", "author:" + a.ID} {
		if err := s.SaveView(ctx, scope, json.RawMessage(`{"authorIds":["`+a.ID+`","`+b.ID+`"]}`)); err != nil {
			t.Fatal(err)
		}
	}
	filename, selected := buildSnapshot(t, s, []string{a.ID})
	for _, r := range selected {
		if r.ID == b.ID {
			t.Fatal("unselected author included")
		}
	}
	if err := store.ReadSnapshot(ctx, filename, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRow("SELECT count(*) FROM view_prefs WHERE instr(value,?)>0", b.ID).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Fatal("excluded author referenced in settings")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f := snapshotFile(t, s, a.ID, "", "avatar.png", "image", "valid")
	name, _ := f.Path(a.ID, "")
	if err := s.root.WriteFile(name, []byte("older"), 0600); err != nil {
		t.Fatal(err)
	}
	err := s.RestoreMedia(ctx, []SnapshotRecord{{Kind: "author", ID: a.ID, AuthorID: a.ID, Files: []filestore.File{f}}}, func(f filestore.File) (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("wrong")), nil }, nil)
	if err == nil {
		t.Fatal("invalid checksum accepted")
	}
	if got, err := s.root.ReadFile(name); err != nil || string(got) != "older" {
		t.Fatalf("failed restore replaced original %q %v", got, err)
	}
}

func TestSnapshotRestoreEditedPostKeepsViewWindow(t *testing.T) {
	s, ctx := testLibrary(t), t.Context()
	a := testAuthor(t, s)
	p, err := s.CreatePost(ctx, a.ID, NewPost{Title: "Original"})
	if err != nil {
		t.Fatal(err)
	}
	filename, records := buildSnapshot(t, s, nil)
	if err = s.SaveView(ctx, "home", json.RawMessage(`{"test":true}`)); err != nil {
		t.Fatal(err)
	}
	if err = s.RecordView(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.UpdatePost(ctx, p.ID, PostPatch{Revision: p.Revision, Title: new("Modified")}); err != nil {
		t.Fatal(err)
	}
	if err = s.RestoreMedia(ctx, records, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err = s.db.RestoreSnapshot(ctx, filename, func(tx *sql.Tx) error { return RestoreSnapshot(ctx, tx, records) }); err != nil {
		t.Fatal(err)
	}
	if err = s.RecordView(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	assertRecordCount(t, s, 1, "activity_days WHERE views=1", "fts_posts WHERE fts_posts MATCH 'original'")
	assertRecordCount(t, s, 0, "fts_posts WHERE fts_posts MATCH 'modified'", "view_prefs")
}

func TestSnapshotCanonicalViews(t *testing.T) {
	ctx, s := t.Context(), testLibrary(t)
	save := func(v string) SnapshotRecord {
		t.Helper()
		if err := s.SaveView(ctx, "home", json.RawMessage(v)); err != nil {
			t.Fatal(err)
		}
		return snapshotRecords(t, s)[0]
	}
	a := save(`{"columns":3, "other":{"value":1234567890123456789,"enabled":true}}`)
	b := save(`{"other":{"enabled":true,"value":1234567890123456789},"columns":3}`)
	if a.Digest() != b.Digest() || a.Digest() == save(`{"columns":3,"other":{"value":1234567890123456788,"enabled":true}}`).Digest() {
		t.Fatal("preference key order or precision changed")
	}
}

func TestSnapshotMigration(t *testing.T) {
	ctx := t.Context()
	s := testLibrary(t)
	testAuthor(t, s)
	filename, want := buildSnapshot(t, s, nil)
	exec := func(query string) {
		t.Helper()
		db, err := sql.Open("sqlite3", filename)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	exec("UPDATE snapshot_meta SET version='0.0.0'; CREATE TABLE legacy(value TEXT)")
	if err := CheckSnapshotVersion(ctx, filename); err != nil {
		t.Fatal(err)
	}
	m := snapshotMigration
	m.Minimum = "0.0.1"
	files := fstest.MapFS{
		"migration/v0.0.1-rc.1.sql": {Data: []byte("ALTER TABLE legacy RENAME TO intermediate")},
	}
	m.Scripts = files
	before, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	var got []SnapshotRecord
	visit := func(r SnapshotRecord) error { got = append(got, r); return nil }
	for _, tt := range []struct{ sql, reason string }{
		{"", "no migration path"},
		{"DROP TABLE legacy", "v0.0.1.sql"},
		{"SELECT 1", "schema"},
		{"DROP TABLE intermediate; UPDATE authors SET name=''", "validate snapshot"},
	} {
		if tt.sql != "" {
			files["migration/v0.0.1.sql"] = &fstest.MapFile{Data: []byte(tt.sql)}
		}
		err := readSnapshot(ctx, filename, m, visit)
		if !errors.Is(err, ErrSnapshotVersion) || !strings.Contains(err.Error(), tt.reason) {
			t.Fatalf("expected %s: %v", tt.reason, err)
		}
		if after, err := os.ReadFile(filename); err != nil || !bytes.Equal(before, after) || len(got) != 0 {
			t.Fatalf("published failed trial: %v", err)
		}
	}
	files["migration/v0.0.1.sql"] = &fstest.MapFile{Data: []byte("DROP TABLE intermediate")}
	exec("CREATE TRIGGER trap AFTER UPDATE ON snapshot_meta BEGIN DELETE FROM authors; END")
	if err := readSnapshot(ctx, filename, m, visit); err == nil || !strings.Contains(err.Error(), "before migration") {
		t.Fatalf("accepted trigger: %v", err)
	}
	exec("DROP TRIGGER trap")
	if err := readSnapshot(ctx, filename, m, visit); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("migrated records differ: %v", err)
	}
	if err := store.ReadSnapshot(ctx, filename, func(tx *sql.Tx) error {
		var version string
		if err := tx.QueryRow(m.ReadVersion).Scan(&version); err != nil {
			return err
		}
		if version != m.Minimum {
			t.Errorf("stored version %s", version)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	got = nil
	if err := readSnapshot(ctx, filename, m, visit); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("reopen: %v", err)
	}
}

func TestSnapshotVersion(t *testing.T) {
	for _, tc := range []struct {
		version, minimum string
		migrate          bool
	}{
		{"0.0.0", "", false},
		{"1.10.0", "", false},
		{"1.9.0", "1.10.0", true},
		{"1.10.0-rc.2", "1.10.0", true},
		{"1.10.0", "1.10.0", false},
		{"1.10.0", "1.9.0", false},
	} {
		m := snapshotMigration
		m.Minimum = tc.minimum
		if m.NeedsMigration(tc.version) != tc.migrate {
			t.Fatalf("snapshot %q, minimum %q: expected migrate=%t", tc.version, tc.minimum, tc.migrate)
		}
	}
	s := testLibrary(t)
	testAuthor(t, s)
	path, _ := buildSnapshot(t, s, nil)
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Read an older, structurally compatible database through the production
	// entry point so a routine program update cannot invalidate backups.
	if minSnapshotVersion == "" {
		if _, err := db.Exec("UPDATE snapshot_meta SET version='0.0.0'"); err != nil {
			t.Fatal(err)
		}
		if err := ReadSnapshot(t.Context(), path, func(SnapshotRecord) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct{ query, reason string }{
		{"UPDATE snapshot_meta SET version='invalid'", "invalid snapshot version"},
		{"UPDATE snapshot_meta SET version=''", "invalid snapshot version"},
		{"UPDATE snapshot_meta SET version='999.0.0'; CREATE TABLE newer(id INTEGER)", "please update PostPock"},
		{"DROP TABLE newer; UPDATE snapshot_meta SET version='0.0.1'; INSERT INTO snapshot_meta VALUES('0.0.1')", "read snapshot version"},
		{"DELETE FROM snapshot_meta WHERE rowid=2; UPDATE snapshot_meta SET version='" + postpock.Version() + "'; CREATE TABLE extra(id INTEGER)", "schema"},
		{"DROP TABLE extra; UPDATE authors SET platform_id='missing'", "reference"},
		{"UPDATE authors SET platform_id='x',name=''", "validate"},
	} {
		if _, err := db.Exec(tt.query); err != nil {
			t.Fatal(err)
		}
		err := ReadSnapshot(t.Context(), path, func(SnapshotRecord) error { return nil })
		if strings.Contains(tt.reason, "version") || strings.Contains(tt.reason, "update PostPock") {
			if !errors.Is(err, ErrSnapshotVersion) || !errors.Is(CheckSnapshotVersion(t.Context(), path), ErrSnapshotVersion) {
				t.Fatalf("wrong version error: %v", err)
			}
		}
		if err == nil || !strings.Contains(err.Error(), tt.reason) {
			t.Fatal(tt.query, err)
		}
	}
}
