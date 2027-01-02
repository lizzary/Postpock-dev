package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"log/slog"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"postpock/internal/events"
	"postpock/internal/filestore"
	"postpock/internal/ingest"
	"postpock/internal/library"
	"postpock/internal/media"
	"postpock/internal/models"
	"postpock/internal/search"
	"postpock/internal/store"
	"postpock/internal/tasks"
	"postpock/internal/workspace"
)

type queryDatabase struct {
	services Services
	gate     *workspace.Gate
}

func (d queryDatabase) Status() (string, uint64, error) { return "", d.gate.Generation(), nil }
func (d queryDatabase) Switch(ctx context.Context, _ string) error {
	return d.gate.Switch(ctx, func() error { return nil })
}
func (d queryDatabase) Acquire(ctx context.Context) (Services, func(), error) {
	release, err := d.gate.Enter(ctx)
	return d.services, release, err
}

type queryEncoder struct {
	calls  atomic.Int32
	before func(context.Context, models.Spec) error
}

func (*queryEncoder) Current(kind string) models.Spec {
	if kind == "image" {
		return models.Spec{ID: "siglip2_base", Kind: kind, Threshold: .08, PictureThreshold: .66}
	}
	return models.Spec{ID: "qwen3_06b_int8", Kind: kind, Threshold: .43}
}

func (e *queryEncoder) Encode(ctx context.Context, s models.Spec, in models.Input) ([]float32, error) {
	e.calls.Add(1)
	if !in.Query {
		return nil, errors.New("missing search priority")
	}
	if in.Loading != nil {
		in.Loading()
	}
	if e.before != nil {
		if err := e.before(ctx, s); err != nil {
			return nil, err
		}
	}
	if in.Image != nil {
		if _, err := png.Decode(in.Image); err != nil {
			return nil, err
		}
	} else if in.Text == "" {
		return nil, errors.New("empty query")
	}
	return []float32{1, 0, 0, 0}, nil
}

func queryFixture(t *testing.T) (searchSession, *queryEncoder, *ingest.Service) {
	t.Helper()
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	if err := root.MkdirAll(filestore.Uploads, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), filepath.Join(dir, "postpock.db"), 4)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`
		INSERT INTO authors(id,platform_id,name) VALUES('a',1,'Artist');
		INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language)
		    VALUES ('p1',1,'cat','cat',1,1,'[]','en'),('p2',1,'kitten','kitten',2,2,'[]','en');
		INSERT INTO fts_posts(rowid,title,body) SELECT pk,title,'' FROM posts;
		INSERT INTO files(id,author_id,post_id,position,size,role,kind,name,extension)
		    VALUES ('f1',1,1,1,100,'image','image','cat','png'), ('f2',1,2,1,103,'image','image','kitten','png');
		INSERT INTO text_chunks(post_id,field,position,text,hash) VALUES(1,1,1,'cat','a'),(2,1,1,'kitten','b');
		INSERT INTO vec_qwen3_06b_int8(rowid,vector,author_id,field) VALUES
		    (1,vec1_from_json('[1,0,0,0]'),1,1), (2,vec1_from_json('[3,1,0,0]'),1,1);
		INSERT INTO image_sources(pk,file_id) SELECT pk,pk FROM files;
		INSERT INTO vec_siglip2_base(rowid,vector,author_id,field) VALUES
		    (1,vec1_from_json('[1,0,0,0]'),1,0), (2,vec1_from_json('[1,2,0,0]'),1,0);`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	bus := &events.Bus{}
	gate := workspace.NewGate()
	lib := library.New(db, root, bus, slog.Default())
	queue := tasks.New(2, bus, slog.Default())
	t.Cleanup(func() { queue.Shutdown(context.Background()) })
	files := ingest.New(lib, &filestore.Processor{Root: root, Media: media.New(dir), Tasks: queue, Log: slog.Default()}, gate)
	t.Cleanup(files.Close)
	encoder := &queryEncoder{}
	return searchSession{dbs: queryDatabase{Services{ID: db.ID, DB: db, Library: lib, Files: files}, gate}, models: encoder, cache: &search.Cache{}}, encoder, files
}

