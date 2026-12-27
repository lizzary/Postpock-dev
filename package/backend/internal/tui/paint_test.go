package tui

import (
	"image/color"
	"testing"
)

func TestToQuadExact(t *testing.T) {
	a, b := hexRGB(0xf3d070), hexRGB(0x0d1b39)
	cases := []struct {
		px    [4]rgb
		glyph string
		fg    rgb
	}{
		{[4]rgb{a, a, b, b}, "▀", a},
		{[4]rgb{b, b, a, a}, "▀", b},
		{[4]rgb{a, b, a, b}, "▌", a},
		{[4]rgb{a, b, b, b}, "▘", a},
		{[4]rgb{a, b, b, a}, "▚", a},
	}
	for _, c := range cases {
		q := toQuad(c.px)
		// the same picture may come as a pattern or as its complement with the colours swapped
		// compared as the terminal gets them, eight bits a channel
		var got, want [4]color.RGBA
		for i := range got {
			got[i], want[i] = q.bg.rgba(), c.px[i].rgba()
			for m, g := range quadrants {
				if g == q.glyph && m&(1<<i) != 0 {
					got[i] = q.fg.rgba()
				}
			}
		}
		if got != want {
			t.Errorf("toQuad(%v) = %q fg %v bg %v, which draws %v", c.px, q.glyph, q.fg, q.bg, got)
		}
	}
	if q := toQuad([4]rgb{a, a, a, a}); q.glyph != " " || q.bg.rgba() != a.rgba() {
		t.Errorf("a flat cell should be a space on its colour, got %q bg %v", q.glyph, q.bg)
	}
}

func TestMarksMatch(t *testing.T) {
	for _, k := range []mark{markLarge, markSmall} {
		mw, mh := k.moon.size()
		pw, ph := k.pocket.size()
		if mw != pw || mh != ph {
			t.Errorf("moon is %d×%d cells, pocket %d×%d", mw, mh, pw, ph)
		}
		for _, p := range []picture{k.moon, k.pocket} {
			for y, row := range p {
				if len(row) != len(p[0]) {
					t.Errorf("row %d is %d pixels, not %d", y, len(row), len(p[0]))
				}
				for _, b := range []byte(row) {
					if _, ok := artColors[b]; !ok && b != '.' {
						t.Errorf("row %d has %q, which has no colour", y, b)
					}
				}
			}
		}
		if k.hem == 0 || k.hem >= len(k.pocket) {
			t.Errorf("no hem found in the pocket")
		}
	}
}
