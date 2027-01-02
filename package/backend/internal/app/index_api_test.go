package app

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"postpock/internal/config"
	"postpock/internal/models"
	"postpock/internal/tasks"
)

func TestIndexAPI(t *testing.T) {
	c := client(t)
	var state models.State
	data := c.call(t, "GET models", "", 200, "fgclip2_base", "fgclip2_large", "fgclip2_so400m")
	if err := json.Unmarshal([]byte(data), &state); err != nil || len(state.Models) != 10 || state.Models[9].Memory != 9728<<20 {
		t.Fatal(err, state)
	}
	c.call(t, "GET index", "", 200, `"unindexed":0`, `"every":10`, `"every":168`, `"reminder":null`)
	for _, route := range []string{"PUT models/bad/use", "DELETE models/bad", "POST models/bad/download"} {
		c.call(t, route, "{}", 404)
	}
	c.call(t, "PUT models/qwen3_06b/use", "", 409, `"code":"modelMissing"`)
	c.call(t, "POST models/qwen3_06b/download", `{"reset":"on"}`, 400)
	c.call(t, "GET index/posts/bad/files", "", 404)
	c.call(t, "GET index/posts?other=1", "", 400)
	c.call(t, "GET index/posts?parts=bad", "", 400)
	for _, body := range []string{`{}`, `{"all":true,"fileIds":["a"]}`, `{"postIds":[""]}`, `{"text":false,"image":false,"all":true}`} {
		c.call(t, "POST index/runs", body, 400)
	}
	for _, body := range []string{`{}`, `{"count":{"every":0}}`, `{"time":{"every":-1}}`, `{"onCreate":{"invalid":true}}`} {
		c.call(t, "PATCH index/settings", body, 400)
	}
	c.call(t, "PATCH index/settings", `{"count":{"every":3,"enabled":true},"onCreate":{"text":true,"image":true,"files":true}}`, 200, `"every":3`, `"remind":true`)
	c.call(t, "POST index/reminder/dismiss", `{"never":true}`, 200)
	author := field(t, c.call(t, "POST authors", `{"platformId":"x","name":"Writer"}`, 200), "id")
	id := field(t, c.saved(t, "POST authors/"+author+"/posts", `{"title":"Without models"}`), "id")
	c.call(t, "GET index/posts?authorId="+author, "", 200, id, `"status":"none"`)
	c.call(t, "GET index/posts?parts=true&authorId="+author, "", 200, id, `"parts":`, `"files":[]`)
	c.call(t, "GET index/posts/"+id+"/files", "", 200, "[]")
	c.call(t, "POST index/runs", `{"all":true}`, 202, `"accepted":0`, `"unavailable":1`)
	c.call(t, "GET index", "", 200, `"unindexed":1`, `"reminders":false`)
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, filepath.Join(c.ProgramDir, "other")), 200)
	c.call(t, "GET index", "", 200, `"unindexed":0`, `"every":3`, `"reminders":false`)
	c.call(t, "PATCH index/settings", `{"reminders":true}`, 200)
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, filepath.Join(c.ProgramDir, "data")), 200)
	c.call(t, "GET index", "", 200, `"unindexed":1`, `"reminders":false`)
	if _, err := c.Access.Setup("", "test-password", false, false); err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"GET models", "GET index", "GET index/posts", "GET index/posts/" + id + "/files", "POST index/runs", "PATCH index/settings", "POST index/reminder/dismiss", "PUT models/bad/use", "DELETE models/bad", "POST models/bad/download"} {
		c.call(t, route, "", 401)
	}
}