type queryFrame struct {
	Type, Method, Status, Code        string
	Running                           []string
	HasIndexedPictures                bool
	Total                             int
	Platforms                         []library.Platform
	Posts, Images, Authors, Favorites []struct{ ID, DatabaseID, PlatformID string }
	Files                             struct{ IDs []string }
}

func runQuery(t *testing.T, s searchSession, in search.WordQuery) []queryFrame {
	t.Helper()
	q, err := in.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequestWithContext(t.Context(), "POST", origin+"/api/search", nil)
	w := httptest.NewRecorder()
	s.stream(&response{ResponseWriter: w}, r, in, q)
	d := json.NewDecoder(w.Body)
	var frames []queryFrame
	for {
		var f queryFrame
		if err := d.Decode(&f); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		frames = append(frames, f)
	}
	if len(frames) < 2 || frames[0].Type != "start" || frames[len(frames)-1].Type != "end" || !w.Flushed {
		t.Fatal(frames)
	}
	return frames
}

func TestQueryStreamWithUploadedPicture(t *testing.T) {
	s, e, files := queryFixture(t)
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	upload, err := files.Upload(t.Context(), "picture.png", &data)
	if err != nil {
		t.Fatal(err)
	}
	query := search.WordQuery{Text: "cat", Fuzzy: true, Fields: []string{"title", "image"}, PictureID: upload.ID}
	for i := range 2 {
		frames := runQuery(t, s, query)
		if !slices.Equal(frames[0].Running, []string{"words", "meaning", "scenes", "picture"}) {
			t.Fatal(frames)
		}
		got := map[string]queryFrame{}
		loading := 0
		for _, f := range frames {
			if f.Status == "loading" {
				loading++
			}
			if f.Type != "result" {
				continue
			}
			if f.Method == "meaning" && got["words"].Type == "" {
				t.Fatal("meaning before words")
			}
			got[f.Method] = f
		}
		if len(got) != 4 || len(got["words"].Posts) != 1 || got["words"].Posts[0].ID != "p1" ||
			len(got["meaning"].Posts) != 1 || got["meaning"].Posts[0].ID != "p2" ||
			len(got["scenes"].Images) != 2 || len(got["picture"].Images) != 1 || !got["picture"].HasIndexedPictures ||
			loading != 3*(1-i) || e.calls.Load() != 3 {
			t.Fatal(frames, e.calls.Load())
		}
		query.AuthorIDs = []string{"a"}
	}
	if err := files.Discard(upload.ID); err != nil {
		t.Fatal(err)
	}
	// Without a choice of fields every one of them is searched.
	if f := runQuery(t, s, search.WordQuery{Text: "cat"}); !slices.Equal(f[0].Running, []string{"words", "scenes"}) {
		t.Fatal(f)
	}
	// A cache hit must not resurrect a discarded upload.
	f := runQuery(t, s, search.WordQuery{PictureID: upload.ID})
	if !slices.Equal(f[0].Running, []string{"picture"}) || f[1].Code != "notFound" {
		t.Fatal(f)
	}
	other, err := files.Upload(t.Context(), "file.txt", strings.NewReader("text"))
	if err != nil {
		t.Fatal(err)
	}
	f = runQuery(t, s, search.WordQuery{PictureID: other.ID})
	if f[1].Code != "invalid" {
		t.Fatal(f)
	}
}

