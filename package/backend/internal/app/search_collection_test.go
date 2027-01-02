package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"postpock/internal/search"
)

func TestSearchMountedMedia(t *testing.T) {
	c := client(t)
	add := func() string {
		author := field(t, c.call(t, "POST authors", `{"name":"Painter","platformId":"x"}`, 200), "id")
		upload := c.upload(t, "winter.png", uploadPNG(t), "image")
		post := decodePost(t, c.saved(t, "POST authors/"+author+"/posts", fmt.Sprintf(`{"title":"Winter","body":[{"type":"image","fileId":%q}]}`, upload)))
		return post.Files[0].ID
	}
	first, second := c.dbs.active.dir.Path, filepath.Join(c.ProgramDir, "second")
	a := add()
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, second), 200)
	b := add()
	other := c.dbs.active.db.ID
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q,"attachments":[%q]}`, first, second), 200)
	if hits := c.words(t, search.WordQuery{Text: "winter"}); hits.Total != 2 || len(hits.Posts) != 2 || hits.Posts[0].DatabaseID == hits.Posts[1].DatabaseID {
		t.Fatalf("mounted hits: %+v", hits)
	}
	c.call(t, "POST media/query", "{}", 200, a, b, `"image":2`)
	if words := c.stream(t, "media/search", `{"text":"winter"}`)["words"]; !strings.Contains(words, a) || !strings.Contains(words, b) {
		t.Fatal(words)
	}
	if words := c.stream(t, "media/search?databaseId="+other, `{"text":"winter"}`)["words"]; !strings.Contains(words, fmt.Sprintf(`"ids":[%q]`, b)) {
		t.Fatal(words)
	}
	c.call(t, "POST media/query?databaseId="+other, "{}", 200, fmt.Sprintf(`"ids":[%q]`, b))
	c.call(t, "GET media/picks?seed=12", "", 200, a, b)
	c.call(t, "POST media/items", fmt.Sprintf(`{"ids":[%q,%q]}`, b, a), 200, `[{"id":"`+b+`"`, a, other)
	c.call(t, "DELETE database/mount/"+other, "", 200)
	c.call(t, "POST media/query?databaseId="+other, "{}", 503)
	c.call(t, "POST media/query", "{}", 200, fmt.Sprintf(`"ids":[%q]`, a))
	if hits := c.words(t, search.WordQuery{Text: "winter"}); hits.Total != 1 {
		t.Fatalf("detached hits: %+v", hits)
	}
}
