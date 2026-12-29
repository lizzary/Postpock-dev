package exporting

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"net/url"
	"path"
	"slices"
	"strings"
	"testing"
	"time"

	"postpock/internal/content"
	"postpock/internal/library"
)

func TestPostSelectionAndNames(t *testing.T) {
	ctx, lib := t.Context(), fixture(t)
	opt := OptionsRequest{Mode: ModePosts, AuthorIDs: []string{"a"}}
	for _, tc := range []struct {
		home  bool
		count int
	}{{false, 3}, {true, 5}} {
		opt.Home = tc.home
		got, err := Options(ctx, lib, opt, "en")
		if err != nil || !slices.Equal(got.Extensions, []Extension{{"md", tc.count}}) {
			t.Fatal(got.Extensions, err)
		}
	}
	now := time.Now()
	req := Request{Mode: ModePosts, AuthorIDs: opt.AuthorIDs, From: "2026-01-01", To: "2026-01-01", Extensions: []string{"MD"},
		Template: []Part{literal("ACCESS/"), key("role"), literal("/Notes.md")}}
	entries, err := Plan(ctx, lib, req, "en", now)
	if err != nil || len(entries) != 10 || entries[0].Name != "ACCESS(1)/Post/Notes.md" ||
		entries[1].Name != "ACCESS(1)/Post/Notes(1).md" || entries[2].Name != "access/" {
		t.Fatalf("unexpected selection: %+v %v", entries, err)
	}
	for i, e := range entries[:2] {
		if e.Size != int64(len(e.Data)) || e.CRC32 != crc32.ChecksumIEEE(e.Data) || e.Data == nil {
			t.Fatalf("invalid generated document %d", i)
		}
	}
	first := string(entries[0].Data)
	for _, s := range []string{"![图片](../../access/E.png)", "![图片](../../access/C.png)", "![图片](../../access/a%281%29.PNG)",
		"![图片](../../access/link.png)", "[No files](../../ACCESS%281%29/Post/Notes%281%29.md)"} {
		if !strings.Contains(first, s) {
			t.Errorf("missing %q in %s", s, first)
		}
	}
	if entries[4].Name != "access/a(1).PNG" || !strings.Contains(string(entries[1].Data), "[Back](../../ACCESS%281%29/Post/Notes.md)") {
		t.Fatal(entries[4].Name, string(entries[1].Data))
	}
	req.Limit = 1
	preview, err := Preview(ctx, lib, req, "en", now)
	if err != nil || preview.Posts != 2 || preview.Files != 9 || preview.Directories != 3 || preview.Bytes != 699+entries[0].Size+entries[1].Size ||
		preview.Root.Directories[1].Remaining != 6 || preview.Root.Directories[0].Directories[0].Files[0].PostID != "p1" {
		t.Fatal(preview, err)
	}

	req.PostIDs = []string{"p1"}
	req.Template = []Part{key("custom:plan"), literal("/"), key("exportPosition"), literal("-"), key("size"), literal("."), key("extension")}
	entries, err = Plan(ctx, lib, req, "en", now)
	if err != nil || len(entries) != 9 || entries[0].Name != fmt.Sprintf("Paid/001-%d.md", entries[0].Size) ||
		!strings.Contains(string(entries[0].Data), "![图片](../access/A.png)") {
		t.Fatalf("post selection: %+v %v", entries, err)
	}
	for _, ext := range [][]string{{}, {"png"}} {
		req.Extensions = ext
		tree, err := Preview(ctx, lib, req, "en", now)
		if err != nil || tree.Files != 0 || tree.Directories != 0 {
			t.Fatal(ext, tree, err)
		}
	}
	req.Extensions = nil
	req.PostIDs = []string{}
	if entries, err = Plan(ctx, lib, req, "en", now); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	if _, err = Options(ctx, lib, OptionsRequest{Mode: "unknown"}, "en"); !errors.Is(err, library.InvalidField("mode")) {
		t.Fatal(err)
	}
	if _, err = DayPosts(ctx, lib, DayRequest{Mode: "unknown"}); !errors.Is(err, library.InvalidField("mode")) {
		t.Fatal(err)
	}
}

