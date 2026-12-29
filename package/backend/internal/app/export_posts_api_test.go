package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"postpock/internal/exporting"
	"postpock/internal/tasks"
)

func postArchive(t *testing.T, data []byte, count int) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	files := make(map[string]string)
	access := false
	for _, f := range z.File {
		if f.Name == "access/" && f.FileInfo().IsDir() {
			access = true
			continue
		}
		b, err := fs.ReadFile(z, f.Name)
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name] = string(b)
	}
	if !access || len(files) != count || len(z.File) != count+1 {
		t.Fatalf("access directory: %t, files: %d, ZIP entries: %d", access, len(files), len(z.File))
	}
	return files
}

func TestExportPostsAPI(t *testing.T) {
	c := client(t)
	author := field(t, c.call(t, "POST authors", `{"name":"Alice","platformId":"x"}`, 200), "id")
	png := uploadPNG(t)
	image := c.upload(t, "art.png", png, "image")
	doc := c.upload(t, "draft.bin", "draft", "attachment")
	card := c.upload(t, "card.png", png, "image")
	p := decodePost(t, c.saved(t, "POST authors/"+author+"/posts", fmt.Sprintf(`{"title":"夏/秋","subtitle":"随笔","body":[
		{"type":"paragraph","runs":[{"text":"第一段"}]},
		{"type":"image","fileId":%q},
		{"type":"file","fileId":%q},
		{"type":"linkCard","title":"Example","link":{"url":"https://example.org"},"fileId":%q}]}`, image, doc, card)))
	day := p.PublishedAt.Format("2006-01-02")
	c.call(t, "POST exports/options", `{"mode":"posts","authorIds":["`+author+`"]}`, 200, `"extensions":[{"extension":"md","count":1}]`)
	c.call(t, "POST exports/options", `{"authorIds":["`+author+`"]}`, 200, `"extensions":[{"extension":"md","count":1}]`, `"id":"post"`)
	c.call(t, "POST exports/day-posts", `{"mode":"posts","day":"`+day+`"}`, 200, p.ID)
	req := fmt.Sprintf(`{"mode":"posts","authorIds":[%q],"from":%q,"to":%q,"postIds":[%q],"extensions":["md"],
		"template":[{"key":"authorName"},{"text":"/"},{"key":"postTitle"}]}`, author, day, day, p.ID)
	for _, route := range []string{"POST exports/preview", "POST exports"} {
		c.call(t, route, strings.Replace(req, `"posts"`, `"invalid"`, 1), 400, `"fields":["mode"]`)
	}
	var preview exporting.Tree
	raw := c.call(t, "POST exports/preview", req, 200, `"postId":"`+p.ID+`"`, "夏／秋.md", "access", "card.png")
	if err := json.Unmarshal([]byte(raw), &preview); err != nil || preview.Posts != 1 || preview.Files != 4 || preview.Directories != 2 {
		t.Fatal(err, raw)
	}
	// A request without mode must preview and download the same complete post.
	legacy := strings.Replace(req, `"mode":"posts",`, "", 1)
	c.call(t, "POST exports/preview", legacy, 200, `"postId":"`+p.ID+`"`, "夏／秋.md", "access", "card.png")
	id := field(t, c.call(t, "POST exports", legacy, 202), "taskId")
	task := waitTask(t, c, id, tasks.Done)
	path := "/api/exports/" + id + "/archive"
	data := c.fetch(t, path, "", 200).Body.Bytes()
	if task.ExportMode != "posts" || task.Result["posts"] != 1 || task.Result["files"] != 4 || task.Result["bytes"] != int64(len(data)) {
		t.Fatal(task)
	}
	files := postArchive(t, data, 4)
	md := files["Alice/夏／秋.md"]
	for _, want := range []string{"夏/秋", "随笔", "第一段", "![图片](../access/art.png)", "[draft.bin](../access/draft.bin)", "Example", "https://example.org", "![图片](../access/card.png)"} {
		if !strings.Contains(md, want) {
			t.Errorf("missing %q in %s", want, md)
		}
	}
	if files["access/art.png"] != png || files["access/card.png"] != png || files["access/draft.bin"] != "draft" ||
		preview.Bytes != int64(len(md)+2*len(png)+len("draft")) {
		t.Fatal("incorrect resources or preview size", raw)
	}
	// Resume from inside the generated document, independent of ZIP entry order.
	split := bytes.Index(data, []byte("第一段"))
	if split < 0 || !bytes.Equal(c.fetch(t, path, fmt.Sprintf("bytes=%d-", split), 206).Body.Bytes(), data[split:]) {
		t.Fatal("wrong Markdown range")
	}
}

func TestExportPostsTextOnly(t *testing.T) {
	c := client(t)
	author := field(t, c.call(t, "POST authors", `{"name":"Alice","platformId":"x"}`, 200), "id")
	p := field(t, c.saved(t, "POST authors/"+author+"/posts", `{"title":"Note","body":[{"type":"paragraph","runs":[{"text":"Original"}]}]}`), "id")
	req := fmt.Sprintf(`{"mode":"posts","authorIds":[%q],"template":[{"key":"postTitle"}]}`, author)
	c.call(t, "POST exports/preview", strings.Replace(req, `"posts"`, `"files"`, 1), 200, `"files":0`, `"directories":0`)
	c.call(t, "POST exports/preview", req, 200, `"files":1`, `"directories":1`, `"name":"access","count":0`, "Note.md")
	id := field(t, c.call(t, "POST exports", req, 202), "taskId")
	if task := waitTask(t, c, id, tasks.Done); task.Result["files"] != 1 {
		t.Fatal(task)
	}
	c.call(t, "PATCH posts/"+p, `{"revision":1,"body":[{"type":"paragraph","runs":[{"text":"Changed"}]}]}`, 200)
	data := c.fetch(t, "/api/exports/"+id+"/archive", "", 200).Body.Bytes()
	md := postArchive(t, data, 1)["Note.md"]
	if !strings.Contains(md, "Original") || strings.Contains(md, "Changed") {
		t.Fatal("archive changed after editing the post", md)
	}
}
