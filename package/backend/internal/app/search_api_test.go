package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"postpock/internal/search"
)

type wordRecorder struct {
	*httptest.ResponseRecorder
	flushed    int
	first      time.Time
	disconnect context.CancelFunc
}

func (w *wordRecorder) Flush() {
	w.flushed++
	if w.flushed == 1 {
		w.first = time.Now()
	}
	if w.disconnect != nil {
		w.disconnect()
	}
	w.ResponseRecorder.Flush()
}

func (c *libraryClient) words(t *testing.T, q search.WordQuery) search.WordResult {
	t.Helper()
	payload, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", testOrigin+"/api/search", bytes.NewReader(payload))
	r.Header.Set("Origin", testOrigin)
	r.Header.Set("Accept-Encoding", "gzip")
	w := &wordRecorder{ResponseRecorder: httptest.NewRecorder()}
	start := time.Now()
	c.ServeHTTP(w, r)
	if w.Code != 200 || w.Header().Get("Content-Encoding") != "" || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/x-ndjson") || w.flushed != 4 {
		t.Fatalf("search %q: %d, %d flushes, %.350s", q.Text, w.Code, w.flushed, w.Body)
	}
	if w.first.Sub(start) > 100*time.Millisecond {
		t.Errorf("first frame after %s", w.first.Sub(start))
	}
	lines := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("wrong frames: %.350s", w.Body)
	}
	for i, kind := range []string{"start", "status", "result", "end"} {
		if field(t, lines[i], "type") != kind {
			t.Fatalf("order: %.350s", w.Body)
		}
	}
	if !strings.Contains(lines[0], `"running":["words"]`) || field(t, lines[1], "status") != "searching" || field(t, lines[2], "method") != "words" {
		t.Fatalf("wrong stream: %.350s", w.Body)
	}
	if q.Fuzzy && !strings.Contains(lines[0], `"meaning":"modelMissing"`) || slices.Contains(q.Fields, "image") && !strings.Contains(lines[0], `"scenes":"modelMissing"`) {
		t.Fatal(lines[0])
	}
	var result search.WordResult
	if err := json.Unmarshal([]byte(lines[2]), &result); err != nil || result.Posts == nil || result.Authors == nil {
		t.Fatalf("result: %.350s %v", lines[2], err)
	}
	return result
}

// stream sends a search and returns its frames by method, "start" among them.
func (c *libraryClient) stream(t *testing.T, path, body string) map[string]string {
	t.Helper()
	r := httptest.NewRequest("POST", testOrigin+"/api/"+path, strings.NewReader(body))
	r.Header.Set("Origin", testOrigin)
	w := httptest.NewRecorder()
	c.ServeHTTP(w, r)
	lines := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
	if w.Code != 200 || len(lines) < 2 || field(t, lines[0], "type") != "start" || field(t, lines[len(lines)-1], "type") != "end" {
		t.Fatalf("%s %s: %d %.350s", path, body, w.Code, w.Body)
	}
	frames := map[string]string{"start": lines[0]}
	for _, line := range lines[1 : len(lines)-1] {
		frames[field(t, line, "method")] = line
	}
	return frames
}