// Serve the actual pinned artifacts over loopback. The normal downloader
// verifies every byte, and all model changes go through the public routes.
func modelClient(t *testing.T, beforeServe func(*http.Request, string, string)) *libraryClient {
	t.Helper()
	root := os.Getenv("POSTPOCK_MODELS")
	if root == "" {
		t.Skip("set POSTPOCK_MODELS to the offline model fixtures")
	}
	base := t.TempDir()
	if err := os.Mkdir(filepath.Join(base, "dependence"), 0700); err != nil {
		t.Fatal(err)
	}
	dll, err := os.ReadFile(filepath.Join(testProgramDir(t), "dependence", "onnxruntime.dll"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(base, "dependence", "onnxruntime.dll"), dll, 0600); err != nil {
		t.Fatal(err)
	}
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, tail, ok := strings.Cut(r.URL.Path, "/resolve/")
		rev, name, _ := strings.Cut(tail, "/")
		dir := map[string]string{
			"4394355dacb3b253a78e8a26b57d91fb4cf2efd3": "qwen3-embedding-0.6b-int8",
			"c25a394dd583836952667c12f008335071b3f43d": "qwen3-embedding-0.6b",
			"ba1f3b0843f24bc5417d38e19c37b287d719b2f4": "siglip2-base-16-224",
			"01188762e3d570fe9ed2cc77e2a6b92e08ff78e7": "fg-clip2-base-ONNX",
			"6fd6d9ad19807b5ffb5292b142a11a94853824dd": "fg-clip2-large-ONNX",
			"ccded4a813634b3137427e3bac2f05d143f5b8f4": "fg-clip2-so400m-ONNX",
		}[rev]
		if !ok || dir == "" || !filepath.IsLocal(name) {
			http.NotFound(w, r)
			return
		}
		if beforeServe != nil {
			beforeServe(r, dir, name)
		}
		http.ServeFile(w, r, filepath.Join(root, dir, name))
	}))
	t.Cleanup(mirror.Close)
	cfg, err := config.Open(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Update(func(c *config.Config) error { c.Sources.HuggingFace = mirror.URL; return nil }); err != nil {
		t.Fatal(err)
	}
	c := openClient(t, base, filepath.Join(base, "data"))
	if version, loaded := c.Models.Runtime(); version != "1.26.0" || len(loaded) != 0 {
		t.Fatalf("before model selection: version=%q loaded=%v", version, loaded)
	}
	return c
}

func TestFGCLIP2IndexAndSearch(t *testing.T) {
	c := modelClient(t, nil)
	author := field(t, c.call(t, "POST authors", `{"name":"Samples","platformId":"x"}`, 200), "id")
	img := image.NewRGBA(image.Rect(0, 0, 256, 256))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{B: 255, A: 255}), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	upload := c.upload(t, "sample.png", buf.String(), "image")
	post := decodePost(t, c.saved(t, "POST authors/"+author+"/posts",
		fmt.Sprintf(`{"title":"Sample","body":[{"type":"image","fileId":%q}]}`, upload)))
	file := post.Files[0].ID
	list := "GET index/posts/" + post.ID + "/files"
	for _, id := range []string{"fgclip2_base", "fgclip2_large", "fgclip2_so400m"} {
		t.Run(id, func(t *testing.T) {
			previous := c.Models.Current("image").ID
			job := c.call(t, "POST models/"+id+"/download", "{}", 202)
			waitTask(t, c, field(t, job, "taskId"), tasks.Done)
			c.call(t, "PUT models/"+id+"/use", "", 200)
			if previous != "" {
				c.call(t, list, "", 200, `"status":"stale"`)
			}
			job = c.call(t, "POST index/runs", fmt.Sprintf(`{"fileIds":[%q],"text":false,"image":true}`, file), 202, `"accepted":1`)
			waitTask(t, c, field(t, job, "taskId"), tasks.Done)
			c.call(t, list, "", 200, `"status":"indexed"`, `"model":"`+id+`"`)
			query := fmt.Sprintf(`{"text":"A solid blue square","fields":["image"],"pictureId":%q}`, file)
			req := httptest.NewRequest("POST", testOrigin+"/api/search", strings.NewReader(query))
			req.Header.Set("Origin", testOrigin)
			stream := httptest.NewRecorder()
			c.ServeHTTP(stream, req)
			found := map[string]bool{}
			for line := range strings.SplitSeq(strings.TrimSpace(stream.Body.String()), "\n") {
				if field(t, line, "type") == "result" && strings.Contains(line, `"id":"`+file+`"`) {
					found[field(t, line, "method")] = true
				}
			}
			if !found["scenes"] || !found["picture"] {
				t.Fatalf("missing image search hit: %s", stream.Body)
			}
		})
	}
}

