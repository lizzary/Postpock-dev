package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"postpock/internal/exporting"
	"postpock/internal/library"
	"postpock/internal/tasks"
)

func exportFixture(t *testing.T, c *libraryClient) (library.Post, string) {
	t.Helper()
	a := field(t, c.call(t, "POST authors", `{"name":"作者","platformId":"fanbox"}`, 200), "id")
	first := c.upload(t, "空の色.bin", "blue", "attachment")
	second := c.upload(t, "图.bin", "green", "attachment")
	p := decodePost(t, c.saved(t, "POST authors/"+a+"/posts", fmt.Sprintf(`{"title":"夏/秋","body":[{"type":"file","fileId":%q},{"type":"file","fileId":%q}]}`, first, second)))
	if len(p.Files) != 2 {
		t.Fatal(p)
	}
	return p, fmt.Sprintf(`{"mode":"files","authorIds":[%q],"template":[{"key":"authorName"},{"text":"/"},{"key":"postTitle"},{"text":"/"},{"key":"exportTime"}]}`, a)
}

func checkArchive(t *testing.T, data []byte, names, contents []string) {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if len(z.File) != len(names) || len(names) == 0 {
		t.Fatalf("expected %v, got %d files", names, len(z.File))
	}
	for i, f := range z.File {
		if f.Name != names[i] || f.Method != zip.Store || f.NonUTF8 {
			t.Fatal(f.FileHeader, names[i])
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil || string(b) != contents[i] {
			t.Fatal(err, string(b))
		}
	}
}

func TestExportAPI(t *testing.T) {
	c := client(t)
	post, req := exportFixture(t, c)
	author := post.AuthorID
	day := post.PublishedAt.Format("2006-01-02")
	c.call(t, "POST exports/options", `{"mode":"files","authorIds":["`+author+`"]}`, 200, `"extension":"bin","count":2`, day, `"customAvailable":true`)
	c.call(t, "POST exports/day-posts", `{"day":"`+day+`"}`, 200, post.ID)
	c.call(t, "POST exports/day-posts", `{"day":"bad"}`, 400)
	c.call(t, "POST exports/options", `{"unknown":false}`, 400)
	bad := fmt.Sprintf(`{"authorIds":[%q],"template":[{"text":"/NUL/../"}]}`, author)
	for _, path := range []string{"exports/preview", "exports"} {
		c.call(t, "POST "+path, bad, 400, `"template"`, `"absolute"`, `"reserved"`, `"dotSegment"`, `"missingFilename"`)
	}
	c.call(t, "PUT views/export:home", req, 200)
	c.call(t, "PUT views/export:author:"+author, strings.TrimSuffix(req, "}")+`,"extensions":[]}`, 200)
	c.call(t, "GET views/export:home", "", 200, `"exportTime"`)
	c.call(t, "GET views/export:author:"+author, "", 200, `"extensions":[]`)
	var preview exporting.Tree
	raw := c.call(t, "POST exports/preview", req, 200, `"posts":0`, `"bytes":9`, `"directories":2`)
	if err := json.Unmarshal([]byte(raw), &preview); err != nil || preview.Files != 2 || preview.Root == nil || len(preview.Root.Directories) != 1 {
		t.Fatal(err, raw)
	}
	parent := preview.Root.Directories[0]
	if parent.Name != "作者" || len(parent.Directories) != 1 || parent.Count != 2 || parent.Bytes != 9 {
		t.Fatal(raw)
	}
	d := parent.Directories[0]
	if d.Name != "夏／秋" || len(d.Files) != 2 || !strings.HasSuffix(d.Files[1].Name, "(1).bin") {
		t.Fatal(raw)
	}
	req = strings.TrimSuffix(req, "}") + `,"time":"` + field(t, raw, "time") + `"}`
	id := field(t, c.call(t, "POST exports", req, 202), "taskId")
	task := waitTask(t, c, id, tasks.Done)
	if task.Type != "export" || task.AuthorID != author || task.Done != 2 || task.Total != 2 || task.Result["files"] != 2 || len(task.Result) != 2 {
		t.Fatal(task)
	}
	path := "/api/exports/" + id + "/archive"
	c.call(t, "PATCH posts/"+post.ID, `{"revision":1,"title":"Updated"}`, 200)
	w := c.fetch(t, path, "", 200)
	if w.Header().Get("Content-Type") != "application/zip" || w.Header().Get("Content-Length") != strconv.Itoa(w.Body.Len()) || w.Header().Get("Accept-Ranges") != "bytes" || int64(w.Body.Len()) != task.Result["bytes"] || w.Header().Get("ETag") != strconv.Quote(id) {
		t.Fatal(w.Header(), task)
	}
	names := []string{"作者/夏／秋/" + d.Files[0].Name, "作者/夏／秋/" + d.Files[1].Name}
	checkArchive(t, w.Body.Bytes(), names, []string{"blue", "green"})
	for _, split := range []int{1, w.Body.Len() / 3, w.Body.Len() - 7} {
		tail := c.fetch(t, path, fmt.Sprintf("bytes=%d-", split), 206)
		if !bytes.Equal(tail.Body.Bytes(), w.Body.Bytes()[split:]) {
			t.Fatalf("wrong resume at %d", split)
		}
	}
	c.fetch(t, path, "bytes=1000000-", 416)
	h := httptest.NewRecorder()
	c.ServeHTTP(h, httptest.NewRequest("HEAD", testOrigin+path, nil))
	if h.Code != 200 || h.Body.Len() != 0 || h.Header().Get("Content-Length") != w.Header().Get("Content-Length") {
		t.Fatal(h.Header())
	}
	c.fetch(t, path+"?name=x", "", 400)
	c.call(t, "DELETE tasks/history", "", 200)
	c.fetch(t, path, "", 404)
}

func TestBatchDownloadAndSwitch(t *testing.T) {
	c := client(t)
	post, req := exportFixture(t, c)
	c.call(t, "POST downloads", `{"fileIds":[]}`, 400)
	c.call(t, "POST downloads", `{"fileIds":["missing"]}`, 404)
	body := fmt.Sprintf(`{"fileIds":[%q,%q]}`, post.Files[1].ID, post.Files[0].ID)
	path := "/api/downloads/" + field(t, c.call(t, "POST downloads", body, 200), "token")
	full := c.fetch(t, path, "", 200).Body.Bytes()
	checkArchive(t, full, []string{"作者/夏／秋/图.bin", "作者/夏／秋/空の色.bin"}, []string{"green", "blue"})
	if !bytes.Equal(c.fetch(t, path, "bytes=-40", 206).Body.Bytes(), full[len(full)-40:]) {
		t.Fatal("suffix mismatch")
	}
	c.fetch(t, path+"?bad=1", "", 400)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			r := httptest.NewRequest("GET", testOrigin+path, nil)
			w := httptest.NewRecorder()
			c.ServeHTTP(w, r)
			if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), full) {
				t.Error("concurrent transfer changed")
			}
		})
	}
	wg.Wait()
	id := field(t, c.call(t, "POST exports", req, 202), "taskId")
	waitTask(t, c, id, tasks.Done)
	c.call(t, "PUT views/export:home", req, 200)
	old := c.dbs.active.dir.Path
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, filepath.Join(c.ProgramDir, "other")), 200)
	c.fetch(t, path, "", 404)
	c.fetch(t, "/api/exports/"+id+"/archive", "", 404)
	c.call(t, "GET views/export:home", "", 200, "null")
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, old), 200)
	c.call(t, "GET views/export:home", "", 200, post.AuthorID, `"exportTime"`)
	c.fetch(t, path, "", 404)
}

