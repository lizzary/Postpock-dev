package indexing

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/oklog/ulid/v2"

	"postpock/internal/content"
	"postpock/internal/events"
	"postpock/internal/filestore"
	"postpock/internal/library"
	"postpock/internal/media"
	"postpock/internal/models"
	"postpock/internal/store"
	"postpock/internal/tasks"
	"postpock/internal/workspace"
)

const testAuthor = "author_01ARZ3NDEKTSV4RRFFQ69G5FAV"

// Byte tokens deliberately split UTF-8 characters. The fixture exercises
// production gating, scheduler, revision checks and SQLite vector storage.
type fakeProvider struct {
	mu          sync.Mutex
	text, image models.Spec
	calls       []string
	entered     chan struct{}
	resume      chan struct{}
}

func (f *fakeProvider) Current(kind string) models.Spec {
	f.mu.Lock()
	defer f.mu.Unlock()
	if kind == "image" {
		return f.image
	}
	return f.text
}

func (f *fakeProvider) switchText(s models.Spec) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.text = s
}

func (f *fakeProvider) WithCurrent(specs []models.Spec, fn func() error) error {
	for _, s := range specs {
		if f.Current(s.Kind) != s {
			return models.ErrGone
		}
	}
	return fn()
}

func (*fakeProvider) Tokens(_ context.Context, _ models.Spec, text string) ([]int, error) {
	b := []byte(strings.Join(strings.Fields(text), " "))
	ids := make([]int, len(b))
	for i, v := range b {
		ids[i] = int(v)
	}
	return ids, nil
}

func (*fakeProvider) Decode(_ context.Context, _ models.Spec, ids []int) (string, error) {
	b := make([]byte, len(ids))
	for i, v := range ids {
		b[i] = byte(v)
	}
	return string(b), nil
}

func (f *fakeProvider) Encode(ctx context.Context, spec models.Spec, in models.Input) ([]float32, error) {
	if in.Image != nil {
		data, err := io.ReadAll(in.Image)
		if err != nil || len(data) == 0 {
			return nil, errors.New("empty image")
		}
		in.Text = "image"
	}
	f.mu.Lock()
	f.calls = append(f.calls, in.Text)
	entered, resume := f.entered, f.resume
	f.entered = nil
	f.mu.Unlock()
	if entered != nil {
		close(entered)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-resume:
		}
	}
	if f.Current(spec.Kind) != spec {
		return nil, models.ErrGone
	}
	return []float32{0, 1, 0, 0}, nil
}

func (f *fakeProvider) block(t *testing.T) (func(), func()) {
	entered, resume := make(chan struct{}), make(chan struct{})
	f.mu.Lock()
	f.entered, f.resume = entered, resume
	f.mu.Unlock()
	return func() {
		t.Helper()
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			t.Fatal("inference did not start")
		}
	}, func() { close(resume) }
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func testIndex(t *testing.T) (*Service, *library.Service, *fakeProvider) {
	t.Helper()
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	check(t, err)
	db, err := store.Open(t.Context(), filepath.Join(dir, "test.db"), 2)
	check(t, err)
	bus := new(events.Bus)
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	queue := tasks.New(2, bus, log)
	lib := library.New(db, root, bus, log)
	f := &fakeProvider{text: models.Spec{ID: "qwen3_06b_int8", Kind: "text", Dimension: 4}, image: models.Spec{ID: "siglip2_224", Kind: "image", Dimension: 4}}
	s := New(db, root, workspace.NewGate(), queue, bus, f)
	t.Cleanup(func() {
		queue.Shutdown(context.Background())
		lib.Wait()
		db.Close()
		root.Close()
	})
	_, err = lib.SaveAuthor(t.Context(), testAuthor, true, library.AuthorInput{Name: new("Alice"), PlatformID: new("fanbox")}, nil)
	check(t, err)
	return s, lib, f
}

