package indexing

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/oklog/ulid/v2"

	"postpock/internal/content"
	"postpock/internal/filestore"
	"postpock/internal/library"
	"postpock/internal/media"
	"postpock/internal/models"
	"postpock/internal/tasks"
)

func moviePost(t *testing.T, s *Service, lib *library.Service) (string, string) {
	t.Helper()
	id := "post_" + ulid.Make().String()
	video, err := filestore.New("test.mp4")
	check(t, err)
	video.Kind, video.DurationMS = "video", 2000
	path, err := video.Path(testAuthor, id)
	check(t, err)
	check(t, s.root.MkdirAll(filepath.Dir(path), 0700))
	check(t, s.root.WriteFile(path, []byte("test video"), 0600))
	input := library.NewPost{Title: "Video", Body: content.Body{{Type: "file", FileID: video.ID}}}
	edit, err := lib.PreparePost(t.Context(), id, testAuthor, input.Patch(), []filestore.File{video})
	check(t, err)
	_, err = lib.SavePost(t.Context(), edit, "")
	check(t, err)
	return id, video.ID
}

func testFrames(calls *[]int64) func(context.Context, *os.File, media.Info, *int64) ([]byte, []byte, error) {
	return func(ctx context.Context, f *os.File, info media.Info, at *int64) ([]byte, []byte, error) {
		if info.DurationMS != 2000 {
			return nil, nil, media.ErrNoPreview
		}
		ms := int64(-1)
		var thumb []byte
		if at != nil {
			ms = *at
			thumb = []byte{1, byte(ms)}
		}
		*calls = append(*calls, ms)
		return []byte("image"), thumb, nil
	}
}

