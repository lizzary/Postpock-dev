package fanbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"postpock/internal/connector/internal/site"
)

const (
	paginate = api + "/post.paginateCreator?creatorId=artist"
	pageOne  = api + "/post.listCreator?creatorId=artist&limit=10"
	pageTwo  = pageOne + "&maxId=1"
	metadata = `"id":"42","user":{"userId":18},"creatorId":"artist","title":"晨光","publishedDatetime":"2026-01-19T21:00:01+09:00",
		"updatedDatetime":"2026-01-20T03:00:00+09:00","feeRequired":300,"isRestricted":false`
	hidden = `{"id":"1","creatorId":"artist","title":"Private","publishedDatetime":"2025-10-03T14:00:00+09:00","feeRequired":500,"isRestricted":true,"body":null}`
)

var artist = site.Author{Handle: "artist", ID: "18"}

func TestPosts(t *testing.T) {
	for _, wrapped := range []bool{false, true} {
		pages := fmt.Sprintf(`[%q,%q]`, pageOne, pageTwo)
		data := map[string]string{
			paginate: pages,
			pageOne:  `[{` + metadata + `}]`,
			pageTwo:  `[{` + metadata + `},` + hidden + `]`,
		}
		if wrapped {
			data[paginate] = `{"pageUrls":` + pages + `}`
			for _, p := range []string{pageOne, pageTwo} {
				data[p] = `{"posts":` + data[p] + `}`
			}
		}
		var calls []string
		var counts []int
		list, err := posts(t.Context(), artist, site.PostRange{}, func(url string) (json.RawMessage, error) {
			calls = append(calls, url)
			return json.RawMessage(data[url]), nil
		}, func(n int) { counts = append(counts, n) })
		if err != nil || len(list) != 2 || !slices.Equal(calls, []string{paginate, pageOne, pageTwo}) || !slices.Equal(counts, []int{1, 2}) {
			t.Fatalf("wrapped=%t list=%+v, err=%v calls=%v counts=%v", wrapped, list, err, calls, counts)
		}
		p := list[0]
		if p.ID != "42" || p.Title != "晨光" || p.Plan != "300" || p.URL != home+"@artist/posts/42" || p.Reason != "" ||
			p.PublishedAt.UTC().Format(time.RFC3339) != "2026-01-19T12:00:01Z" || p.UpdatedAt.UTC().Hour() != 18 ||
			list[1].Reason != "noAccess" || list[1].Plan != "500" || !list[1].UpdatedAt.IsZero() {
			t.Fatalf("metadata %+v", list)
		}
	}
	for _, s := range []string{`[]`, `{"pageUrls":[]}`} {
		list, err := posts(t.Context(), artist, site.PostRange{}, func(string) (json.RawMessage, error) { return json.RawMessage(s), nil }, nil)
		if err != nil || list == nil || len(list) != 0 {
			t.Fatalf("empty list %+v, %v", list, err)
		}
	}
}

func TestPostsPublicationRange(t *testing.T) {
	const third = pageOne + "&maxId=2"
	const fourth = pageOne + "&maxId=0"
	from := time.Date(2026, time.January, 19, 12, 0, 1, 0, time.UTC)
	span := site.PostRange{From: from, Until: from.Add(time.Second)}
	newer := strings.NewReplacer(`"42"`, `"43"`, "21:00:01", "21:00:02").Replace(metadata)
	sameTime := strings.Replace(metadata, `"42"`, `"2"`, 1)
	var counts []int
	list, err := posts(t.Context(), artist, span, func(target string) (json.RawMessage, error) {
		switch target {
		case paginate:
			return fmt.Appendf(nil, `[%q,%q,%q,%q]`, pageOne, pageTwo, third, fourth), nil
		case pageOne:
			return json.RawMessage(`[{` + newer + `}]`), nil
		case pageTwo:
			return json.RawMessage(`[{` + metadata + `}]`), nil
		case third:
			return json.RawMessage(`[{` + metadata + `},{` + sameTime + `},` + hidden + `]`), nil
		default:
			t.Fatalf("requested page after crossing the lower bound: %s", target)
			return nil, nil
		}
	}, func(n int) { counts = append(counts, n) })
	if err != nil || len(list) != 2 || list[0].ID != "42" || list[1].ID != "2" || !slices.Equal(counts, []int{0, 1, 2}) {
		t.Fatalf("posts=%+v counts=%v err=%v", list, counts, err)
	}
}

