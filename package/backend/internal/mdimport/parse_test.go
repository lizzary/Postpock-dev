package mdimport

import (
	"strings"
	"testing"

	"postpock/internal/content"
)

const header = `<!--postpock:v1:post {"id":"p1","author":"甲","publishedAt":"2024-03-01T12:00:00.123+08:00","archivedAt":"2025-03-01T00:00:00Z","sourceUrl":"https://example.org/1","subtitle":"副标题\n\n第二行","cover":"../access/cover.png"}-->

# A \[title\] &amp; B

副标题

第二行

![图片](../access/cover.png)

`

func TestPostPockMarkdown(t *testing.T) {
	const source = header + `### Part

图🙂案<!--postpock:v1:run {"chars":2,"underline":true,"size":14}-->**加粗**[文](../posts/2.md)<!--postpock:v1:run {"chars":1,"link":{"postId":"p2"}}-->

<!--postpock:v1:linkCard {"link":{"url":"https://example.org/a(b)?x=1\u0026y=2","platformId":"x","remoteId":"123"},"title":"链接","path":"../access/card.png","name":"card.png","description":"说明"}-->

> [链接](https://example.org/a%28b%29?x=1&amp;y=2)\
> ![图片](../access/card.png)\
> 说明

<!--postpock:v1:video {"path":"../access/v.mp4","poster":"../access/poster.png","title":"Movie","name":"v.mp4"}-->

![图片](../access/poster.png)\
[Movie](../access/v.mp4)

<!--postpock:v1:image {"path":"../access/p%281%29.png","name":"p.png","description":"图注\n\n第二行"}-->

![图片](../access/p%281%29.png)\
图注

第二行

<!--postpock:v1:file {"path":"../access/data.bin","name":"data.bin"}-->

[data.bin](../access/data.bin)

<!--postpock:v1:audio {"path":"../access/song.mp3","name":"song.mp3"}-->

[song.mp3](../access/song.mp3)

<!--postpock:v1:linkCard {"link":{"postId":"other"}}-->

> other
`
	d, err := Parse([]byte("\ufeff"+strings.ReplaceAll(source, "\n", "\r\n")), "other.md")
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != "p1" || d.PublishedAt == nil || d.PublishedAt.Nanosecond() != 123000000 || d.ArchivedAt == nil || d.ArchivedAt.Year() != 2025 || d.Cover != "../access/cover.png" || d.Title != "A [title] & B" || d.Subtitle != "副标题\n\n第二行" || d.SourceURL != "https://example.org/1" {
		t.Fatal(d)
	}
	b := d.Body
	if len(b) != 8 || b[0].Type != "heading" || b[0].Level != 2 || b[2].Link == nil || b[2].Link.RemoteID != "123" || b[2].Description != "说明" || b[3].PosterID != "../access/poster.png" || d.Names[b[4].FileID] != "p.png" || b[5].Type != "file" || b[6].Type != "audio" || b[7].Link.PostID != "other" {
		t.Fatal(b)
	}
	r := b[1].Runs
	if len(r) != 4 || r[0].Text != "图" || r[1].Text != "🙂案" || r[1].Size != 14 || !r[1].Underline || !r[2].Bold || r[3].Link == nil || r[3].Link.PostID != "p2" {
		t.Fatal(r)
	}
	files := map[string]bool{"../access/poster.png": true}
	for path := range d.Names {
		files[path] = true
	}
	if _, err := b.Encode(files); err != nil {
		t.Fatal(err)
	}
}

func TestMarkdown(t *testing.T) {
	const source = `> 1. one
>    - nested
> 2. two

***

~~*斜体*~~ [web](https://example.org/?a=1&amp;b=2)

文字![图片][cover]后续

[cover]: <dir/a b.png>

[下载](D:\test\demo.zip)

<img src="a%20b.png" alt="图">
`
	d, err := Parse([]byte(source), "docs/文件名.md")
	if err != nil {
		t.Fatal(err)
	}
	b := d.Body
	if d.Title != "文件名" || len(b) != 8 || b[0].Children[0].Children[1].Type != "unorderedList" || b[1].Type != "divider" || b[3].Runs[0].Text != "文字" || b[4].FileID != "dir/a b.png" || b[5].Runs[0].Text != "后续" || b[6].Type != "file" || b[6].FileID != `D:\test\demo.zip` || b[7].FileID != "a%20b.png" {
		t.Fatal(b)
	}
	r := b[2].Runs
	if !r[0].Italic || !r[0].Strike || r[len(r)-1].Link.URL != "https://example.org/?a=1&b=2" {
		t.Fatal(r)
	}
}

func TestCodeIsLiteral(t *testing.T) {
	const fake = "<!--postpock:v1:linkCard {}-->"
	source := "`` a`b ``  \n` " + fake + " `\n\n````\n```\n" + fake + "\n![x](missing.png)\n````\n"
	d, err := Parse([]byte(source), "test.md")
	if err != nil || len(d.Body) != 2 || d.Body[0].Runs[0] != (content.Run{Code: true, Text: "a`b"}) || !strings.Contains(d.Body[1].Text, fake) {
		t.Fatal(d, err)
	}
}

func TestNestedImagesStayInOrder(t *testing.T) {
	d, err := Parse([]byte("> - before\n> - ![pic](p.png)\n> - after\n"), "quote.md")
	if err != nil || len(d.Body) != 3 || d.Body[0].Text != "" || d.Body[1].FileID != "p.png" ||
		d.Body[0].Children.Text() != "before" || d.Body[2].Children.Text() != "after" {
		t.Fatal(d, err)
	}
	if _, err := d.Body.Encode(map[string]bool{"p.png": true}); err != nil {
		t.Fatal(err)
	}
}

func TestMalformed(t *testing.T) {
	for _, s := range []string{
		"", "\x00", "\xff", "<!--postpock:v2:post {}-->", "<!--postpock:v1:post {}-->",
		`<!--postpock:v1:image {"path":"a.png"}-->`,
		`<!--postpock:v1:image {"path":"a.png"}-->

![图片](b.png)`,
		`<!--postpock:v1:image {"path":"a.png"}-->

![图片](a.png) ![图片](another.png)`,
		`<!--postpock:v1:linkCard {"link":{"url":"https://example.org"}}-->

> [跳转](elsewhere.zip)`,
		`a<!--postpock:v1:run {"chars":2,"size":14}-->`,
		`a<!--postpock:v1:run {"chars":1,"bad":true}-->`,
		`a<!--postpock:v1:run invalid-->`,
		`a<!--postpock:v1:run {"chars":1,"size":8}`,
		"![x]()",
	} {
		if d, err := Parse([]byte(s), "bad.md"); err == nil {
			t.Errorf("accepted %q: %+v", s, d)
		}
	}
}