func TestIndexDuringSearchCPU(t *testing.T) {
	ready, proceed := make(chan struct{}, 1), make(chan struct{})
	c := modelClient(t, func(r *http.Request, dir, name string) {
		if dir == "qwen3-embedding-0.6b-int8" && name == "tokenizer.json" {
			ready <- struct{}{}
			select {
			case <-proceed:
			case <-r.Context().Done():
			}
		}
	})
	download := func(id string) string { return field(t, c.call(t, "POST models/"+id+"/download", "{}", 202), "taskId") }
	taskID := download("qwen3_06b_int8")
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("model download did not start")
	}
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, filepath.Join(c.ProgramDir, "second")), 200)
	close(proceed)
	waitTask(t, c, taskID, tasks.Done)
	waitTask(t, c, download("siglip2_224"), tasks.Done)
	if c.Models.Current("text").ID != "qwen3_06b_int8" || c.Models.Current("image").ID != "siglip2_224" {
		t.Fatal(c.Models.Snapshot())
	}
	author := field(t, c.call(t, "POST authors", `{"name":"Guide","platformId":"x"}`, 200), "id")
	c.call(t, "PATCH index/settings", `{"onCreate":{"text":true,"image":true,"files":true}}`, 200)
	img := c.upload(t, "test.png", uploadPNG(t), "image")
	post := decodePost(t, c.saved(t, "POST authors/"+author+"/posts", fmt.Sprintf(`{"title":"Beijing is the capital of China.","body":[{"type":"image","fileId":%q}]}`, img)))
	c.call(t, "GET index/posts/"+post.ID+"/files", "", 200, `"status":"indexed"`)
	c.call(t, "GET index", "", 200, `"indexed":1`, `"indexedFiles":1`)
	picture := post.Files[0].ID
	if f := c.stream(t, "media/search", fmt.Sprintf(`{"pictureId":%q}`, picture)); !strings.Contains(f["picture"], `"ids":["`+picture) {
		t.Fatal(f)
	}
	combined := fmt.Sprintf(`{"text":"black square","fields":["title","image"],"fuzzy":true,"pictureId":%q}`, picture)
	r := httptest.NewRequest("POST", testOrigin+"/api/search", strings.NewReader(combined))
	r.Header.Set("Origin", testOrigin)
	stream := httptest.NewRecorder()
	c.ServeHTTP(stream, r)
	results := make(map[string]bool)
	for line := range strings.SplitSeq(strings.TrimSpace(stream.Body.String()), "\n") {
		if field(t, line, "type") == "result" {
			method := field(t, line, "method")
			results[method] = true
			if method == "picture" && !strings.Contains(line, picture) {
				t.Fatal(line)
			}
		}
	}
	if !results["words"] || !results["meaning"] || !results["scenes"] || !results["picture"] {
		t.Fatalf("incomplete combined search: %s", stream.Body)
	}
	waitTask(t, c, download("qwen3_06b"), tasks.Done)
	c.call(t, "PUT models/qwen3_06b/use", "", 200)
	c.call(t, "GET index/posts", "", 200, `"status":"stale"`)
	c.call(t, "PUT models/qwen3_06b_int8/use", "", 200)
	c.call(t, "GET index/posts", "", 200, `"status":"indexed"`)
	c.call(t, "DELETE models/qwen3_06b", "", 200)
	err := c.dbs.active.db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<1000)
  INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language)
  SELECT 'post_'||i,1,'Archive '||i,i,i,i,'[]','en' FROM n;
  INSERT INTO fts_posts(rowid,title,body) SELECT pk,title,'' FROM posts WHERE pk>1`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	taskID = field(t, c.call(t, "POST index/runs", `{"all":true}`, 202, `"accepted":1000`), "taskId")
	until := time.Now().Add(1 * time.Minute)
	for {
		v := c.Tasks.List()[0]
		if v.ID != taskID || v.State != tasks.Active || time.Now().After(until) {
			t.Fatal(v)
		}
		if v.Done >= 3 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	start := time.Now()
	r = httptest.NewRequest("POST", testOrigin+"/api/search", strings.NewReader(`{"text":"What is the capital of China?","fuzzy":true}`))
	r.Header.Set("Origin", testOrigin)
	w := &wordRecorder{ResponseRecorder: httptest.NewRecorder()}
	c.ServeHTTP(w, r)
	elapsed := time.Since(start)
	t.Logf("HTTP search during 1000-post index: first frame %s, end %s", w.first.Sub(start), elapsed)
	if elapsed >= 3*time.Second || w.first.Sub(start) > 100*time.Millisecond || w.Code != 200 {
		t.Fatal(w.Code, elapsed)
	}
	dec := json.NewDecoder(w.Body)
	found := false
	for {
		var frame struct {
			Type, Method, Status string
			Posts                []struct{ ID string }
		}
		if err := dec.Decode(&frame); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		if frame.Status == "failed" {
			t.Fatal(frame)
		}
		if frame.Type == "result" && frame.Method == "meaning" && len(frame.Posts) > 0 && frame.Posts[0].ID == post.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("expected semantic result while indexing")
	}
	until = time.Now().Add(12 * time.Minute)
	for time.Now().Before(until) {
		v := c.Tasks.List()[0]
		if v.ID != taskID {
			t.Fatal(v)
		}
		if v.Finished != nil {
			if v.Result["indexed"] != 1000 || v.State != tasks.Done {
				t.Fatal(v)
			}
			c.call(t, "GET index", "", 200, `"indexed":1001`)
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("index did not complete")
}