func TestSearchAcrossFields(t *testing.T) {
	c := client(t)
	author := field(t, c.call(t, "POST authors", `{"platformId":"x","name":"Ａlice 🌸"}`, 200), "id")
	img := c.upload(t, "晴空の下.png", uploadPNG(t), "image")
	doc := c.upload(t, "文档.txt", "失われた 地図", "attachment")
	other := c.upload(t, "rain.txt", "underneath", "attachment")
	raw := c.saved(t, "POST authors/"+author+"/posts", fmt.Sprintf(`{"title":"冬の花","subtitle":"Day 1","body":[
        {"type":"paragraph","runs":[{"text":"🥭ＡＢＣ  e\u0301 中文字 ひらがな A\"B a*b ★ \u03c2xy"}]},
        {"type":"image","fileId":"%s","description":"富士山"},
        {"type":"file","fileId":"%s"},{"type":"file","fileId":"%s"}]}`, img, doc, other))
	post := decodePost(t, raw)
	imageID := post.Files[0].ID
	c.call(t, "PUT files/"+imageID+"/notes", `{"notes":[{"text":"第一条"},{"text":"🐟 海水色"}]}`, 200)
	for _, text := range []string{"中", "中文", "中文字", "ひ", "ひら", "ひらが", "a", "ab", "abc", "abc é", "a\"b", "\"", "*", "A*B", "冬の花 海水色", "Day ひ", "冬 abc 海", "\"Day 1\""} {
		if r := c.words(t, search.WordQuery{Text: text}); r.Total != 1 || len(r.Posts) != 1 || r.Posts[0].ID != post.ID {
			t.Fatalf("lost %q: %+v", text, r)
		}
	}
	r := c.words(t, search.WordQuery{Text: "abc é"})
	if !slices.Equal(r.Posts[0].Excerpt.Ranges, []search.Range{{Start: 2, End: 5}, {Start: 7, End: 9}}) {
		t.Fatal(r)
	}
	for _, text := range []string{"σxy", "a*b NOT", "\"day 2\""} {
		if r := c.words(t, search.WordQuery{Text: text}); r.Total != 0 {
			t.Fatalf("unwanted match %q: %+v", text, r)
		}
	}
	// The names of pictures and the text of documents belong to every search that does not leave them out.
	for text, field := range map[string]string{"晴空": "image", "地図": "file"} {
		if r := c.words(t, search.WordQuery{Text: text}); r.Total != 1 || !slices.Equal(r.Posts[0].Fields, []string{field}) {
			t.Fatalf("lost %q: %+v", text, r)
		}
		if r := c.words(t, search.WordQuery{Text: text, Fields: []string{"title", "body", "notes"}}); r.Total != 0 {
			t.Fatalf("unwanted match %q: %+v", text, r)
		}
	}
	r = c.words(t, search.WordQuery{Text: "Alice"})
	if r.Total != 0 || len(r.Authors) != 1 || r.Authors[0].ID != author || len(r.Authors[0].Name.Ranges) != 1 {
		t.Fatal(r)
	}
	r = c.words(t, search.WordQuery{Text: "Day 海水色 富士山 失われた underneath 字", AuthorIDs: []string{author}, Fuzzy: true})
	if r.Total != 1 || len(r.Posts) != 1 {
		t.Fatal(r)
	}
	hit := r.Posts[0]
	if !slices.Equal(hit.Fields, []string{"title", "body", "notes", "file", "image"}) || len(hit.Notes) != 1 || hit.Notes[0].FileID != imageID || hit.Notes[0].Position != 2 ||
		len(hit.Files) != 3 || hit.Files[1].Excerpt == nil || hit.Files[1].Excerpt.Text != "失われた 地図" {
		t.Fatal(hit)
	}
	r = c.words(t, search.WordQuery{Text: "晴空の", Fields: []string{"image"}})
	if r.Total != 1 || len(r.Posts[0].Files) != 1 || r.Posts[0].Files[0].ID != imageID {
		t.Fatal(r)
	}
	c.call(t, "PUT files/"+imageID+"/notes", `{"notes":[]}`, 200)
	if r := c.words(t, search.WordQuery{Text: "海水色"}); r.Total != 0 {
		t.Fatal(r)
	}
}

