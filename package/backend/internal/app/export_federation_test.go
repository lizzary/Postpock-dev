package app

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"postpock/internal/library"
	"postpock/internal/tasks"
)

func TestFederatedExportAndDownloads(t *testing.T) {
	c := client(t)
	first, second := c.dbs.active.dir.Path, filepath.Join(c.ProgramDir, "second")
	create := func(data string) library.Post {
		id := field(t, c.call(t, "POST authors", `{"name":"Alice","platformId":"fanbox"}`, 200), "id")
		upload := c.upload(t, "content.bin", data, "attachment")
		return decodePost(t, c.saved(t, "POST authors/"+id+"/posts", fmt.Sprintf(`{"title":"Story","body":[{"type":"file","fileId":%q}]}`, upload)))
	}
	addKey := func(labels string) {
		err := c.dbs.active.db.Write(t.Context(), func(tx *sql.Tx) error {
			_, err := tx.Exec("INSERT INTO post_keys SELECT pk,'aggregate','plan','paid',? FROM posts", labels)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	a := create("first")
	addKey(`{"value":{"zh-CN":"赞助"}}`)
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, second), 200)
	b := create("second")
	addKey(`{}`)
	other := c.dbs.active.db.ID
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q,"attachments":[%q]}`, first, second), 200)
	c.call(t, "PATCH posts/"+a.ID, fmt.Sprintf(`{"revision":1,"body":[{"type":"file","fileId":%q},{"type":"linkCard","link":{"postId":%q}}]}`, a.Files[0].ID, b.ID), 200)
	ids := fmt.Sprintf(`[%q,%q]`, b.AuthorID, a.AuthorID)
	c.call(t, "POST exports/options", `{"authorIds":`+ids+`}`, 200, `"extension":"md","count":2`, a.AuthorID, b.AuthorID, other)
	c.call(t, "POST exports/options", fmt.Sprintf(`{"mode":"files","authorIds":[%q],"home":true}`, b.AuthorID), 200, `"extension":"bin","count":2`)
	c.call(t, "POST exports/preview", `{"authorIds":`+ids+`,"template":[{"key":"custom:plan"}]}`, 200, "赞助.md", "赞助(1).md")
	day := b.PublishedAt.Format("2006-01-02")
	c.call(t, "POST exports/day-posts", fmt.Sprintf(`{"day":%q,"authorIds":[%q]}`, day, b.AuthorID), 200, b.ID, other)
	body := `{"authorIds":` + ids + `,"template":[{"key":"postTitle"}]}`
	c.call(t, "POST exports/preview", body, 200, `"posts":2`, `"files":4`, "Story(1).md", "content(1).bin")
	c.call(t, "POST exports/preview", fmt.Sprintf(`{"authorIds":%s,"template":[{"key":"postTitle"}],"from":%q,"to":%q,"postIds":[%q]}`, ids, day, day, b.ID), 200, `"posts":1`, `"files":2`, b.ID)
	job := field(t, c.call(t, "POST exports", body, 202), "taskId")
	v := waitTask(t, c, job, tasks.Done)
	if len(v.Authors) != 2 || v.Authors[0].ID != b.AuthorID || v.Result["posts"] != 2 {
		t.Fatal(v)
	}
	archive := "/api/exports/" + job + "/archive"
	data := c.fetch(t, archive, "", 200).Body.Bytes()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	text := map[string]string{}
	for _, entry := range reader.File {
		f, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		text[entry.Name] = string(raw)
	}
	if len(text) != 5 || text["access/content.bin"] != "first" || text["access/content(1).bin"] != "second" ||
		!strings.Contains(text["Story.md"], "Story%281%29.md") || !strings.Contains(text["Story(1).md"], "content%281%29.bin") {
		t.Fatal(text)
	}
	body = `{"mode":"files","authorIds":` + ids + `,"template":[{"key":"exportPosition"}]}`
	job = field(t, c.call(t, "POST exports", body, 202), "taskId")
	waitTask(t, c, job, tasks.Done)
	checkArchive(t, c.fetch(t, "/api/exports/"+job+"/archive", "", 200).Body.Bytes(), []string{"001.bin", "002.bin"}, []string{"first", "second"})
	register := func(ids string) string {
		return "/api/downloads/" + field(t, c.call(t, "POST downloads", `{"fileIds":[`+ids+`]}`, 200), "token")
	}
	both := register(fmt.Sprintf("%q,%q", b.Files[0].ID, a.Files[0].ID))
	onlyA := register(fmt.Sprintf("%q", a.Files[0].ID))
	checkArchive(t, c.fetch(t, both, "", 200).Body.Bytes(), []string{"Alice/Story/content(1).bin", "Alice/Story/content.bin"}, []string{"second", "first"})
	c.call(t, "DELETE database/mount/"+other, "", 200)
	c.fetch(t, both, "", 404)
	c.fetch(t, archive, "", 404)
	checkArchive(t, c.fetch(t, onlyA, "", 200).Body.Bytes(), []string{"Alice/Story/content.bin"}, []string{"first"})
}