func create(t *testing.T, lib *library.Service, title string) library.Post {
	t.Helper()
	input := library.NewPost{Title: title, Body: content.Body{{Type: "paragraph", Runs: []content.Run{{Text: "海辺の夕焼け"}}}}}
	e, err := lib.PreparePost(t.Context(), "post_"+ulid.Make().String(), testAuthor, input.Patch(), nil)
	check(t, err)
	p, err := lib.SavePost(t.Context(), e, "")
	check(t, err)
	return p
}

func waitJob(t *testing.T, s *Service, id, state string) tasks.View {
	t.Helper()
	end := time.Now().Add(10 * time.Second)
	for time.Now().Before(end) {
		for _, v := range s.queue.List() {
			if v.ID == id && v.Finished != nil {
				if v.State != state {
					t.Fatalf("expected %s, got %+v", state, v)
				}
				return v
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timeout waiting for %q: %+v", id, s.queue.List())
	return tasks.View{}
}

type unavailableGPU struct{ *fakeProvider }

func (unavailableGPU) Encode(context.Context, models.Spec, models.Input) ([]float32, error) {
	return nil, models.ErrGPU
}

func TestGPUFailureStopsIndex(t *testing.T) {
	s, lib, provider := testIndex(t)
	s.models = unavailableGPU{provider}
	p := create(t, lib, "GPU")
	job, err := s.Submit(t.Context(), Request{PostIDs: []string{p.ID}})
	check(t, err)
	v := waitJob(t, s, job.TaskID, tasks.Failed)
	if v.Error != "gpuUnavailable" || s.Queued(p.ID) || len(provider.calls) != 0 {
		t.Fatal(v)
	}
}

func TestGPUFailureStillCommitsUpload(t *testing.T) {
	s, lib, provider := testIndex(t)
	s.models = unavailableGPU{provider}
	_, err := s.Update(t.Context(), Patch{OnCreate: &Options{Text: true}})
	check(t, err)
	id := "post_" + ulid.Make().String()
	edit, err := lib.PreparePost(t.Context(), id, testAuthor, library.NewPost{Title: "Unsaved draft"}.Patch(), nil)
	check(t, err)
	job, err := s.queue.Submit(tasks.Job{Type: "ingest", Run: func(ctx context.Context, task *tasks.Task) (tasks.Result, error) {
		err := s.Ingest(ctx, task, edit, nil, nil, func() error {
			_, err := lib.SavePost(ctx, edit, "")
			return err
		})
		if errors.Is(err, models.ErrGPU) {
			return nil, tasks.Fail("gpuUnavailable", err)
		}
		return nil, err
	}})
	check(t, err)
	if v := waitJob(t, s, job, tasks.Failed); v.Error != "gpuUnavailable" {
		t.Fatal(v)
	}
	p, err := lib.Post(t.Context(), id)
	check(t, err)
	if p.Title != "Unsaved draft" {
		t.Fatal(p.Title)
	}
	check(t, lib.Read(t.Context(), func(tx *sql.Tx) error {
		var reason string
		if err := tx.QueryRow("SELECT reason FROM index_entries WHERE status='failed'").Scan(&reason); err != nil {
			return err
		}
		if reason != "gpuUnavailable" {
			t.Fatal(reason)
		}
		return nil
	}))
}

type brokenModel struct{ *fakeProvider }

func (brokenModel) Encode(context.Context, models.Spec, models.Input) ([]float32, error) {
	return nil, errors.New("inference failed")
}

func TestImportKeepsProtectedDocument(t *testing.T) {
	s, lib, provider := testIndex(t)
	ctx := t.Context()
	_, err := s.Update(ctx, Patch{OnCreate: &Options{Text: true, Files: true}})
	check(t, err)
	run := func() (string, error) {
		id := "post_" + ulid.Make().String()
		doc, err := filestore.New("essay.pdf")
		check(t, err)
		doc.Kind = "attachment"
		input := library.NewPost{Title: "Article", Body: content.Body{{Type: "file", FileID: doc.ID}}}
		files := []filestore.File{doc}
		edit, err := lib.PreparePost(ctx, id, testAuthor, input.Patch(), files)
		check(t, err)
		edit.Documents[doc.ID] = &filestore.Document{Reason: "encrypted"}
		return id, s.Import(ctx, edit, files, nil, func() error {
			_, err := lib.SavePost(ctx, edit, "")
			return err
		})
	}
	id, err := run()
	check(t, err)
	files, err := s.Files(ctx, id)
	check(t, err)
	if len(files) != 1 || files[0].Status != failed || files[0].Reason != "encrypted" {
		t.Fatalf("files %+v", files)
	}
	posts, err := s.Posts(ctx, "", "", false)
	check(t, err)
	if len(posts) != 1 || posts[0].Text.Status != indexed || len(provider.calls) == 0 {
		t.Fatalf("the post itself is not indexed: %+v", posts)
	}
	// A model that fails is another matter: nothing is saved, and the import can be repeated.
	s.models = brokenModel{provider}
	if id, err = run(); err == nil || err.Error() != "inference" {
		t.Fatal(err)
	}
	if _, err := lib.Post(ctx, id); !errors.Is(err, library.ErrNotFound) {
		t.Fatal("saved despite the failure", err)
	}
}

func TestImportKeepsVideoWithoutFrame(t *testing.T) {
	s, lib, _ := testIndex(t)
	ctx := t.Context()
	_, err := s.Update(ctx, Patch{OnCreate: &Options{Image: true, Files: true}})
	check(t, err)
	s.frames = func(context.Context, *os.File, media.Info, *int64) ([]byte, []byte, error) {
		return nil, nil, media.ErrNoPreview
	}
	id := "post_" + ulid.Make().String()
	video, err := filestore.New("damaged.mp4")
	check(t, err)
	video.Kind, video.DurationMS = "video", 1000
	const staged = "staged.mp4"
	check(t, s.root.WriteFile(staged, []byte("no frame"), 0600))
	files := []filestore.File{video}
	edit, err := lib.PreparePost(ctx, id, testAuthor, library.NewPost{Title: "Article", Body: content.Body{{Type: "video", FileID: video.ID}}}.Patch(), files)
	check(t, err)
	check(t, s.Import(ctx, edit, files, func(filestore.File) string { return staged }, func() error {
		_, err := lib.SavePost(ctx, edit, "")
		return err
	}))
	saved, err := s.Files(ctx, id)
	check(t, err)
	if len(saved) != 1 || saved[0].Status != failed || saved[0].Image.Reason != "frameUnavailable" {
		t.Fatalf("files %+v", saved)
	}
}

func TestChunkBoundaries(t *testing.T) {
	s := &Service{models: &fakeProvider{}}
	prefix := strings.Repeat("a", 210)
	sentence := strings.Repeat("b", 300) + "."
	text := prefix + "\n" + sentence + strings.Repeat("夕焼け", 180)
	var chunks []string
	check(t, s.split(t.Context(), models.Spec{}, text, func(text string) error {
		if text == "" || len(text) > maxTokens || !utf8.ValidString(text) {
			t.Fatalf("bad chunk %q", text)
		}
		chunks = append(chunks, text)
		return nil
	}))
	if len(chunks) < 4 || chunks[0] != prefix || chunks[1] != prefix[:overlap]+"\n"+sentence {
		t.Fatalf("lost boundaries: %#v", chunks)
	}
	for i := 1; i < len(chunks); i++ {
		if !strings.HasPrefix(chunks[i], chunks[i-1][len(chunks[i-1])-overlap:]) {
			t.Fatalf("missing overlap at %d", i)
		}
	}
}

func TestConcurrentEditRequeuesAndOnlyChangedChunksRun(t *testing.T) {
	ctx := t.Context()
	s, lib, f := testIndex(t)
	p := create(t, lib, "Original")
	entered, resume := f.block(t)
	in := Request{PostIDs: []string{p.ID}}
	first, err := s.Submit(ctx, in)
	check(t, err)
	entered()
	dup, err := s.Submit(ctx, in)
	check(t, err)
	if !s.Queued(p.ID) || dup.Skipped != 1 || dup.TaskID != "" {
		t.Fatalf("duplicate %+v", dup)
	}
	edit, err := lib.PreparePost(ctx, p.ID, "", library.PostPatch{Revision: 1, Title: new("Replacement")}, nil)
	check(t, err)
	_, err = lib.SavePost(ctx, edit, "")
	check(t, err)
	resume()
	result := waitJob(t, s, first.TaskID, tasks.Done)
	if result.Result[indexed] != 1 || s.Queued(p.ID) {
		t.Fatalf("result %+v", result)
	}
	check(t, s.db.Read(ctx, func(tx *sql.Tx) error {
		var text string
		var count int
		err := tx.QueryRow(`SELECT count(*),max(CASE WHEN c.field=1 THEN c.text END)
   FROM text_chunks c JOIN vec_qwen3_06b_int8 v ON c.pk=v.rowid JOIN index_entries e ON e.post_id=c.post_id
   WHERE e.text_revision=2`).Scan(&count, &text)
		if count != 2 || text != "Alice\nReplacement" {
			t.Errorf("vectors %d, text %q", count, text)
		}
		return err
	}))
	status := func(want string) {
		t.Helper()
		posts, err := s.Posts(ctx, "fanbox", testAuthor, false)
		check(t, err)
		if len(posts) != 1 || posts[0].Status != want || posts[0].Text.Status != want {
			t.Fatalf("want %s, got %+v", want, posts)
		}
	}
	status(indexed)
	original := f.Current("text")
	f.switchText(models.Spec{ID: "qwen3_06b", Kind: "text", Dimension: 4})
	status(stale)
	f.switchText(original)
	status(indexed)
	_, err = lib.SaveAuthor(ctx, testAuthor, false, library.AuthorInput{Name: new("Bob")}, nil)
	check(t, err)
	status(stale)
	count := len(f.calls)
	job, err := s.Submit(ctx, in)
	check(t, err)
	waitJob(t, s, job.TaskID, tasks.Done)
	if !slices.Equal(f.calls[count:], []string{"Bob\nReplacement"}) {
		t.Fatalf("unexpected embeddings: %v", f.calls[count:])
	}
	status(indexed)
	in.Reindex = true
	job, err = s.Submit(ctx, in)
	check(t, err)
	waitJob(t, s, job.TaskID, tasks.Done)
	if len(f.calls) != count+3 {
		t.Fatal("forced reindex reused old chunks")
	}
}

func TestRemoveRunningAndQueuedPost(t *testing.T) {
	s, lib, f := testIndex(t)
	ctx := t.Context()
	p, q := create(t, lib, "running"), create(t, lib, "queued")
	entered, _ := f.block(t)
	a, err := s.Submit(ctx, Request{PostIDs: []string{p.ID}})
	check(t, err)
	entered()
	b, err := s.Submit(ctx, Request{PostIDs: []string{q.ID}})
	check(t, err)
	_, err = lib.DeletePosts(ctx, []string{q.ID, p.ID})
	check(t, err)
	waitJob(t, s, a.TaskID, tasks.Canceled)
	waitJob(t, s, b.TaskID, tasks.Canceled)
	stats, err := s.Stats(ctx)
	check(t, err)
	if stats.Total != 0 || s.Queued(p.ID) || s.Queued(q.ID) {
		t.Fatalf("deleted work remains %+v", stats)
	}
}

func TestModelGoneDiscardsWork(t *testing.T) {
	ctx := t.Context()
	s, lib, f := testIndex(t)
	p := create(t, lib, "article")
	entered, resume := f.block(t)
	a, err := s.Submit(ctx, Request{All: true})
	check(t, err)
	entered()
	f.switchText(models.Spec{})
	resume()
	v := waitJob(t, s, a.TaskID, tasks.Failed)
	if v.Error != "modelGone" || s.Queued(p.ID) {
		t.Fatalf("result %+v", v)
	}
	a, err = s.Submit(ctx, Request{All: true})
	check(t, err)
	stats, err := s.Stats(ctx)
	check(t, err)
	if a.Unavailable != 1 || stats.Unindexed != 1 || stats.LastIndexedAt != nil {
		t.Fatalf("unexpected state %+v %+v", a, stats)
	}
}

func TestMixedFileSelectionAndAutomaticRetry(t *testing.T) {
	s, lib, f := testIndex(t)
	ctx := t.Context()
	id := "post_" + ulid.Make().String()
	picture, err := filestore.New("picture.png")
	check(t, err)
	picture.Kind = "image"
	doc, err := filestore.New("essay.pdf")
	check(t, err)
	doc.Kind = "attachment"
	movie, err := filestore.New("movie.mp4")
	check(t, err)
	movie.Kind = "video"
	input := library.NewPost{Title: "Article", Body: content.Body{
		{Type: "image", FileID: picture.ID},
		{Type: "file", FileID: doc.ID},
		{Type: "video", FileID: movie.ID},
	}}
	edit, err := lib.PreparePost(ctx, id, testAuthor, input.Patch(), []filestore.File{picture, movie, doc})
	check(t, err)
	edit.Documents[doc.ID] = &filestore.Document{Reason: "encrypted"}
	file, err := picture.Path(testAuthor, id)
	check(t, err)
	check(t, s.root.MkdirAll(filepath.Dir(file), 0700))
	check(t, s.root.WriteFile(file, []byte("image"), 0600))
	_, err = lib.SavePost(ctx, edit, "")
	check(t, err)
	_, err = lib.SaveNotes(ctx, movie.ID, []library.Note{{Text: "remark", AtMS: new(int64(300))}})
	check(t, err)
	f.image = models.Spec{}
	first, err := s.Submit(ctx, Request{FileIDs: []string{movie.ID}})
	check(t, err)
	if first.Accepted != 1 {
		t.Fatalf("noted video %+v", first)
	}
	waitJob(t, s, first.TaskID, tasks.Done)
	if !slices.Equal(f.calls, []string{"remark"}) {
		t.Fatalf("expected only the selected file note: %q", f.calls)
	}
	posts, err := s.Posts(ctx, "", "", false)
	check(t, err)
	if len(posts) != 1 || posts[0].Status != none || posts[0].Files != 3 || posts[0].Parts != nil {
		t.Fatalf("posts %+v", posts)
	}
	detailed, err := s.Posts(ctx, "", testAuthor, true)
	check(t, err)
	parts := detailed[0].Parts
	want := []Part{{picture.ID, "image", none, "", none}, {doc.ID, "attachment", none, none, ""}, {movie.ID, "video", indexed, indexed, ""}}
	if parts == nil || parts.CoverID != picture.ID || parts.Others != 0 || !slices.Equal(parts.Files, want) {
		t.Fatalf("selection list %+v", parts)
	}
	f.image = models.Spec{ID: "siglip2_224", Kind: "image", Dimension: 4}
	second, err := s.Submit(ctx, Request{PostIDs: []string{id}, ExcludeFileIDs: []string{doc.ID, movie.ID}})
	check(t, err)
	if second.Accepted != 2 || second.Skipped != 0 {
		t.Fatalf("second %+v", second)
	}
	waitJob(t, s, second.TaskID, tasks.Done)
	if !slices.Contains(f.calls, "essay.pdf") || f.calls[len(f.calls)-1] != "image" {
		t.Fatal("wrong file selected")
	}
	third, err := s.Submit(ctx, Request{All: true})
	check(t, err)
	result := waitJob(t, s, third.TaskID, tasks.Done)
	if result.Result["failed"] != 2 {
		t.Fatalf("expected failed document and missing video: %+v", result)
	}
	files, err := s.Files(ctx, id)
	check(t, err)
	if len(files) != 3 || files[0].Status != indexed || files[1].Status != failed || files[1].Reason != "encrypted" || files[2].Notes != 1 || files[2].Index != "image" || files[2].Text.Status != indexed || files[2].Image.Reason != "fileUnavailable" {
		t.Fatalf("files %+v", files)
	}
	stats, err := s.Stats(ctx)
	check(t, err)
	if stats.Indexed != 1 || stats.Unindexed != 0 || stats.Files != 3 || stats.IndexedFiles != 1 || stats.Pending != 0 || stats.LastIndexedAt == nil {
		t.Fatalf("coverage %+v", stats)
	}
	auto, err := s.Automatic(ctx, Request{All: true})
	check(t, err)
	if auto.TaskID != "" || auto.Skipped != 5 {
		t.Fatalf("automatically retried failure: %+v", auto)
	}
	retry, err := s.Submit(ctx, Request{All: true})
	check(t, err)
	if retry.Accepted != 2 || retry.Skipped != 3 {
		t.Fatalf("cannot retry manually: %+v", retry)
	}
	waitJob(t, s, retry.TaskID, tasks.Done)
}

func TestRetainedImageReplacementAndUndo(t *testing.T) {
	s, lib, _ := testIndex(t)
	ctx := t.Context()
	id := "post_" + ulid.Make().String()
	pic, err := filestore.New("photo.png")
	check(t, err)
	pic.Kind = "image"
	input := library.NewPost{Title: "Photo", Body: content.Body{{Type: "image", FileID: pic.ID}}}
	e, err := lib.PreparePost(ctx, id, testAuthor, input.Patch(), []filestore.File{pic})
	check(t, err)
	filename, err := pic.Path(testAuthor, id)
	check(t, err)
	check(t, s.root.MkdirAll(filepath.Dir(filename), 0700))
	check(t, s.root.WriteFile(filename, []byte("picture"), 0600))
	post, err := lib.SavePost(ctx, e, "")
	check(t, err)
	submit := func() {
		x, err := s.Submit(ctx, Request{All: true})
		check(t, err)
		waitJob(t, s, x.TaskID, tasks.Done)
	}
	count := func(want int) {
		t.Helper()
		check(t, s.db.Read(ctx, func(tx *sql.Tx) error {
			var rows, entries int
			err := tx.QueryRow("SELECT (SELECT count(*) FROM vec_siglip2_224),(SELECT count(*) FROM index_entries WHERE file_id IS NOT NULL)").Scan(&rows, &entries)
			if rows != want || entries != want {
				t.Errorf("expected %d, got %d vectors %d entries", want, rows, entries)
			}
			return err
		}))
	}
	edit := func(b content.Body) {
		e, err := lib.PreparePost(ctx, id, "", library.PostPatch{Revision: post.Revision, Body: &b}, nil)
		check(t, err)
		post, err = lib.SavePost(ctx, e, "")
		check(t, err)
	}
	submit()
	count(1)
	edit(content.Body{{Type: "file", FileID: pic.ID}})
	count(1)
	undo, err := lib.DeletePosts(ctx, []string{id})
	check(t, err)
	count(0)
	_, err = lib.RestorePosts(ctx, undo.Token)
	check(t, err)
	count(1)
	edit(content.Body{{Type: "linkCard", FileID: pic.ID, Link: &content.Link{URL: "https://example.org"}}})
	count(0)
	edit(input.Body)
	submit()
	count(1)
	edit(content.Body{})
	count(0)
}
