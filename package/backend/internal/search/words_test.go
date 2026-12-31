package search

import (
	"slices"
	"strings"
	"testing"

	"postpock/internal/library"
)

func TestFileNotesAcrossSearchScopes(t *testing.T) {
	ctx := t.Context()
	lib := mediaLibrary(t, `
		INSERT INTO authors(id,platform_id,name) VALUES('creator',1,'Artist'),('other',2,'Other');
		INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language)
			VALUES('post',1,'Archive','archive',1,1,'[]','en');
		INSERT INTO files(id,author_id,post_id,position,size,role,kind)
			VALUES ('movie',1,1,1,101,'video','video'), ('sound',1,1,2,102,'attachment','audio');
		INSERT INTO fts_posts(rowid,title,body) SELECT pk,title_key,'' FROM posts;
		INSERT INTO fts_files(rowid,name,text,notes) SELECT pk,name,'','' FROM files;
		INSERT INTO image_sources(file_id,at_ms,thumbnail) VALUES(1,0,x'01');
		INSERT INTO favorites(id,post_id,file_id,added_at,batch_order)
			VALUES ('post',1,NULL,1,0), ('movie',1,1,1,1), ('sound',1,2,1,2);`)
	for file, note := range map[string]library.Note{
		"movie": {AtMS: new(int64(0)), Title: "ＤＡＷＮ", Text: "晨"},
		"sound": {AtMS: new(int64(0)), Text: "Ringing"},
	} {
		if _, err := lib.SaveNotes(ctx, file, []library.Note{note}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(in WordQuery, count int, ids ...string) WordResult {
		t.Helper()
		q, err := in.Prepare()
		if err != nil {
			t.Fatal(err)
		}
		q = q.ForDatabase("db1", nil)
		r, err := q.Run(ctx, lib)
		if err != nil || r.Total != count || len(r.Posts) != count {
			t.Fatalf("posts for %+v: %+v, %v", in, r, err)
		}
		f, err := q.FavoriteWords(ctx, lib)
		if err != nil || len(f) != len(ids) {
			t.Fatalf("favorites for %+v: %+v, %v", in, f, err)
		}
		for i, h := range f {
			if h.ID != ids[i] {
				t.Fatalf("favorites for %+v: %+v, want %v", in, f, ids)
			}
		}
		return r
	}
	r := check(WordQuery{Text: "Archive dawn ringing"}, 1, "post")
	if notes := r.Posts[0].Notes; len(notes) != 2 || notes[0].FileID != "movie" || notes[0].ThumbnailURL != "/media/movie/frames/0?databaseId=db1" || notes[1].FileID != "sound" || notes[1].ThumbnailURL != "" {
		t.Fatalf("wrong note details: %+v", notes)
	}
	check(WordQuery{Text: "dawn", Fields: []string{"notes"}}, 1, "movie", "post")
	check(WordQuery{Text: "晨", AuthorIDs: []string{"creator"}}, 1, "movie", "post")
	check(WordQuery{Text: "dawn", AuthorIDs: []string{"other"}}, 0)
	check(WordQuery{Text: "dawn", Fields: []string{"body"}}, 0)
	check(WordQuery{Text: `"晨 ringing"`}, 0)
}

func TestTerms(t *testing.T) {
	for query, expected := range map[string][]string{
		"　Hｅllo　\t\"Ｎｅｗ    York\"  字": {"hello", "new york", "字"},
		"ひ か":               {"ひ", "か"},
		"\"":                {"\""},
		"a\"b *":            {"a\"b", "*"},
		"a b c d e f g h i": {"a", "b", "c", "d", "e", "f", "g", "h"},
		"\"春 桜\" \"夏 祭り\"":  {"春 桜", "夏 祭り"},
		"〝not paired":       {"〝not", "paired"},
	} {
		if got := splitTerms(query); !slices.Equal(got, expected) {
			t.Errorf("query %q: %q want %q", query, got, expected)
		}
	}
}

func TestHighlightOriginalUTF16(t *testing.T) {
	for _, tc := range []struct {
		raw, query string
		ranges     []Range
	}{
		{"😀ＡＢＣ  e\u0301 隣", "abc é 隣", []Range{{2, 5}, {7, 9}, {10, 11}}},
		{"😀ＡＢＣ  e\u0301 隣", "\"abc é\"", []Range{{2, 9}}},
		{"  A      🌸😀\n\n東京 ", "😀 東京", []Range{{11, 13}, {15, 17}}},
		{"🍎\t　㍿猫ニャー", "株式会社 猫", []Range{{4, 5}, {5, 6}}},
		{"aﬃb ＡＺ", "fi az", []Range{{1, 2}, {4, 6}}},
		{"ß ＮfKＣ ①", "nfkc 1", []Range{{2, 6}, {7, 8}}},
		{"あかさたな", "あかさ かさた", []Range{{0, 4}}},
		{"ßｶﾞこんにちは", "ガ こんにちは", []Range{{1, 3}, {3, 8}}},
		{"a\u0308́b", "ä b", []Range{{0, 3}, {3, 4}}},
	} {
		got := highlight(tc.raw, splitTerms(tc.query), false)
		if got.Text != tc.raw || !slices.Equal(got.Ranges, tc.ranges) {
			t.Errorf("highlight(%q,%q)=%+v want %+v", tc.raw, tc.query, got, tc.ranges)
		}
	}
	long := strings.Repeat("🌸", 100) + "ＨＥＬＬＯ" + strings.Repeat("🌳", 300)
	h := highlight(long, []string{"hello"}, true)
	if h.Offset != 104 || !slices.Equal(h.Ranges, []Range{{96, 101}}) || len([]rune(h.Text)) != 180 {
		t.Fatal(h)
	}
}
