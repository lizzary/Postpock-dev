package app

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"postpock/internal/search"
)

func TestMediaAndNotesAPI(t *testing.T) {
	c := client(t)
	c.call(t, "POST media/query", "{}", 200, `"ids":[]`, `"ratios":[]`, `"groups":[]`, `"postStarts":{}`, `"platforms":[]`)
	c.call(t, "GET media/picks", "", 200, "[]")
	author := field(t, c.call(t, "POST authors", `{"name":"アキ","platformId":"x"}`, 200), "id")
	png := uploadPNG(t)
	first := c.upload(t, "moon.png", png, "image")
	second := c.upload(t, "sun.png", png, "image")
	cover := c.upload(t, "cover.png", png, "image")
	p := decodePost(t, c.saved(t, "POST authors/"+author+"/posts",
		fmt.Sprintf(`{"title":"冬日","coverId":%q,"body":[{"type":"image","fileId":%q},{"type":"file","fileId":%q}]}`, cover, first, second)))
	if len(p.Files) != 3 {
		t.Fatalf("files: %+v", p.Files)
	}
	first, second, cover = p.Files[0].ID, p.Files[1].ID, p.Files[2].ID
	notes := "PUT files/" + first + "/notes"
	// The text box stands to the left of the picture, and the stroke crosses its lower border.
	c.call(t, notes, `{"notes":[{},{"text":" 星が降る夜 ","x":-0.32,"y":1.05,"strokes":[{"width":0.01,"color":"#336699","points":[[-0.1,1],[0.4,1.2]]}]}]}`,
		200, `[{"text":"星が降る夜","x":-0.32,"y":1.05`, `"points":[[-0.1,1],[0.4,1.2]]`)
	c.call(t, "GET posts/"+p.ID, "", 200, `"revision":1`, `"textRevision":1`, `"localModified":false`, `"editedAt":null`)
	c.call(t, "POST media/query", `{"noted":true,"unindexed":true}`, 200, `"ids":["`+first+`"]`, `"image":1`)
	found := c.stream(t, "media/search", `{"noted":true,"unindexed":true,"text":"冬日 星が降る ｍｏｏｎ"}`)["words"]
	for _, part := range []string{`"ids":["` + first + `"]`, `"ratios":[2]`, `"titles":{"` + p.ID + `":[{"start":0,"end":2}]}`, `"field":"notes","excerpt":{"text":"星が降る夜"`} {
		if !strings.Contains(found, part) {
			t.Fatalf("missing %s in %s", part, found)
		}
	}
	// An author is found beside the files. The name doesn't count as a title.
	found = c.stream(t, "media/search", `{"text":"アキ"}`)["words"]
	if !strings.Contains(found, `"ids":[]`) || !strings.Contains(found, `"authors":[{"id":"`+author) {
		t.Fatal(found)
	}
	c.call(t, "POST media/query", `{"postId":"`+p.ID+`"}`, 200, `"ids":["`+first+`","`+second+`"]`, `"image":2`)
	items := fmt.Sprintf(`{"ids":[%q,%q,%q]}`, second, first, cover)
	c.call(t, "POST media/items", items, 200, `[{"id":"`+second+`"`, `"thumbnailUrl":"/media/`+first+`/medium"`,
		`"indexStatus":"none","imageIndex":{"status":"none"},"notes":[]`,
		`"textIndex":{"status":"none"},"imageIndex":{"status":"none"},"notes":[{"text":"星が降る夜"`, `"platform":{"id":"x","name":"X"}`, `"title":"冬日"`, `"x":-0.32,"y":1.05`)
	var picks []search.MediaPick
	if err := json.Unmarshal([]byte(c.call(t, "GET media/picks?seed=0&limit=3", "", 200, p.ID, author)), &picks); err != nil ||
		len(picks) != 1 || !slices.Contains([]string{first, second}, picks[0].ID) {
		t.Fatalf("picks: %+v %v", picks, err)
	}
	for _, raw := range []string{"{}", `{"notes":null}`, `{"notes":[{"text":"x","x":2}]}`, `{"notes":[{"text":"x","unknown":1}]}`,
		`{"notes":[{"strokes":[{"points":[[0.5]],"width":0.2}]}]}`, `{"notes":[{"text":"` + strings.Repeat("😀", 201) + `"}]}`} {
		c.call(t, notes, raw, 400, `"code":"invalid"`)
	}
	c.call(t, "PUT files/"+cover+"/notes", `{"notes":[]}`, 404)
	c.call(t, "POST media/query", `{"kind":"cover"}`, 400)
	c.call(t, "POST media/query", `{"sort":"name"}`, 400)
	c.call(t, "POST media/query", `{"order":"other"}`, 400)
	c.call(t, "POST media/query", `{"text":"x"}`, 400)
	c.call(t, "POST media/search", `{"text":"x","fields":["body"]}`, 400, `"fields"`)
	c.call(t, "POST media/search", `{"text":"x","kind":"cover"}`, 400, `"kind"`)
	c.call(t, "POST media/search", `{"kind":"image"}`, 400, `"text"`)
	c.call(t, "POST media/items", `{"ids":[]}`, 400)
	c.call(t, "POST media/items", `{"ids":[`+strings.Repeat(`"x",`, 500)+`"y"]}`, 400)
	c.call(t, "GET media/picks?seed=bad", "", 400)
	c.call(t, "GET media/picks?limit=201", "", 400)
	token := field(t, c.call(t, "POST posts/delete", `{"ids":["`+p.ID+`"]}`, 200), "token")
	c.call(t, notes, `{"notes":[]}`, 404)
	c.call(t, "POST media/items", items, 200, "[]")
	c.call(t, "POST posts/restore", `{"token":"`+token+`"}`, 200, p.ID)
	c.call(t, "POST media/items", items, 200, "星が降る夜", `"x":-0.32,"y":1.05`, `"points":[[-0.1,1],[0.4,1.2]]`)
	hits, err := (search.WordQuery{Text: "星が降る夜"}).Prepare()
	if err != nil {
		t.Fatal(err)
	}
	if result, err := hits.Run(t.Context(), c.dbs.active.library); err != nil || result.Total != 1 || len(result.Posts) != 1 ||
		len(result.Posts[0].Notes) != 1 || result.Posts[0].Notes[0].FileID != first {
		t.Fatalf("missing restored note: %+v %v", result, err)
	}
	c.call(t, "PATCH posts/"+p.ID, `{"revision":1,"body":[{"type":"file","fileId":"`+second+`"}]}`, 200, `"textRevision":2`)
	if result, err := hits.Run(t.Context(), c.dbs.active.library); err != nil || result.Total != 0 {
		t.Fatalf("removed media left a stale note: %+v %v", result, err)
	}
	if _, err := c.Access.Setup("", "test-password", false, false); err != nil {
		t.Fatal(err)
	}
	c.call(t, notes, `{"notes":[]}`, 401)
	c.call(t, "POST media/items", items, 401)
	c.call(t, "POST media/query", "{}", 401)
	c.call(t, "POST media/search", `{"text":"x"}`, 401)
	c.call(t, "GET media/picks", "", 401)
}
