package tui

import (
	"reflect"
	"testing"
	"time"
)

func TestNumber(t *testing.T) {
	for n, want := range map[int64]string{0: "0", 7: "7", 999: "999", 1000: "1,000", 2431: "2,431", 1234567: "1,234,567", -18204: "-18,204"} {
		if got := number(n); got != want {
			t.Errorf("number(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestSizeText(t *testing.T) {
	for n, want := range map[int64]string{0: "0 B", 512: "512 B", 2048: "2.0 KB", 1_396_703_232: "1.3 GB", 657_543_168_000: "612 GB"} {
		if got := sizeText(n); got != want {
			t.Errorf("sizeText(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestOrdinal(t *testing.T) {
	for n, want := range map[int]string{1: "1st", 2: "2nd", 3: "3rd", 4: "4th", 11: "11th", 12: "12th", 13: "13th", 21: "21st", 102: "102nd"} {
		if got := ordinal(n); got != want {
			t.Errorf("ordinal(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestSpans(t *testing.T) {
	cases := []struct {
		d      time.Duration
		en, zh string
	}{
		{-time.Second, "0 s", "0 秒"},
		{45 * time.Second, "45 s", "45 秒"},
		{3 * time.Minute, "3 min", "3 分钟"},
		{2*time.Hour + 14*time.Minute, "2 h 14 min", "2 小时 14 分"},
		{5 * time.Hour, "5 h", "5 小时"},
		{74 * time.Hour, "3 d 2 h", "3 天 2 小时"},
	}
	for _, c := range cases {
		if got := spanEN(c.d); got != c.en {
			t.Errorf("spanEN(%v) = %q, want %q", c.d, got, c.en)
		}
		if got := spanZH(c.d); got != c.zh {
			t.Errorf("spanZH(%v) = %q, want %q", c.d, got, c.zh)
		}
	}
}

func TestWrap(t *testing.T) {
	cases := []struct {
		s    string
		w    int
		want []string
	}{
		{"Saved post", 20, []string{"Saved post"}},
		{"A download failed after three tries", 12, []string{"A download", "failed after", "three tries"}},
		{"supercalifragilistic", 8, []string{"supercal", "ifragili", "stic"}},
		{"雨宮ことりの新しい投稿", 8, []string{"雨宮こと", "りの新し", "い投稿"}},
		{"one\ntwo", 10, []string{"one", "two"}},
	}
	for _, c := range cases {
		if got := wrap(c.s, c.w); !reflect.DeepEqual(got, c.want) {
			t.Errorf("wrap(%q, %d) = %q, want %q", c.s, c.w, got, c.want)
		}
		for _, l := range wrap(c.s, c.w) {
			if width(l) > c.w {
				t.Errorf("wrap(%q, %d): line %q is %d wide", c.s, c.w, l, width(l))
			}
		}
	}
}

func TestCut(t *testing.T) {
	if got := cut("Fanbox · 雨宮ことり", 12); width(got) > 12 || got != "Fanbox · 雨…" {
		t.Errorf("cut = %q", got)
	}
	if got := cutMiddle(`D:\PostPock\library\data`, 14); width(got) != 14 || got[:3] != `D:\` {
		t.Errorf("cutMiddle = %q", got)
	}
}
