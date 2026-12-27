package search

import (
	"slices"
	"strings"
	"testing"
)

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
