package app

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"postpock/internal/ingest"
	"postpock/internal/tasks"
)

func importFixtureFile(t *testing.T, dir, name, contents string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestImportExportedPosts(t *testing.T) {
	c := client(t)
	src := field(t, c.call(t, "POST authors", `{"name":"Alice","platformId":"fanbox"}`, 200), "id")
	dst := field(t, c.call(t, "POST authors", `{"name":"Bob","platformId":"x"}`, 200), "id")
	create := "POST authors/" + src + "/posts"
	target := field(t, c.saved(t, create, `{"title":"Target"}`), "id")
	png := uploadPNG(t)
	image := c.upload(t, "图 #50% (1)&.png", png, "image")
	card := c.upload(t, "图 #50% (1)&.png", png, "image")
	attachment := c.upload(t, "notes.bin", "original data", "attachment")
	p := decodePost(t, c.saved(t, create, fmt.Sprintf(`{"title":"A [title]","subtitle":"随笔 & 记录","coverId":%q,
		"publishedAt":"2025-05-01T06:00:00.123Z","archivedAt":"2026-12-01T07:00:00Z","body":[
		{"type":"paragraph","runs":[{"text":"字🙂","bold":true,"underline":true,"size":14,"link":{"postId":%q}}]},
		{"type":"image","fileId":%q,"description":"插图"},
		{"type":"file","fileId":%q,"title":"附件"},
		{"type":"linkCard","link":{"url":"https://example.org/a(b)?x=1&y=2"},"title":"Card -->","description":"one\ntwo","fileId":%q},
		{"type":"linkCard","link":{"postId":%q}}]}`, image, target, image, attachment, card, target)))
	req := fmt.Sprintf(`{"authorIds":[%q],"template":[{"key":"authorName"},{"text":"/"},{"key":"postTitle"}]}`, src)
	id := field(t, c.call(t, "POST exports", req, 202), "taskId")
	waitTask(t, c, id, tasks.Done)
	files := postArchive(t, c.fetch(t, "/api/exports/"+id+"/archive", "", 200).Body.Bytes(), 5)
	dir := t.TempDir()
	for name, data := range files {
		importFixtureFile(t, dir, name, data)
	}

	// Import the referring post first, while both originals still exist.
	req = fmt.Sprintf(`{"platformId":"x","authorId":%q,"paths":[%q,%q]}`, dst,
		filepath.Join(dir, "Alice", "A [title].md"), filepath.Join(dir, "Alice", "Target.md"))
	id = field(t, c.call(t, "POST posts/import", req, 202), "taskId")
	v := waitTask(t, c, id, tasks.Done)
	if v.Type != "import" || v.Result["saved"] != 2 || v.Result["files"] != 3 || len(v.Imports) != 2 {
		t.Fatalf("unexpected batch result %+v", v)
	}
	q := decodePost(t, c.call(t, "GET posts/"+v.Imports[0].PostID, "", 200))
	newTarget := v.Imports[1].PostID
	if q.ID == p.ID || newTarget == target || q.AuthorID != dst || q.Title != p.Title || q.Subtitle != p.Subtitle ||
		!q.PublishedAt.Equal(p.PublishedAt) || !q.ArchivedAt.Equal(p.ArchivedAt) || len(q.Files) != 3 ||
		q.ExplicitCoverID == nil || *q.ExplicitCoverID != q.Files[0].ID {
		t.Fatalf("incorrect imported post %+v", q)
	}
	c.call(t, "GET posts/"+newTarget, "", 200, `"title":"Target"`, dst)
	for i, f := range q.Files {
		if f.ID == p.Files[i].ID || f.Role != p.Files[i].Role || f.Filename() != p.Files[i].Filename() ||
			c.fetch(t, "/api/files/"+f.ID+"/download", "", 200).Body.String() != []string{png, "original data", png}[i] {
			t.Fatal("file changed", f)
		}
		p.Body[i+1].FileID = f.ID
	}
	p.Body[0].Runs[0].Link.PostID = newTarget
	p.Body[4].Link.PostID = newTarget
	if !reflect.DeepEqual(q.Body, p.Body) {
		t.Fatalf("expected %+v, got %+v", p.Body, q.Body)
	}
}

func TestImportPartialBatch(t *testing.T) {
	c := client(t)
	author := field(t, c.call(t, "POST authors", `{"name":"Alice","platformId":"x"}`, 200), "id")
	dir := t.TempDir()
	importFixtureFile(t, dir, "图 1.png", uploadPNG(t))
	doc := importFixtureFile(t, t.TempDir(), "a.bin", "outside")
	bad := importFixtureFile(t, dir, "bad.md", "# Bad\n\n![first](图%201.png)\n\n[missing](absent.bin)")
	good := importFixtureFile(t, dir, "sub/good.md", "# Good\n\n![pic](../图%201.png)\n\n[file](<"+filepath.ToSlash(doc)+">)\n\n[site](https://example.org/)")
	req := fmt.Sprintf(`{"platformId":"x","authorId":%q,"paths":[%q,%q]}`, author, bad, good)
	c.call(t, "POST posts/import", strings.Replace(req, `"x"`, `"fanbox"`, 1), 400)
	c.call(t, "POST posts/import", fmt.Sprintf(`{"platformId":"x","authorId":%q,"paths":[]}`, author), 400)
	id := field(t, c.call(t, "POST posts/import", req, 202), "taskId")
	v := waitTask(t, c, id, tasks.Done)
	if v.Result["saved"] != 1 || v.Result["failed"] != 1 || v.Result["files"] != 2 || len(v.Imports) != 2 ||
		v.Imports[0] != (tasks.ImportResult{Name: "bad.md", Reason: "notFound"}) || v.Imports[1].Reason != "" || v.Imports[1].Name != "" {
		t.Fatalf("unexpected batch result %+v", v)
	}
	c.call(t, "GET authors/"+author+"/posts", "", 200, `"total":1`)
	p := decodePost(t, c.call(t, "GET posts/"+v.Imports[1].PostID, "", 200, "https://example.org/"))
	if p.Title != "Good" || len(p.Files) != 2 || p.Files[0].Filename() != "图 1.png" ||
		c.fetch(t, "/api/files/"+p.Files[1].ID+"/download", "", 200).Body.String() != "outside" {
		t.Fatal(p)
	}
}

func TestImportFindsMarkdown(t *testing.T) {
	c := client(t)
	dir := t.TempDir()
	for _, name := range []string{"b.md", "Alice/2026年10月/春.MD", "Alice/a.md", "Alice/a.txt", "access/notes.md", "Alice/access/sub/x.md"} {
		importFixtureFile(t, dir, name, "# "+name)
	}
	importFixtureFile(t, dir, "library/postpock.db", "")
	importFixtureFile(t, dir, "library/media/file.md", "# Original")
	find := func(path string, status int) ingest.Found {
		t.Helper()
		var found ingest.Found
		raw := c.call(t, "GET posts/import/files?path="+url.QueryEscape(path), "", status)
		if status == 200 {
			if err := json.Unmarshal([]byte(raw), &found); err != nil {
				t.Fatal(err, raw)
			}
		}
		return found
	}
	names := func(found ingest.Found) []string {
		var out []string
		for _, f := range found.Files {
			name, err := filepath.Rel(dir, f.Path)
			if err != nil || f.Name != filepath.Base(f.Path) || f.Size != int64(len("# "+filepath.ToSlash(name))) || f.ModifiedAt.IsZero() {
				t.Fatal(f, err)
			}
			out = append(out, filepath.ToSlash(name))
		}
		return out
	}
	if got := find(dir, 200); got.Truncated || !slices.Equal(names(got), []string{"Alice/2026年10月/春.MD", "Alice/a.md", "b.md"}) {
		t.Fatal(got)
	}
	// Attachments can still be imported by asking for them.
	if got := find(filepath.Join(dir, "access"), 200); !slices.Equal(names(got), []string{"access/notes.md"}) {
		t.Fatal(got)
	}
	if got := find(filepath.Join(dir, "library"), 200); got.Files == nil || len(got.Files) != 0 {
		t.Fatal(got)
	}
	find(filepath.Join(dir, "missing"), 404)
	find("relative", 400)
	find(filepath.Join(dir, "b.md"), 400)
	c.call(t, "GET posts/import/files", "", 400)
}

func TestImportLocalReferences(t *testing.T) {
	c := client(t)
	author := field(t, c.call(t, "POST authors", `{"name":"A","platformId":"x"}`, 200), "id")
	dir := t.TempDir()
	path := importFixtureFile(t, dir, "素材 1.txt", "test file")
	uri := "file:///" + strings.ReplaceAll(filepath.ToSlash(path), " ", "%20")
	good := importFixtureFile(t, dir, "article.MD", "[text]("+uri+")\n\n`![ignore](not-found.png)`")
	bad := importFixtureFile(t, dir, "broken.md", `[ref](other.md)<!--postpock:v1:run {"chars":3,"link":{"postId":"p2"}}-->`)
	denied := importFixtureFile(t, dir, "private.md", "[database](<"+filepath.ToSlash(filepath.Join(c.dbs.active.dir.Root.Name(), "postpock.db"))+">)")
	badMarker := importFixtureFile(t, dir, "marker.md", "<!--postpock:v2:post {}-->\n\n# Oops")
	req := fmt.Sprintf(`{"platformId":"x","authorId":%q,"paths":[%q,%q,%q,%q]}`, author, bad, denied, badMarker, good)
	id := field(t, c.call(t, "POST posts/import", req, 202), "taskId")
	v := waitTask(t, c, id, tasks.Done)
	if len(v.Imports) != 4 || v.Imports[0].Reason != "notFound" || v.Imports[1].Reason != "accessDenied" ||
		v.Imports[2].Reason != "invalidMarkdown" || v.Result["saved"] != 1 || v.Result["files"] != 1 {
		t.Fatalf("unexpected batch result %+v", v)
	}
	p := decodePost(t, c.call(t, "GET posts/"+v.Imports[3].PostID, "", 200))
	if p.Title != "article" || len(p.Files) != 1 || p.Files[0].Filename() != "素材 1.txt" {
		t.Fatal(p)
	}
}

func TestImportUnreadableDocuments(t *testing.T) {
	c := client(t)
	author := field(t, c.call(t, "POST authors", `{"name":"Alice","platformId":"x"}`, 200), "id")
	locked, err := os.ReadFile("../../testdata/doctext/password.pdf")
	if err != nil {
		t.Fatal(err)
	}
	// The declared size is enough to be refused, nothing is unpacked.
	var large bytes.Buffer
	z := zip.NewWriter(&large)
	if _, err := z.CreateRaw(&zip.FileHeader{Name: "word/document.xml", UncompressedSize64: 1 << 30}); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	files := map[string]string{"locked.pdf": string(locked), "notes.txt": "readable", "broken.docx": "not a document", "large.docx": large.String()}
	for name, data := range files {
		importFixtureFile(t, dir, name, data)
	}
	paths, err := json.Marshal([]string{
		importFixtureFile(t, dir, "broken.md", "[a](notes.txt)\n\n[b](broken.docx)"),
		importFixtureFile(t, dir, "large.md", "[a](large.docx)"),
		importFixtureFile(t, dir, "locked.md", "[a](locked.pdf)\n\n[b](notes.txt)"),
	})
	if err != nil {
		t.Fatal(err)
	}
	req := fmt.Sprintf(`{"platformId":"x","authorId":%q,"paths":%s}`, author, paths)
	v := waitTask(t, c, field(t, c.call(t, "POST posts/import", req, 202), "taskId"), tasks.Done)
	if len(v.Imports) != 3 || v.Imports[0] != (tasks.ImportResult{Name: "broken.md", Reason: "unreadableDocument"}) ||
		v.Imports[1] != (tasks.ImportResult{Name: "large.md", Reason: "unreadableDocument"}) || v.Imports[2].Reason != "" ||
		v.Result["saved"] != 1 || v.Result["failed"] != 2 || v.Result["files"] != 2 {
		t.Fatalf("unexpected batch result %+v", v)
	}
	c.call(t, "GET authors/"+author+"/posts", "", 200, `"total":1`)
	p := decodePost(t, c.call(t, "GET posts/"+v.Imports[2].PostID, "", 200))
	if len(p.Files) != 2 {
		t.Fatal(p)
	}
	for _, f := range p.Files {
		if data := c.fetch(t, "/api/files/"+f.ID+"/download", "", 200).Body.String(); data != files[f.Filename()] || data == "" {
			t.Fatalf("%s changed", f.Filename())
		}
	}
	// Only the content of the locked file is left out of the search, and it
	// is known why. Nothing else came from the posts that failed.
	var got []string
	err = c.dbs.active.db.Read(t.Context(), func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT f.name || ':' || d.status || ':' || coalesce(d.reason,'')
			FROM file_texts d JOIN files f ON f.pk=d.file_id ORDER BY f.position`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				return err
			}
			got = append(got, s)
		}
		return rows.Err()
	})
	if err != nil || !slices.Equal(got, []string{"locked:failed:encrypted", "notes:ready:"}) {
		t.Fatal(got, err)
	}
	kept := 0
	for _, folder := range []string{"media", "temp/uploads"} {
		if err := fs.WalkDir(c.dbs.active.dir.Root.FS(), folder, func(_ string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				kept++
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if kept != 2 {
		t.Fatalf("%d originals on disk", kept)
	}
}

func TestImportRollsBackFailedSave(t *testing.T) {
	c := client(t)
	author := field(t, c.call(t, "POST authors", `{"name":"Alice","platformId":"x"}`, 200), "id")
	dir := t.TempDir()
	importFixtureFile(t, dir, "image.png", uploadPNG(t))
	md := importFixtureFile(t, dir, "bad.md", "# Bad\n\n![pic](image.png)")
	// Fail after the original has moved into media and the post row has been inserted.
	err := c.dbs.active.db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`CREATE TRIGGER reject_file BEFORE INSERT ON files BEGIN SELECT RAISE(ABORT,'reject file'); END`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	req := fmt.Sprintf(`{"platformId":"x","authorId":%q,"paths":[%q]}`, author, md)
	id := field(t, c.call(t, "POST posts/import", req, 202), "taskId")
	v := waitTask(t, c, id, tasks.Failed)
	if v.Error != "nothingSaved" || v.Result["failed"] != 1 || len(v.Imports) != 1 || v.Imports[0].Reason != "importFailed" {
		t.Fatal(v)
	}
	c.call(t, "GET authors/"+author+"/posts", "", 200, `"total":0`)
	for _, folder := range []string{"media", "temp/uploads", "cache/thumbs"} {
		if err := fs.WalkDir(c.dbs.active.dir.Root.FS(), folder, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				t.Errorf("failed import left %s", path)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMCPImport(t *testing.T) {
	c := client(t)
	c.call(t, "PUT access/mcp", `{"enabled":true}`, 200)
	author := field(t, c.call(t, "POST authors", `{"name":"Alice","platformId":"x"}`, 200), "id")
	other := field(t, c.call(t, "POST authors", `{"name":"Bob","platformId":"x"}`, 200), "id")
	dir := t.TempDir()
	importFixtureFile(t, dir, "attachment.bin", "file")
	md := importFixtureFile(t, dir, "draft.md", "# Draft\n\n[link](attachment.bin)")
	input := fmt.Sprintf(`{"name":"writer","permissions":["post.create"],"platformIds":["x"],"authorIds":[%q]}`, author)
	m := issueKey(t, c, input)
	reader := issueKey(t, c, strings.Replace(input, "post.create", "post.read", 1))
	req := fmt.Sprintf(`{"platformId":"x","authorId":%q,"paths":[%q]}`, author, md)
	reader.tool(t, "import_posts", req, true)
	m.tool(t, "import_posts", strings.Replace(req, author, other, 1), true)
	id := field(t, m.tool(t, "import_posts", req, false), "taskId")
	v := waitTask(t, c, id, tasks.Done)
	args := fmt.Sprintf(`{"taskId":%q}`, id)
	out := m.tool(t, "get_import", args, false)
	if field(t, out, "state") != tasks.Done || v.Result["files"] != 1 || len(v.Imports) != 1 ||
		v.Imports[0].PostID == "" || !strings.Contains(out, v.Imports[0].PostID) {
		t.Fatal(out, v)
	}
	issueKey(t, c, input).tool(t, "get_import", args, true)

	// Keep a second submission queued until the platform is removed from the scope.
	hold, release := context.WithCancel(t.Context())
	defer release()
	for range 2 {
		_, err := c.dbs.active.tasks.Submit(tasks.Job{Type: "import", Run: func(ctx context.Context, _ *tasks.Task) (tasks.Result, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-hold.Done():
				return nil, nil
			}
		}})
		if err != nil {
			t.Fatal(err)
		}
	}
	queued := field(t, m.tool(t, "import_posts", req, false), "taskId")
	c.call(t, "PATCH mcp/keys/"+m.keyID, `{"platformIds":[]}`, 200, `"authorIds":[]`)
	m.tool(t, "get_import", args, true)
	release()
	waitTask(t, c, queued, tasks.Failed)
	c.call(t, "GET authors/"+author+"/posts", "", 200, `"total":1`)
}
