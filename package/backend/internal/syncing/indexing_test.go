package syncing

import (
	"bytes"
	"context"
	"database/sql"
	"image"
	"image/png"
	"strings"
	"sync"
	"testing"
	"time"

	"postpock/internal/content"
	"postpock/internal/indexing"
	"postpock/internal/library"
	"postpock/internal/models"
	"postpock/internal/tasks"
)

// Only the native model boundary is replaced. Block the first inference to
// observe whether article files have become visible at the right stage.
type delayedModel struct {
	once    sync.Once
	entered chan struct{}
	resume  chan struct{}
}

func (d *delayedModel) Current(kind string) models.Spec {
	id := "qwen3_06b"
	if kind == "image" {
		id = "siglip2_224"
	}
	return models.Spec{Kind: kind, ID: id, Dimension: 4}
}

func (d *delayedModel) WithCurrent(_ []models.Spec, fn func() error) error { return fn() }

func (d *delayedModel) Tokens(_ context.Context, _ models.Spec, text string) ([]int, error) {
	ids := make([]int, len(text))
	for i, v := range []byte(text) {
		ids[i] = int(v)
	}
	return ids, nil
}

func (d *delayedModel) Decode(_ context.Context, _ models.Spec, ids []int) (string, error) {
	b := make([]byte, len(ids))
	for i, v := range ids {
		b[i] = byte(v)
	}
	return string(b), nil
}

func (d *delayedModel) Encode(ctx context.Context, _ models.Spec, in models.Input) ([]float32, error) {
	d.once.Do(func() {
		close(d.entered)
		select {
		case <-d.resume:
		case <-ctx.Done():
		}
	})
	return []float32{1, 0, 0, 0}, ctx.Err()
}

func (f *fixture) enableIndex(t *testing.T) *delayedModel {
	t.Helper()
	d := &delayedModel{entered: make(chan struct{}), resume: make(chan struct{})}
	f.Index = indexing.New(f.db, f.root, f.gate, f.queue, f.bus, d)
	f.files.Index = f.Index
	options := indexing.Options{Text: true, Image: true, Files: true}
	_, err := f.Index.Update(t.Context(), indexing.Patch{OnCreate: &options, OnSync: &options})
	must(t, err)
	return d
}

func (d *delayedModel) wait(t *testing.T) {
	t.Helper()
	select {
	case <-d.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("inference never started")
	}
}

func TestSyncPublishesOneIndexJobAfterBatch(t *testing.T) {
	f := setup(t, 3)
	model := f.enableIndex(t)
	f.remote.pictures.Store(true)
	expect(t, f.check(t), tasks.Done, "unsynced", 3)
	expect(t, f.run(t, false, false), tasks.Done, "saved", 3)
	model.wait(t)
	stats, err := f.Index.Stats(t.Context())
	must(t, err)
	if stats.Total != 3 || stats.Files != 3 || stats.Indexed != 0 || stats.IndexedFiles != 0 {
		t.Fatalf("early commit: %+v", stats)
	}
	list := f.queue.List()
	if len(list) != 3 || list[0].Type != "index" || list[0].Total != 6 {
		t.Fatalf("jobs %+v", list)
	}
	close(model.resume)
	expect(t, f.await(t, list[0].ID), tasks.Done, "indexed", 6)
	stats, err = f.Index.Stats(t.Context())
	must(t, err)
	if stats.Indexed != 3 || stats.IndexedFiles != 3 || stats.Pending != 0 {
		t.Fatalf("coverage %+v", stats)
	}
}

func TestUploadWaitsForIndexAndRecoversWithoutModel(t *testing.T) {
	for _, scenario := range []string{"complete", "skip", "shutdown", "rename"} {
		t.Run(scenario, func(t *testing.T) {
			f := setup(t, 0)
			model := f.enableIndex(t)
			ctx := t.Context()
			var buf bytes.Buffer
			must(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 3, 3))))
			pic, err := f.files.Upload(ctx, "photo.png", &buf)
			must(t, err)
			doc, err := f.files.Upload(ctx, "words.txt", strings.NewReader("罕见的秋色"))
			must(t, err)
			job, err := f.files.Create(ctx, f.id, library.NewPost{Title: "My upload", Body: content.Body{
				{Type: "image", FileID: pic.ID}, {Type: "file", FileID: doc.ID},
			}})
			must(t, err)
			model.wait(t)
			if _, err := f.lib.Post(ctx, job.PostID); err != library.ErrNotFound {
				t.Fatalf("published before inference: %v", err)
			}
			switch scenario {
			case "complete":
				close(model.resume)
			case "rename":
				_, err := f.lib.SaveAuthor(ctx, f.id, false, library.AuthorInput{Name: new("New Author")}, nil)
				must(t, err)
				close(model.resume)
			case "skip":
				must(t, f.queue.Cancel(job.TaskID))
			case "shutdown":
				f.close()
				f.open(t)
				model = f.enableIndex(t)
				close(model.resume)
				must(t, f.files.Start(ctx))
				jobs := f.queue.List()
				if len(jobs) != 1 || jobs[0].PostID != job.PostID {
					t.Fatalf("recovery %+v", jobs)
				}
				job.TaskID = jobs[0].ID
			}
			expect(t, f.await(t, job.TaskID), tasks.Done, "saved", 1)
			p, err := f.lib.Post(ctx, job.PostID)
			must(t, err)
			if len(p.Files) != 2 {
				t.Fatalf("missing upload %+v", p)
			}
			f.search(t, "罕见", "file", 1)
			if scenario == "rename" {
				jobs := f.queue.List()
				if len(jobs) != 2 {
					t.Fatalf("resubmitted jobs %+v", jobs)
				}
				for _, job := range jobs {
					if job.Type == "index" {
						expect(t, f.await(t, job.ID), tasks.Done, "indexed", 1)
					}
				}
			}
			stats, err := f.Index.Stats(ctx)
			must(t, err)
			if scenario == "complete" || scenario == "rename" {
				if stats.Indexed != 1 || stats.IndexedFiles != 2 {
					t.Fatalf("coverage %+v", stats)
				}
				must(t, f.db.Read(ctx, func(tx *sql.Tx) error {
					var text, images int
					err := tx.QueryRow("SELECT (SELECT count(*) FROM vec_qwen3_06b),(SELECT count(*) FROM vec_siglip2_224)").Scan(&text, &images)
					if text != 3 || images != 1 {
						t.Errorf("vectors: %d %d", text, images)
					}
					return err
				}))
			} else if stats.Unindexed != 1 || stats.IndexedFiles != 0 || stats.LastIndexedAt != nil {
				t.Fatalf("unexpected inference %+v", stats)
			}
			if scenario == "shutdown" {
				select {
				case <-model.entered:
					t.Fatal("recovery re-ran inference")
				default:
				}
			}
		})
	}
}