func TestVideoFileIndexLifecycle(t *testing.T) {
	s, lib, provider := testIndex(t)
	ctx := t.Context()
	post, id := moviePost(t, s, lib)
	image := provider.image
	var frames []int64
	s.frames = testFrames(&frames)
	run := func(in Request, count int) {
		t.Helper()
		job, err := s.Submit(ctx, in)
		check(t, err)
		if job.Accepted != count || job.Unavailable != 0 {
			t.Fatalf("submission %+v", job)
		}
		if count != 0 {
			v := waitJob(t, s, job.TaskID, tasks.Done)
			if v.Result[indexed] != int64(count) {
				t.Fatalf("job %+v", v)
			}
		}
	}
	status := func(want string, pending int) {
		t.Helper()
		files, err := s.Files(ctx, post)
		check(t, err)
		stats, err := s.Stats(ctx)
		check(t, err)
		posts, err := s.Posts(ctx, "", "", true)
		check(t, err)
		items, err := lib.MediaItems(ctx, []string{id})
		check(t, err)
		s.ResolveMedia(&items[0])
		if len(files) != 1 || files[0].Status != want || items[0].IndexStatus != want || stats.Pending != pending ||
			stats.Files != posts[0].Files || stats.IndexedFiles != posts[0].IndexedFiles || posts[0].Text.Status != indexed ||
			(pending == 0 && posts[0].Status != indexed) || (pending > 0 && posts[0].Status != stale) {
			t.Fatalf("want %s, %d pending: %+v / %+v / %+v / %+v", want, pending, files, stats, posts, items)
		}
	}
	counts := func(wantNotes, wantFrames int) {
		t.Helper()
		check(t, lib.Read(ctx, func(tx *sql.Tx) error {
			var notes, images, vectors, files int
			err := tx.QueryRow(`SELECT (SELECT count(*) FROM text_chunks WHERE field=3),
				(SELECT count(*) FROM image_sources),(SELECT count(*) FROM vec_siglip2_224),
				(SELECT count(*) FROM text_chunks WHERE field=4)`).Scan(&notes, &images, &vectors, &files)
			if notes != wantNotes || images != wantFrames || vectors != wantFrames || files != 1 {
				t.Errorf("notes=%d images=%d vectors=%d filenames=%d", notes, images, vectors, files)
			}
			return err
		}))
	}
	single := Request{FileIDs: []string{id}}
	provider.image = models.Spec{}
	run(Request{All: true}, 1)
	status(none, 0)
	provider.image = image
	status(stale, 1)
	provider.image = models.Spec{}
	notes := []library.Note{{Text: "opening", AtMS: new(int64(0))}, {Title: "scene", AtMS: new(int64(800))}, {Text: "duplicate time", AtMS: new(int64(800))}}
	_, err := lib.SaveNotes(ctx, id, notes)
	check(t, err)
	status(stale, 1)
	run(single, 1)
	status(indexed, 0)
	counts(3, 0)
	if len(frames) != 0 {
		t.Fatal(frames)
	}
	provider.image = image
	status(stale, 1)
	run(single, 1)
	status(indexed, 0)
	counts(3, 3)
	if !slices.Equal(frames, []int64{-1, 0, 800}) {
		t.Fatal(frames)
	}
	thumb, err := lib.FrameThumbnail(ctx, id, 0)
	check(t, err)
	if !bytes.Equal(thumb, []byte{1, 0}) {
		t.Fatal(thumb)
	}
	// Force rebuilding only the article, keeping its attachment's independent chunks.
	run(Request{PostIDs: []string{post}, Files: new(false), Reindex: true}, 1)
	counts(3, 3)
	notes[0].Text = "new opening"
	_, err = lib.SaveNotes(ctx, id, notes)
	check(t, err)
	status(stale, 1)
	run(single, 1)
	if len(frames) != 3 {
		t.Fatal("re-encoded unchanged frames", frames)
	}
	notes = append(notes, library.Note{AtMS: new(int64(1999)), Text: "end"})
	_, err = lib.SaveNotes(ctx, id, notes)
	check(t, err)
	run(single, 2)
	status(indexed, 0)
	if !slices.Equal(frames, []int64{-1, 0, 800, 1999}) {
		t.Fatal(frames)
	}
	provider.image = models.Spec{Kind: "image", ID: "siglip2_base"}
	status(stale, 1)
	provider.image = models.Spec{}
	status(indexed, 0)
	provider.image = image
	status(indexed, 0)
	undo, err := lib.DeletePosts(ctx, []string{post})
	check(t, err)
	if _, err = lib.FrameThumbnail(ctx, id, 0); !errors.Is(err, library.ErrNotFound) {
		t.Fatal(err)
	}
	_, err = lib.RestorePosts(ctx, undo.Token)
	check(t, err)
	status(indexed, 0)
	counts(4, 4)
	if got, err := lib.FrameThumbnail(ctx, id, 0); err != nil || !bytes.Equal(got, thumb) {
		t.Fatal(got, err)
	}
	_, err = lib.SaveNotes(ctx, id, []library.Note{})
	check(t, err)
	status(indexed, 0)
	counts(0, 1)
	if _, err = lib.FrameThumbnail(ctx, id, 0); !errors.Is(err, library.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestVideoEditDuringInference(t *testing.T) {
	s, lib, provider := testIndex(t)
	ctx := t.Context()
	post, id := moviePost(t, s, lib)
	var frames []int64
	s.frames = testFrames(&frames)
	save := func(ms int64) {
		_, err := lib.SaveNotes(ctx, id, []library.Note{{AtMS: &ms, Text: "caption"}})
		check(t, err)
	}
	save(0)
	entered, resume := provider.block(t)
	in := Request{FileIDs: []string{id}, Text: new(false)}
	a, err := s.Submit(ctx, in)
	check(t, err)
	entered()
	save(550)
	b, err := s.Submit(ctx, in)
	resume()
	check(t, err)
	if b.Skipped != 1 || b.Accepted != 0 {
		t.Fatal(b)
	}
	waitJob(t, s, a.TaskID, tasks.Done)
	files, err := s.Files(ctx, post)
	check(t, err)
	if files[0].Image.Status != indexed || files[0].Text.Status != stale {
		t.Fatalf("wrong status %+v", files)
	}
	if _, err := lib.FrameThumbnail(ctx, id, 0); !errors.Is(err, library.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := lib.FrameThumbnail(ctx, id, 550); err != nil {
		t.Fatal(err)
	}
}