func TestSearchPlacesAndOrder(t *testing.T) {
	c := client(t)
	one := field(t, c.call(t, "POST authors", `{"platformId":"fanbox","name":"One"}`, 200), "id")
	two := field(t, c.call(t, "POST authors", `{"platformId":"x","name":"Two"}`, 200), "id")
	add := func(author, title, text string, day int) string {
		return field(t, c.saved(t, "POST authors/"+author+"/posts", fmt.Sprintf(`{"title":%q,"publishedAt":"2026-01-0%dT00:00:00Z","body":[{"type":"code","text":%q}]}`, title, day, text)), "id")
	}
	a := add(one, "needle", "", 1)
	b := add(one, "title", "needle", 4)
	d := add(two, "needle", "", 2)
	e := add(two, "title", "needle", 3)
	check := func(q search.WordQuery, ids ...string) {
		t.Helper()
		q.Text = "needle"
		hits := c.words(t, q)
		if hits.Total != len(ids) || len(hits.Posts) != len(ids) {
			t.Fatalf("want %v got %+v", ids, hits)
		}
		for i, id := range ids {
			if hits.Posts[i].ID != id {
				t.Fatalf("want %v got %+v", ids, hits)
			}
		}
	}
	check(search.WordQuery{}, d, a, b, e)
	check(search.WordQuery{Fields: []string{"body"}}, b, e)
	check(search.WordQuery{Fields: []string{"body"}, PlatformIDs: []string{"fanbox"}}, b)
	check(search.WordQuery{Fields: []string{"title", "body", "image", "file", "notes"}, AuthorIDs: []string{two}}, d, e)
	check(search.WordQuery{AuthorIDs: []string{two}}, d, e)
	check(search.WordQuery{PlatformIDs: []string{"fanbox"}, AuthorIDs: []string{two}}, d, a, b, e)
	check(search.WordQuery{Fields: []string{"image"}})
	check(search.WordQuery{AuthorIDs: []string{"missing"}})

	// Names of authors and platforms are looked for in the same places.
	names := func(q search.WordQuery, authors, platforms int) {
		t.Helper()
		data, _ := json.Marshal(q)
		r := httptest.NewRequest("POST", testOrigin+"/api/search", strings.NewReader(string(data)))
		r.Header.Set("Origin", testOrigin)
		w := httptest.NewRecorder()
		c.ServeHTTP(w, r)
		var found struct{ Authors, Platforms []any }
		if err := json.Unmarshal([]byte(strings.Split(w.Body.String(), "\n")[2]), &found); err != nil || len(found.Authors) != authors || len(found.Platforms) != platforms {
			t.Fatalf("%+v: want %d authors and %d platforms, got %+v %v", q, authors, platforms, found, err)
		}
	}
	names(search.WordQuery{Text: "one"}, 1, 0)
	names(search.WordQuery{Text: "one", AuthorIDs: []string{two}}, 0, 0)
	names(search.WordQuery{Text: "fanbox"}, 0, 1)
	names(search.WordQuery{Text: "fanbox", PlatformIDs: []string{"fanbox"}}, 0, 1)
	names(search.WordQuery{Text: "fanbox", PlatformIDs: []string{"x"}}, 0, 0)
	names(search.WordQuery{Text: "fanbox", AuthorIDs: []string{one}}, 0, 0)
}

func TestSearchValidationAndCancellation(t *testing.T) {
	c := client(t)
	for _, body := range []string{`{}`, `{"text":" "}`, `{"text":"x","foo":1}`, `{"text":"a","fields":["bad"]}`, `{"text":"x","authorIds":[""]}`, `{"text":"\u0000"}`, `{"pictureId":" "}`} {
		c.call(t, "POST search", body, 400, `"code":"invalid"`)
	}
	c.call(t, "POST search?x=1", `{"text":"x"}`, 400)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := httptest.NewRequestWithContext(ctx, "POST", testOrigin+"/api/search", strings.NewReader(`{"text":"hello"}`))
	r.Header.Set("Origin", testOrigin)
	w := &wordRecorder{ResponseRecorder: httptest.NewRecorder(), disconnect: cancel}
	c.ServeHTTP(w, r)
	if w.flushed != 1 || !strings.Contains(w.Body.String(), `"type":"start"`) {
		t.Fatal(w.Body)
	}
	if _, err := c.Access.Setup("", "protection", false, false); err != nil {
		t.Fatal(err)
	}
	c.call(t, "POST search", `{"text":"x"}`, 401, `"code":"unauthorized"`)
}

