package app

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"postpock/internal/library"
	"postpock/internal/tasks"
)

func (c *libraryClient) upload(t *testing.T, name, body, kind string) string {
	t.Helper()
	data := c.call(t, "POST uploads?name="+url.QueryEscape(name), body, 200, `"kind":"`+kind+`"`, fmt.Sprintf(`"size":%d`, len(body)))
	return field(t, data, "id")
}

func (c *libraryClient) fetch(t *testing.T, path, part string, want int) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("GET", testOrigin+path, nil)
	if part != "" {
		r.Header.Set("Range", part)
	}
	r.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	c.ServeHTTP(w, r)
	if w.Code != want || w.Header().Get("Content-Encoding") != "" {
		t.Fatalf("GET %s: %d, %.200s", path, w.Code, w.Body.String())
	}
	return w
}

func uploadPNG(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 900, 450))
	img.Set(8, 8, color.White)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func decodePost(t *testing.T, raw string) library.Post {
	t.Helper()
	var p library.Post
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestUploadPreview(t *testing.T) {
	c := client(t)
	pic := uploadPNG(t)
	id := c.upload(t, "draft.png", pic, "image")
	path := "/api/uploads/" + id + "/preview"
	preview := c.fetch(t, path, "bytes=0-7", 206)
	if preview.Body.String() != pic[:8] || preview.Header().Get("Content-Type") != "image/png" ||
		preview.Header().Get("Cache-Control") != "no-store" || preview.Header().Get("ETag") != "" {
		t.Fatal("unexpected preview", preview.Header())
	}
	c.call(t, "DELETE uploads/"+id, "", 200)
	c.fetch(t, path, "", 404)
	doc := c.upload(t, "page.png", "<html><body>attachment</body></html>", "attachment")
	c.fetch(t, "/api/uploads/"+doc+"/preview", "", 404)
	c.call(t, "DELETE uploads/"+doc, "", 200)

	img := image.NewRGBA(image.Rect(0, 0, 1800, 900))
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	id = c.upload(t, "large.png", b.String(), "image")
	path = "/api/uploads/" + id + "/preview"
	large := c.fetch(t, path, "", 200)
	cfg, err := png.DecodeConfig(large.Body)
	if err != nil || cfg.Width != 1600 || cfg.Height != 800 {
		t.Fatal("unexpected preview size", cfg, err)
	}
	if files, err := os.ReadDir(filepath.Join(c.dbs.active.dir.Path, "cache", "thumbs")); err != nil || len(files) != 0 {
		t.Fatal("unclaimed image written to library cache", files, err)
	}
	c.call(t, "DELETE uploads/"+id, "", 200)
	c.fetch(t, path, "", 404)
}

func TestFilesAPI(t *testing.T) {
	c := client(t)
	c.call(t, "POST uploads", "x", 400)
	c.call(t, "POST uploads?name=..%2Ffile", "x", 400)
	c.call(t, "POST uploads?name=x&path=C", "x", 400)
	tooBig := httptest.NewRequest("POST", testOrigin+"/api/uploads?name=x", nil)
	tooBig.Header.Set("Origin", testOrigin)
	tooBig.ContentLength = 1 << 62
	full := httptest.NewRecorder()
	c.ServeHTTP(full, tooBig)
	if full.Code != 507 || !strings.Contains(full.Body.String(), "additionalBytes") {
		t.Fatal(full.Code, full.Body)
	}
	c.call(t, "DELETE uploads/missing", "", 404)
	c.fetch(t, "/media/nope/other", "", 400)
	c.fetch(t, "/media/nope", "", 404)
	c.fetch(t, "/api/files/missing/download", "", 404)
	unused := c.upload(t, "空.txt", "", "attachment")
	c.call(t, "DELETE uploads/"+unused, "", 200)
	c.call(t, "DELETE uploads/"+unused, "", 404)
	pic := uploadPNG(t)
	avatar := c.upload(t, "头像.png", pic, "image")
	header := c.upload(t, "header.png", pic, "image")
	cover := c.upload(t, "profile.png", pic, "image")
	authorData := c.call(t, "POST authors", fmt.Sprintf(`{"name":"作者","platformId":"x","avatar":%q,"header":%q,"cover":%q}`, avatar, header, cover), 200, `"fileCount":0`)
	author := field(t, authorData, "id")
	for _, key := range []string{"avatar", "header", "cover"} {
		id := field(t, authorData, key)
		if c.fetch(t, "/media/"+id, "", 200).Body.String() != pic {
			t.Fatal("profile image content changed")
		}
	}
	face := field(t, authorData, "avatar")
	c.call(t, "PATCH authors/"+author, `{"avatar":"sun","header":""}`, 200, `"avatar":"sun"`, `"header":null`)
	c.fetch(t, "/media/"+face, "", 404)
	c.call(t, "PATCH authors/"+author, `{"avatar":"`+field(t, authorData, "cover")+`"}`, 400)
	imageID := c.upload(t, "image.bin", pic, "image")
	const name = "日本語の原文 你好.txt"
	const text = "ArchiveＦＴＳ 你好世界"
	doc := c.upload(t, name, text, "attachment")
	c.call(t, "PATCH authors/"+author, `{"header":"`+doc+`"}`, 400)
	path := "authors/" + author + "/posts"
	c.call(t, "POST "+path, `{"title":"invalid","body":[{"type":"image","fileId":"`+doc+`"}]}`, 400)
	raw := c.saved(t, "POST "+path, fmt.Sprintf(`{"title":"A","body":[{"type":"image","fileId":%q,"description":"插图名称"},{"type":"file","fileId":%q}]}`, imageID, doc), `"textStatus":"ready"`)
	p := decodePost(t, raw)
	if len(p.Files) != 2 || p.CoverID == nil || *p.CoverID != p.Files[0].ID || p.ExplicitCoverID != nil || p.Files[1].Position != 2 || p.Files[1].CRC32 != crc32.ChecksumIEEE([]byte(text)) || p.Files[0].ImagePosition == nil || *p.Files[0].ImagePosition != 1 {
		t.Fatal(raw)
	}
	first, second := p.Files[0].ID, p.Files[1].ID
	if p.Body[0].FileID != first || p.Body[1].FileID != second || !strings.HasPrefix(first, "file_") {
		t.Fatal(raw)
	}
	c.call(t, "DELETE uploads/"+doc, "", 404)
	c.call(t, "POST "+path, `{"title":"other","body":[{"type":"file","fileId":"`+second+`"}]}`, 400)
	c.call(t, "GET home", "", 200, `"fileCount":2`)
	c.call(t, "GET posts/covers", "", 200, first)
	if err := c.dbs.active.db.Read(t.Context(), func(tx *sql.Tx) error {
		var hits int
		if err := tx.QueryRow(`SELECT count(*) FROM fts_files WHERE fts_files MATCH 'archivefts OR 插图名称'`).Scan(&hits); err != nil {
			return err
		}
		if hits != 2 {
			return fmt.Errorf("FTS hits %d", hits)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for size, width := range map[string]int{"small": 400, "medium": 800, "large": 900} {
		w := c.fetch(t, "/media/"+first+"/"+size, "", 200)
		info, err := png.DecodeConfig(w.Body)
		if err != nil || info.Width != width || info.Height != width/2 {
			t.Fatalf("size %s %+v %v", size, info, err)
		}
	}
	w := c.fetch(t, "/media/"+first, "bytes=3-10", 206)
	if w.Body.String() != pic[3:11] || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("Content-Disposition") != "" || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatal(w.Header())
	}
	w = c.fetch(t, "/api/files/"+second+"/download", "bytes=5-", 206)
	disposition, params, err := mime.ParseMediaType(w.Header().Get("Content-Disposition"))
	if err != nil || disposition != "attachment" || params["filename"] != name || w.Body.String() != text[5:] {
		t.Fatalf("download %v: %v", w.Header(), err)
	}
	c.fetch(t, "/media/"+second+"/small", "", 404)
	c.call(t, "POST uploads?name=another.txt", text, 200, `"possibleDuplicate":true`)
	c.call(t, "PATCH posts/"+p.ID, fmt.Sprintf(`{"revision":1,"coverId":%q,"body":[{"type":"file","fileId":%q},{"type":"image","fileId":%q}]}`, first, second, first), 200, `"revision":2`)
	c.call(t, "PATCH posts/"+p.ID, `{"revision":1,"body":[]}`, 409)
	html := c.upload(t, "script.png", "<html><script>alert(1)</script></html>", "attachment")
	svg := c.upload(t, "x.svg", "<svg><script>alert(1)</script></svg>", "attachment")
	p = decodePost(t, c.saved(t, "PATCH posts/"+p.ID, fmt.Sprintf(`{"revision":2,"coverId":"","body":[{"type":"file","fileId":%q},{"type":"file","fileId":%q}]}`, html, svg), `"revision":3`))
	if p.CoverID != nil || len(p.Files) != 2 {
		t.Fatal(p)
	}
	c.fetch(t, "/media/"+first, "", 404)
	c.dbs.active.library.Wait()
	if _, err := c.dbs.active.dir.Root.Stat("cache/thumbs/" + first + "-small.png"); !os.IsNotExist(err) {
		t.Fatal("obsolete preview still present", err)
	}
	for _, f := range p.Files {
		w := c.fetch(t, "/media/"+f.ID, "", 200)
		if !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") {
			t.Fatal("attachment sandbox missing")
		}
		if !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") || w.Header().Get("Content-Type") != "application/octet-stream" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatal("unsafe attachment", w.Header())
		}
	}
	token := field(t, c.call(t, "POST posts/delete", `{"ids":["`+p.ID+`"]}`, 200), "token")
	c.fetch(t, "/media/"+p.Files[0].ID, "", 404)
	c.call(t, "POST posts/restore", `{"token":"`+token+`"}`, 200, p.ID)
	c.fetch(t, "/media/"+p.Files[0].ID, "", 200)
	session, err := c.Access.Setup("", "test-password", false, false)
	if err != nil {
		t.Fatal(err)
	}
	authorized := httptest.NewRequest("GET", testOrigin+"/media/"+p.Files[0].ID, nil)
	authorized.AddCookie(&http.Cookie{Name: "postpock_session", Value: session})
	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, authorized)
	if rr.Code != 200 || !strings.HasPrefix(rr.Header().Get("Cache-Control"), "private,") {
		t.Fatalf("private cache: %d %v", rr.Code, rr.Header())
	}
	c.fetch(t, "/media/"+p.Files[0].ID, "", 401)
	c.fetch(t, "/media/"+p.Files[0].ID+"/small", "", 401)
	c.fetch(t, "/api/files/"+p.Files[0].ID+"/download", "", 401)
	c.call(t, "POST uploads?name=x", "x", 401)
	c.call(t, "DELETE uploads/"+unused, "", 401)
}