func TestInvalidCheckpoint(t *testing.T) {
	for _, s := range []string{
		`null`, `{}`, `{"pageUrls":null}`, `{"pageUrls":["https://api.fanbox.cc/post.info"]}`,
		`["https://api.fanbox.cc@evil.test/post.listCreator"]`, `["https://api.fanbox.cc/post.listCreator?creatorId=other"]`,
		`["https://api.fanbox.cc/post.listCreator?creatorId=artist&creatorId=other"]`,
		`["https://api.fanbox.cc/post.listCreator?creatorId=artist&userId=19"]`,
		`["https://api.fanbox.cc/post.listCreator?userId=18&userId=19"]`,
		`["https://api.fanbox.cc/post.listCreator#extra"]`,
	} {
		list, err := posts(t.Context(), artist, site.PostRange{}, func(target string) (json.RawMessage, error) {
			if target != paginate {
				t.Fatalf("followed %s", target)
			}
			return json.RawMessage(s), nil
		}, nil)
		if !errors.Is(err, site.ErrIncomplete) || list != nil {
			t.Fatalf("invalid pagination %s: %+v %v", s, list, err)
		}
	}
	for _, s := range []string{
		`null`, `{}`, `{"posts":null}`, `[{}]`, `{"other":[]}`,
		`[{` + strings.Replace(metadata, `"artist"`, `"other"`, 1) + `}]`,
		`[{` + strings.Replace(metadata, `"userId":18`, `"userId":19`, 1) + `}]`,
		`[{` + strings.Replace(metadata, `"isRestricted"`, `"unknown"`, 1) + `}]`,
	} {
		list, err := posts(t.Context(), artist, site.PostRange{}, func(target string) (json.RawMessage, error) {
			switch target {
			case paginate:
				return fmt.Appendf(nil, `[%q,%q]`, pageOne, pageTwo), nil
			case pageOne:
				return json.RawMessage(`[{` + metadata + `}]`), nil
			}
			return json.RawMessage(s), nil
		}, nil)
		if !errors.Is(err, site.ErrIncomplete) || list != nil {
			t.Fatalf("partial checkpoint for %s: %+v %v", s, list, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	list, err := posts(ctx, artist, site.PostRange{}, func(target string) (json.RawMessage, error) {
		if target == paginate {
			return fmt.Appendf(nil, `[%q,%q]`, pageOne, pageTwo), nil
		}
		if target == pageTwo {
			t.Fatal("continued reading after cancellation")
		}
		return json.RawMessage("[]"), nil
	}, func(int) { cancel() })
	if !errors.Is(err, context.Canceled) || list != nil {
		t.Fatal("canceled list returned")
	}
	if _, err := (Platform{}).OpenBatch(artist, []string{"42"}, site.PostRange{}).Read(ctx, nil, "42", nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func recordJSON(kind, body string) string {
	return `{` + metadata + `,"type":"` + kind + `","body":` + body + `}`
}

func sample(t *testing.T, raw string, kinds ...string) site.Draft {
	t.Helper()
	got, err := parsePost([]byte(raw), artist, "42")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Body) != len(kinds) || len(got.Body) == 0 {
		t.Fatalf("got body %+v, want %v", got.Body, kinds)
	}
	for i, b := range got.Body {
		if kinds[i] != b.Type {
			t.Fatalf("block %d=%s, want %s", i, b.Type, kinds[i])
		}
	}
	ids := map[string]bool{}
	for _, f := range got.Files {
		if f.SourceID == "" || ids[f.SourceID] || strings.Contains(f.SourceID, "?") || f.Referer != got.URL {
			t.Fatalf("bad file %+v", f)
		}
		ids[f.SourceID] = true
	}
	if _, err := got.Body.Encode(ids); err != nil {
		t.Fatalf("invalid body %+v: %v", got.Body, err)
	}
	if got.CoverID != "" && !ids[got.CoverID] {
		t.Fatal("no cover file")
	}
	if len(got.Keys) != 2 || got.Keys[0].Kind != "aggregate" || got.Keys[1].Kind != "data" || got.Keys[0].ValueLabels["zh-CN"] != "300 日元" ||
		got.Keys[1].Labels["en"] == "" || got.Keys[1].ValueLabels["zh-CN"] == "" {
		t.Fatalf("keys %+v", got.Keys)
	}
	return got
}

func TestPostFormats(t *testing.T) {
	raw := recordJSON("text", `{"text":"看这里 https://artist.fanbox.cc/posts/88。\n下一行"}`)
	for _, text := range []string{raw, `{"post":` + raw + `}`} {
		got := sample(t, text, "paragraph", "paragraph")
		if links := got.Body.Links(); len(links) != 1 || links[0].RemoteID != "88" || got.Body[1].Runs[0].Text != "下一行" {
			t.Fatalf("text: %+v", got.Body)
		}
	}
	got := sample(t, recordJSON("image", `{"text":"caption","images":[{"id":"a","name":"first","originalUrl":"https://downloads.fanbox.cc/a.png?key=1","width":4,"height":3,"thumbnailUrl":"https://i.pximg.net/a.png"},{"id":"b","originalUrl":"https://downloads.fanbox.cc/b.jpeg"}]}`), "image", "image", "paragraph")
	if len(got.Files) != 2 || got.Files[0].Width != 4 || got.Files[0].Height != 3 || got.Files[0].URL != "https://downloads.fanbox.cc/a.png?key=1" || got.Files[1].Extension != "jpeg" {
		t.Fatalf("images: %+v", got.Files)
	}
	got = sample(t, recordJSON("file", `{"text":"caption","files":[
		{"id":"a","name":"paper.zip","extension":"zip","size":37,"url":"https://downloads.fanbox.cc/a.zip"},
		{"id":"b","name":"sound","extension":"mp3","url":"https://downloads.fanbox.cc/b.mp3"},
		{"id":"c","name":"clip","url":"https://downloads.fanbox.cc/c.mp4"}]}`), "file", "audio", "video", "paragraph")
	if len(got.Files) != 3 || got.Files[0].Name != "paper" || got.Files[0].Size != 37 || got.Files[0].Role != "attachment" || got.Files[1].Role != "audio" || got.Files[2].Role != "video" {
		t.Fatalf("files: %+v", got.Files)
	}
	got = sample(t, recordJSON("video", `{"text":"caption","video":{"serviceProvider":"youtube","videoId":"abc"}}`), "linkCard", "paragraph")
	if got.Body[0].Link.URL != "https://www.youtube.com/watch?v=abc" {
		t.Fatal(got.Body)
	}
}

func TestArticle(t *testing.T) {
	const body = `{"blocks":[
		{"type":"header","text":"标题"},
		{"type":"p","text":"🍒春夏秋冬","styles":[{"type":"bold","offset":2,"length":2}],"links":[{"url":"https://example.org/","offset":3,"length":2}]},
		{"type":"image","imageId":"a"},{"type":"file","fileId":"b"},{"type":"image","imageId":"a"},
		{"type":"url_embed","urlEmbedId":"c"},{"type":"url_embed","urlEmbedId":"d"},{"type":"unknown"}],
		"imageMap":{"a":{"id":"a","originalUrl":"https://downloads.fanbox.cc/a.jpg?sig=secret"}},
		"fileMap":{"b":{"id":"b","url":"https://downloads.fanbox.cc/b.mp4"}},
		"urlEmbedMap":{
			"c":{"type":"fanbox.post","postInfo":{"id":"77","creatorId":"second","title":"title","excerpt":"intro","cover":{"type":"cover_image","url":"https://pixiv.pximg.net/c/1200x630_90_a2_g5/fanbox/card.jpeg"}}},
			"d":{"type":"html.card","html":"<iframe src='https://example.org/card'></iframe>"}
		}}`
	raw := `{"post":{` + metadata + `,"type":"article","coverImageUrl":"https://pixiv.pximg.net/c/600x315_90_a2_g5/fanbox/test.jpeg?token=1","body":` + body + `}}`
	got := sample(t, raw, "heading", "paragraph", "image", "video", "image", "linkCard", "linkCard")
	if got.Body[0].Level != 2 || len(got.Files) != 5 || got.Files[0].URL != "https://pixiv.pximg.net/fanbox/test.jpeg?token=1" || got.Files[4].Role != "linkImage" ||
		got.Files[4].URL != "https://pixiv.pximg.net/fanbox/card.jpeg" || got.Body[2].FileID == got.Body[4].FileID {
		t.Fatalf("assets: %+v", got.Files)
	}
	r := got.Body[1].Runs
	if len(r) != 5 || r[0].Text != "🍒" || !r[1].Bold || r[1].Link != nil || !r[2].Bold || r[2].Link == nil || r[3].Bold || r[3].Link == nil || r[4].Link != nil {
		t.Fatalf("overlapping spans: %+v", r)
	}
	c := got.Body[5]
	if c.Title != "title" || c.Description != "intro" || c.Link.RemoteID != "77" || c.Link.URL != home+"@second/posts/77" || c.FileID != got.Files[4].SourceID || got.Body[6].Link.URL != "https://example.org/card" {
		t.Fatalf("card: %+v", c)
	}
}

func TestEmbeddedProviders(t *testing.T) {
	for provider, want := range map[string]string{
		"youtube":      "https://www.youtube.com/watch?v=42",
		"soundcloud":   "https://soundcloud.com/42",
		"vimeo":        "https://vimeo.com/42",
		"google_forms": "https://docs.google.com/forms/d/e/42/viewform",
		"twitter":      "https://x.com/i/web/status/42",
	} {
		body := fmt.Sprintf(`{"blocks":[{"type":"embed","embedId":"a"}],"embedMap":{"a":{"serviceProvider":%q,"contentId":"42"}}}`, provider)
		got := sample(t, recordJSON("article", body), "linkCard")
		if got.Body[0].Link.URL != want {
			t.Fatalf("%s: %s", provider, got.Body[0].Link.URL)
		}
	}
}

func TestLegacyEntry(t *testing.T) {
	raw := `{"html":"<script>bad()</script><h2>标题</h2><p><strong>one</strong> <a href='https://example.org'>two</a> <a href='javascript:bad()'>three</a></p><a href='https://fanbox.pixiv.net/old.jpg'><img src='small.jpg' data-src-original='https://downloads.fanbox.cc/original.jpg'></a><a href='https://downloads.fanbox.cc/file.zip'>file</a><p>last</p>"}`
	got := sample(t, recordJSON("entry", raw), "heading", "paragraph", "image", "file", "paragraph")
	if len(got.Files) != 2 || got.Files[0].Name != "original" || !got.Body[1].Runs[0].Bold || len(got.Body.Links()) != 1 || strings.Contains(got.Body.Text(), "bad") {
		t.Fatalf("entry %+v", got)
	}
}

func TestInvalidPost(t *testing.T) {
	for _, raw := range []string{hidden, `{"post":{"id":1,"isRestricted":true}}`} {
		if _, err := parsePost([]byte(raw), artist, "1"); !errors.Is(err, site.ErrNoAccess) {
			t.Fatal(err)
		}
	}
	for _, s := range []string{
		`null`, `{"post":null}`, `{"post":{}}`, `{"post":` + hidden + `}`,
		recordJSON("image", `{"images":[{"id":"a","originalUrl":"https://evil.test/a.jpeg"}]}`),
		recordJSON("file", `{"files":[{"id":"a","url":"https://downloads.fanbox.cc@evil.test/file.zip"}]}`),
		recordJSON("text", `null`), recordJSON("text", `{}`), recordJSON("foo", `{}`),
		recordJSON("article", `{"blocks":[{"type":"image","imageId":"unknown"}]}`),
		recordJSON("article", `{"blocks":[{"type":"p","text":"🍒","styles":[{"type":"bold","offset":1,"length":1}]}]}`),
	} {
		got, err := parsePost([]byte(s), artist, "42")
		if !errors.Is(err, site.ErrIncomplete) || got.ID != "" {
			t.Fatalf("got %+v, err %v for %s", got, err, s)
		}
	}
}