func TestPictureAndFuzzyWithoutModels(t *testing.T) {
	c := client(t)
	r := httptest.NewRequest("POST", testOrigin+"/api/search", strings.NewReader(`{"pictureId":"upload_query"}`))
	r.Header.Set("Origin", testOrigin)
	w := &wordRecorder{ResponseRecorder: httptest.NewRecorder()}
	c.ServeHTTP(w, r)
	if w.Code != 200 || w.flushed != 2 || !strings.Contains(w.Body.String(), `"running":[]`) ||
		!strings.Contains(w.Body.String(), `"picture":"modelMissing"`) || !strings.Contains(w.Body.String(), `"words":"noText"`) ||
		!strings.Contains(w.Body.String(), `"type":"end"`) {
		t.Fatal(w.Body)
	}
	if f := c.stream(t, "media/search", `{"pictureId":"upload_query"}`); len(f) != 1 || !strings.Contains(f["start"], `"picture":"modelMissing"`) {
		t.Fatal(f)
	}
	c.call(t, "POST media/search", `{"pictureId":" "}`, 400, `"pictureId"`)
	if f := c.stream(t, "media/search", `{"text":"kitten","fuzzy":true}`); !strings.Contains(f["words"], `"ids":[]`) || !strings.Contains(f["start"], `"meaning":"modelMissing"`) || !strings.Contains(f["start"], `"scenes":"modelMissing"`) {
		t.Fatal(f)
	}
	c.call(t, "POST media/search", `{"text":"x","TextModel":"qwen3_06b"}`, 400)
}

func TestSearchFailureStillEndsStream(t *testing.T) {
	c := client(t)
	err := c.dbs.active.db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO authors(id,platform_id,name) VALUES('author',1,'Writer');
        INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language)
            VALUES('bad',1,'corrupt','corrupt',1,1,'malformed body','en');
        INSERT INTO fts_posts(rowid,title,body) VALUES(1,'corrupt','')`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", testOrigin+"/api/search", strings.NewReader(`{"text":"corrupt"}`))
	r.Header.Set("Origin", testOrigin)
	w := &wordRecorder{ResponseRecorder: httptest.NewRecorder()}
	c.ServeHTTP(w, r)
	lines := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
	if w.Code != 200 || w.flushed != 4 || len(lines) != 4 || field(t, lines[2], "status") != "failed" ||
		field(t, lines[2], "code") != "internal" || field(t, lines[3], "type") != "end" || strings.Contains(w.Body.String(), "malformed") {
		t.Fatal(w.Body)
	}
}

func TestSearchResponseTimes(t *testing.T) {
	c := client(t)
	if err := c.dbs.active.db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<500)
            INSERT INTO authors(id,platform_id,name) SELECT 'author_'||i,1,'作者'||i FROM n;
            WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<20000)
            INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language)
            SELECT 'post_'||i,i%500+1,'作者文章'||i,i,i,i,'[{"type":"code","text":"作品集"}]','zh' FROM n;
            INSERT INTO fts_posts(rowid,title,body) SELECT pk,title,'作品集' FROM posts`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{"作者", "作者文", "作品集 文"} {
		start := time.Now()
		result := c.words(t, search.WordQuery{Text: word})
		elapsed := time.Since(start)
		if result.Total != 20000 || len(result.Posts) != 60 || result.Posts[0].ID != "post_20000" || word == "作者" && len(result.Authors) != 6 {
			t.Fatalf("bad result: %d/%d", result.Total, len(result.Posts))
		}
		t.Logf("20,000 posts / %q: %v", word, elapsed)
		if elapsed > 200*time.Millisecond {
			t.Errorf("search exceeded 200 ms")
		}
	}
}