func TestMarkdownMediaAndMarkers(t *testing.T) {
	const filename = "access/图 #50% (1)&.png"
	p := &postPlan{cover: "image", assets: map[string]asset{
		"image":  {path: filename, kind: "image", role: "image"},
		"poster": {path: "access/poster.png", kind: "image", role: "videoCover"},
		"movie":  {path: "access/movie.mp4", original: "movie.mp4", kind: "video"},
		"music":  {path: "access/song.mp3", original: "song.mp3", kind: "audio"},
		"card":   {path: "access/card.png", kind: "image", role: "linkImage"},
	}}
	p.postTitle = "A [title]"
	m := markdown{post: p, prefix: "../../"}
	card := content.Block{Type: "linkCard", Link: &content.Link{URL: "https://example.com/a(b)?x=1&y=2", PlatformID: "x", RemoteID: "123"},
		Title: "Link [title]-->", Description: "one--two\n<!--postpock:v1:linkCard {}-->", FileID: "card"}
	body := content.Body{
		{Type: "image", FileID: "image", Description: "图注"},
		{Type: "video", FileID: "movie", PosterID: "poster", Title: "Film\n\nTitle"},
		{Type: "audio", FileID: "music"}, card,
	}
	data, err := m.render(body)
	if err != nil {
		t.Fatal(err)
	}
	md := string(data)
	for _, s := range []string{`# A \[title\]`, "图注", "![图片](../../access/poster.png)", "[Film  Title](../../access/movie.mp4)",
		"[song.mp3](../../access/song.mp3)", `> [Link \[title\]--&gt;](https://example.com/a%28b%29?x=1&amp;y=2)`, "> ![图片](../../access/card.png)"} {
		if !strings.Contains(md, s) {
			t.Errorf("missing %q in %s", s, md)
		}
	}
	if strings.Count(md, "![图片](") != 3 || strings.Count(md, "<!--postpock:v1:linkCard ") != 1 {
		t.Fatal(md)
	}
	_, rest, _ := strings.Cut(md, "![图片](")
	dest, _, _ := strings.Cut(rest, ")")
	decoded, err := url.PathUnescape(dest)
	if err != nil || path.Join("a/b", decoded) != filename {
		t.Fatal(dest, decoded, err)
	}
	_, raw, _ := strings.Cut(md, "<!--postpock:v1:linkCard ")
	raw, _, _ = strings.Cut(raw, "-->")
	var meta struct {
		Link                     content.Link
		Title, Description, Path string
	}
	if strings.Contains(raw, "--") || json.Unmarshal([]byte(raw), &meta) != nil || meta.Link != *card.Link ||
		meta.Title != card.Title || meta.Description != card.Description || meta.Path != "../../access/card.png" {
		t.Fatal(raw, meta)
	}
	delete(p.assets, "poster")
	if _, err := m.render(body); !errors.Is(err, library.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestMarkdownText(t *testing.T) {
	m := markdown{post: &postPlan{}}
	body := content.Body{
		{Type: "heading", Level: 2, Runs: []content.Run{{Text: "Heading"}}},
		{Type: "paragraph", Runs: []content.Run{
			{Text: "Hello!", Bold: true}, {Text: "!"}, {Text: "docs", Link: &content.Link{URL: "https://example.com"}},
			{Text: " 字号 ", Size: 14, Underline: true, Italic: true, Strike: true},
			{Text: "a`b\n<!--postpock:v1:linkCard {}-->", Code: true},
		}},
		{Type: "quote", Children: content.Body{{Type: "orderedList", Children: content.Body{
			{Type: "paragraph", Runs: []content.Run{{Text: "one"}}},
			{Type: "unorderedList", Children: content.Body{{Type: "paragraph", Runs: []content.Run{{Text: "nested"}}}}},
			{Type: "paragraph", Runs: []content.Run{{Text: "two"}}},
		}}}},
		{Type: "divider"}, {Type: "code", Text: "```\n<code>"},
	}
	data, err := m.render(body)
	if err != nil {
		t.Fatal(err)
	}
	md := string(data)
	for _, s := range []string{"### Heading", `**Hello\!**\![docs](https://example.com)`,
		`~~*字号*~~<!--postpock:v1:run {"chars":2,"underline":true,"size":14}-->`,
		"`` a`b ``  \n` <!--postpock:v1:linkCard {}--> `", "> 1. one\n>    - nested\n> 2. two",
		"***\n\n````\n```\n<code>\n````"} {
		if !strings.Contains(md, s) {
			t.Errorf("missing %q in %s", s, md)
		}
	}
}