// The multimedia page is searched in the same ways. Its answers are files.
func TestMediaStream(t *testing.T) {
	s, _, _ := queryFixture(t)
	if err := s.dbs.(queryDatabase).services.DB.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO fts_files(rowid,name,text,notes) SELECT pk,name||'.png','','' FROM files;
			INSERT INTO files(id,author_id,post_id,position,size,role,kind,name,extension) VALUES('cover',1,1,2,104,'cover','image','cover','png');
			INSERT INTO image_sources(pk,file_id) VALUES(3,3);
			INSERT INTO vec_siglip2_base(rowid,vector,author_id,field) VALUES(3,vec1_from_json('[1,0,0,0]'),1,0);`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	find := func(only search.MediaFilter, in search.WordQuery) map[string][]string {
		t.Helper()
		s.media = &only
		found := map[string][]string{}
		for _, f := range runQuery(t, s, in) {
			if f.Status == "failed" || f.Posts != nil || f.Images != nil {
				t.Fatalf("%+v", f)
			}
			if f.Type == "result" {
				found[f.Method] = f.Files.IDs
			}
		}
		return found
	}
	q := search.WordQuery{Text: "cat", Fuzzy: true, Fields: []string{"title", "image", "notes"}}
	if got := find(search.MediaFilter{}, q); !maps.EqualFunc(got, map[string][]string{"words": {"f1"}, "meaning": {"f2"}, "scenes": {"f1", "f2"}}, slices.Equal) {
		t.Fatal(got)
	}
	q.Fields = []string{"title"}
	if got := find(search.MediaFilter{}, q); !maps.EqualFunc(got, map[string][]string{"words": {"f1"}, "meaning": {"f2"}}, slices.Equal) {
		t.Fatal(got)
	}
	q.Fields = []string{"image"}
	if got := find(search.MediaFilter{Kind: "video"}, q); !maps.EqualFunc(got, map[string][]string{"words": {}, "meaning": {}, "scenes": {}}, slices.Equal) {
		t.Fatal(got)
	}
}

func TestQueryFailureIsolationAndSwitch(t *testing.T) {
	s, e, _ := queryFixture(t)
	e.before = func(ctx context.Context, spec models.Spec) error {
		if spec.Kind == "image" {
			return models.ErrMemory
		}
		return nil
	}
	in := search.WordQuery{Text: "cat", Fields: []string{"image", "title"}, Fuzzy: true}
	frames := runQuery(t, s, in)
	results := map[string]string{}
	for _, f := range frames {
		if f.Type == "result" {
			results[f.Method] = "ok"
		}
		if f.Status == "failed" {
			results[f.Method] = f.Code
		}
	}
	if results["words"] != "ok" || results["meaning"] != "ok" || results["scenes"] != "modelMemory" {
		t.Fatal(frames)
	}
	// A slow encoder cannot hold the gate or allow a query to read
	// from a different library after an intervening switch.
	e.before = func(ctx context.Context, _ models.Spec) error {
		ctx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		return s.dbs.Switch(ctx, "")
	}
	frames = runQuery(t, s, search.WordQuery{Text: "kitten", Fields: []string{"title"}, Fuzzy: true})
	for _, f := range frames {
		if f.Method == "meaning" && f.Code == "switching" {
			return
		}
	}
	t.Fatal(frames)
}

func TestQueryDisconnectDuringInference(t *testing.T) {
	s, e, _ := queryFixture(t)
	started, stopped := make(chan struct{}), make(chan struct{})
	e.before = func(ctx context.Context, _ models.Spec) error {
		close(started)
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	}
	in := search.WordQuery{Text: "cat", Fields: []string{"title"}, Fuzzy: true}
	q, err := in.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := httptest.NewRequestWithContext(ctx, "POST", origin+"/api/search", nil)
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.stream(&response{ResponseWriter: w}, r, in, q)
	}()
	wait := func(ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(2 * time.Second):
			t.Fatal("stream did not stop")
		}
	}
	wait(started)
	cancel()
	wait(stopped)
	wait(done)
	if !strings.Contains(w.Body.String(), `"type":"start"`) || strings.Contains(w.Body.String(), `"type":"end"`) {
		t.Fatal(w.Body)
	}
}