func TestExportMultipleAuthors(t *testing.T) {
	c := client(t)
	p, _ := exportFixture(t, c)
	b := field(t, c.call(t, "POST authors", `{"name":"B","platformId":"x"}`, 200), "id")
	req := fmt.Sprintf(`{"authorIds":[%q,%q],"template":[{"key":"custom:plan"}]}`, b, p.AuthorID)
	c.call(t, "POST exports/options", fmt.Sprintf(`{"authorIds":[%q,%q]}`, b, p.AuthorID), 200, `"customAvailable":false`, `"mixedPlatforms"`)
	c.call(t, "POST exports", req, 400, `"mixedPlatforms"`)
	req = strings.Replace(req, "custom:plan", "authorName", 1)
	id := field(t, c.call(t, "POST exports", req, 202), "taskId")
	v := waitTask(t, c, id, tasks.Done)
	if len(v.Authors) != 2 || v.Authors[0].ID != b || v.Authors[1].ID != p.AuthorID || terminalTask(v).AuthorN != 2 {
		t.Fatal(v)
	}
	v.Authors[0].Name = "mutated"
	if c.Tasks.List()[0].Authors[0].Name != "B" {
		t.Fatal("task snapshot aliased history")
	}
}

func TestExportCancellationAndMissingFile(t *testing.T) {
	c := client(t)
	post, req := exportFixture(t, c)
	for range 2 {
		_, err := c.dbs.active.tasks.Submit(tasks.Job{Type: "export", Run: func(ctx context.Context, _ *tasks.Task) (tasks.Result, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}})
		if err != nil {
			t.Fatal(err)
		}
	}
	id := field(t, c.call(t, "POST exports", req, 202), "taskId")
	path := "/api/exports/" + id + "/archive"
	c.fetch(t, path, "", 409)
	c.call(t, "POST tasks/"+id+"/cancel", "", 200)
	waitTask(t, c, id, tasks.Canceled)
	c.fetch(t, path, "", 404)
	for _, v := range c.Tasks.List() {
		if v.State == tasks.Active {
			c.call(t, "POST tasks/"+v.ID+"/cancel", "", 200)
		}
	}
	name, err := post.Files[0].Path(post.AuthorID, post.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.dbs.active.dir.Root.Remove(name); err != nil {
		t.Fatal(err)
	}
	id = field(t, c.call(t, "POST exports", req, 202), "taskId")
	if v := waitTask(t, c, id, tasks.Failed); v.Error != "notFound" {
		t.Fatal(v)
	}
	c.fetch(t, "/api/exports/"+id+"/archive", "", 404)
	if _, err := c.dbs.active.dir.Root.Stat(name); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestArchiveAbortsAfterDeletion(t *testing.T) {
	c := client(t)
	p, req := exportFixture(t, c)
	id := field(t, c.call(t, "POST exports", req, 202), "taskId")
	waitTask(t, c, id, tasks.Done)
	reader, err := c.Tasks.Download(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	// Consume the first header, then start the first file before deletion.
	buf := make([]byte, 512)
	if n, err := reader.Read(buf); err != nil || n < 30 {
		t.Fatal(n, err)
	}
	if _, err := io.ReadFull(reader, buf[:1]); err != nil || string(buf[:1]) != "b" {
		t.Fatal(err)
	}
	c.call(t, "DELETE authors/"+p.AuthorID, "", 200)
	c.dbs.active.library.Wait()
	if _, err := io.ReadFull(reader, buf[:3]); err != nil || string(buf[:3]) != "lue" {
		t.Fatal(err, string(buf[:3]))
	}
	if _, err := io.ReadAll(reader); err == nil {
		t.Fatal("deleted entry was emitted")
	}
	// A real HTTP client must observe an interrupted connection, even
	// when the missing original isn't discovered until after WriteHeader.
	srv := httptest.NewServer(c)
	defer srv.Close()
	get, err := http.NewRequestWithContext(t.Context(), "GET", srv.URL+"/api/exports/"+id+"/archive", nil)
	if err != nil {
		t.Fatal(err)
	}
	get.Host = strings.TrimPrefix(testOrigin, "http://")
	resp, err := srv.Client().Do(get)
	if err == nil {
		defer resp.Body.Close()
		if _, err := io.Copy(io.Discard, resp.Body); err == nil {
			t.Fatal("expected incomplete HTTP response")
		}
	}
}

func TestExportRequiresSession(t *testing.T) {
	c := client(t)
	if _, err := c.Access.Setup("", "test-password", false, false); err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"POST exports/options", "POST exports/day-posts", "POST exports/preview", "POST exports", "POST downloads", "GET exports/x/archive", "GET downloads/x"} {
		c.call(t, route, "", 401)
	}
}
