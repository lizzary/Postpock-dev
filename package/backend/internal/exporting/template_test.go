package exporting

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func literal(s string) Part { return Part{Text: s} }
func key(s string) Part     { return Part{Key: s} }

func testTemplate(t *testing.T, parts ...Part) template {
	t.Helper()
	result, err := compile(parts, standardKeys("zh-CN", ModeFiles), nil)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestTemplateProblems(t *testing.T) {
	for _, tc := range []struct {
		in   []Part
		want Problems
	}{
		{nil, Problems{{0, "empty"}, {0, "missingFilename"}}},
		{[]Part{literal(`C:\..\aux.txt\a.\b \x//./`)}, Problems{
			{0, "illegalCharacter"}, {0, "absolute"}, {1, "dotSegment"}, {2, "reserved"},
			{3, "trailingDotOrSpace"}, {4, "trailingDotOrSpace"}, {6, "emptyDirectory"}, {7, "dotSegment"}, {8, "missingFilename"},
		}},
		{[]Part{literal("/"), key("bogus"), literal("/"), literal("CON."), key("extension")}, Problems{
			{0, "absolute"}, {0, "emptyDirectory"}, {1, "unknownKey"}, {2, "reserved"},
		}},
		{[]Part{literal("safe"), {Text: "x", Key: "role"}, {}}, Problems{{0, "invalidPart"}, {0, "invalidPart"}}},
		{[]Part{key("name"), literal("?\u0000")}, Problems{{0, "illegalCharacter"}}},
	} {
		_, err := compile(tc.in, standardKeys("en", ModeFiles), nil)
		var got Problems
		if !errors.As(err, &got) || !slices.Equal(got, tc.want) {
			t.Errorf("%v: %#v want %#v", tc.in, got, tc.want)
		}
	}
}

func TestExpansionAndWindowsNames(t *testing.T) {
	f := file{authorName: "Alice", postTitle: "紅葉", postID: "102", kind: "image", width: 3840, height: 2160, extension: "png", name: "original"}
	tmpl := testTemplate(t, key("authorName"), literal("/标题-"), key("postTitle"), literal("-"), key("postId"),
		literal(`\插画[`), key("width"), literal("x"), key("height"), literal("]-"), key("postId"))
	if got := tmpl.path(&directory{}, &f, "zh-CN"); got != "Alice/标题-紅葉-102/插画[3840x2160]-102.png" {
		t.Fatal(got)
	}
	tmpl = testTemplate(t, key("authorName"), literal("/"), key("postTitle"))
	for _, tc := range []struct{ author, title, want string }{
		{"NUL", "com¹.txt", "NUL_/com¹_.txt.png"},
		{"aUx.txt", "lPt9", "aUx_.txt/lPt9_.png"},
		{"../a", "b\\c:/?*<>|\"\x00. ", "..／a/b＼c：／？＊＜＞｜＂＿.png"},
		{"..", "..", "_/original.png"},
		{"Alice.", "hello.PnG", "Alice/hello.PnG"},
		{"Alice", "my.png.txt", "Alice/my.png.txt.png"},
	} {
		f.authorName, f.postTitle = tc.author, tc.title
		if got := tmpl.path(&directory{}, &f, "en"); got != tc.want {
			t.Errorf("%q + %q: %q, want %q", tc.author, tc.title, got, tc.want)
		}
	}
	f.kind = "video"
	if got := testTemplate(t, key("width"), key("height")).path(&directory{}, &f, "en"); got != "original.png" {
		t.Fatal(got)
	}
}

func TestDedupAndMiddleTruncation(t *testing.T) {
	tmpl := testTemplate(t, key("authorName"), literal("/"), key("name"))
	root := &directory{}
	f := file{authorName: "Alice", extension: "png"}
	for _, tc := range []struct{ author, name, want string }{
		{"Alice", "photo", "Alice/photo.png"},
		{"ALICE", "PHOTO(1)", "Alice/PHOTO(1).png"},
		{"alice", "Photo", "Alice/Photo(2).png"},
		{"Bob", "photo", "Bob/photo.png"},
	} {
		f.authorName, f.name = tc.author, tc.name
		if got := tmpl.path(root, &f, "en"); got != tc.want {
			t.Errorf("%q, want %q", got, tc.want)
		}
	}
	f.name = "左" + strings.Repeat("あ🍁", 140) + "右"
	for i := 0; i < 1000; i++ {
		suffix := "右.png"
		if i > 0 {
			suffix = fmt.Sprintf("右(%d).png", i)
		}
		got := strings.TrimPrefix(tmpl.path(root, &f, "zh-CN"), "Bob/")
		if !utf8.ValidString(got) || utf8.RuneCountInString(got) != 120 || !strings.HasPrefix(got, "左") ||
			!strings.Contains(got, "…") || !strings.HasSuffix(got, suffix) {
			t.Fatalf("entry %d: %q", i, got)
		}
	}
}

func TestBuiltinKeys(t *testing.T) {
	f := file{
		name: "maple", extension: "png", authorName: "Alice", postTitle: "Maple", authorID: "alice", postID: "12",
		kind: "image", role: "image", published: time.Date(2025, 11, 23, 0, 0, 0, 0, time.Local),
		archived: time.Date(2026, 2, 3, 0, 0, 0, 0, time.Local), exported: time.Date(2026, 12, 28, 9, 1, 5, 0, time.Local),
		position: 2, imagePosition: 1, exportPosition: 1024, width: 50, height: 40, size: 10000,
	}
	want := map[string]string{
		"name": "maple", "extension": "png", "role": "Body image", "authorName": "Alice", "authorId": "alice",
		"postTitle": "Maple", "postId": "12", "position": "002", "imagePosition": "001", "exportPosition": "1024",
		"width": "50", "height": "40", "size": "10000", "publishedYear": "2025", "publishedMonth": "11", "publishedDay": "23",
		"publishedYearMonth": "2025-11", "publishedMonthDay": "11-23", "publishedDate": "2025-11-23",
		"archivedYear": "2026", "archivedMonth": "02", "archivedDay": "03", "archivedYearMonth": "2026-02",
		"archivedMonthDay": "02-03", "archivedDate": "2026-02-03", "exportDate": "2026-12-28", "exportTime": "2026-12-28_09-01-05",
	}
	for _, k := range standardKeys("en", ModeFiles) {
		if got := f.value(k.ID, "en"); got == "" || got != want[k.ID] {
			t.Errorf("%s: got %q, want %q", k.ID, got, want[k.ID])
		}
		delete(want, k.ID)
	}
	if len(want) > 0 {
		t.Fatalf("missing keys: %v", want)
	}
	for k, w := range map[string]string{"role": "正文图片", "publishedYearMonth": "2025年11月", "archivedMonthDay": "02月03日", "exportTime": "2026年12月28日_09-01-05"} {
		if got := f.value(k, "zh-CN"); got != w {
			t.Errorf("%s: got %q, want %q", k, got, w)
		}
	}
}