func TestExpiryAndInterruptedIngest(t *testing.T) {
	c := client(t)
	id := c.upload(t, "unused.txt", "unused", "attachment")
	c.dbs.active.ingest.Expire(time.Now().Add(25 * time.Hour))
	c.call(t, "DELETE uploads/"+id, "", 404)
	author := field(t, c.call(t, "POST authors", `{"name":"Test","platformId":"fanbox"}`, 200), "id")
	path := "POST authors/" + author + "/posts"
	submit := func() string {
		id := c.upload(t, "x.txt", "test document", "attachment")
		return c.call(t, path, `{"title":"One","body":[{"type":"file","fileId":"`+id+`"}]}`, 202)
	}
	release, err := c.Tasks.Document(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	canceled := submit()
	c.call(t, "POST tasks/"+field(t, canceled, "taskId")+"/cancel", "", 200)
	waitTask(t, c, field(t, canceled, "taskId"), tasks.Canceled)
	entries, err := os.ReadDir(filepath.Join(c.dbs.active.dir.Path, "temp", "uploads"))
	if err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	pending := submit()
	post := field(t, pending, "postId")
	orig := c.dbs.active.dir.Path
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, filepath.Join(c.ProgramDir, "other")), 200)
	c.call(t, "GET posts/"+post, "", 404)
	c.call(t, "GET tasks", "", 200, "[]")
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, orig), 200)
	release()
	list := c.Tasks.List()
	if len(list) != 1 || list[0].PostID != post {
		t.Fatalf("expected pending recovery, got %v", list)
	}
	waitTask(t, c, list[0].ID, tasks.Done)
	c.call(t, "GET posts/"+post, "", 200, "One", `"textStatus":"ready"`)
}
