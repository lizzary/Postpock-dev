package tui

import (
	"image/color"
	"math"
)

// The terminal's pictures are painted at four sub-pixels a cell, two across and two down, and every cell is then drawn
// with the quadrant glyph and the two colours that come closest. A sub-pixel is half a cell wide and half a cell tall,
// which on a usual terminal font makes it twice as tall as it is wide.

// rgb is a colour with channels from 0 to 1.
type rgb struct{ r, g, b float64 }

func hexRGB(h uint32) rgb {
	return rgb{float64(h>>16&0xff) / 255, float64(h>>8&0xff) / 255, float64(h&0xff) / 255}
}

func fromColor(c color.Color) rgb {
	r, g, b, _ := c.RGBA()
	return rgb{float64(r) / 0xffff, float64(g) / 0xffff, float64(b) / 0xffff}
}

// mix blends a towards b by t (0 gives a, 1 gives b).
func (a rgb) mix(b rgb, t float64) rgb {
	t = clamp01(t)
	return rgb{a.r + (b.r-a.r)*t, a.g + (b.g-a.g)*t, a.b + (b.b-a.b)*t}
}

func (a rgb) add(b rgb) rgb       { return rgb{a.r + b.r, a.g + b.g, a.b + b.b} }
func (a rgb) scale(k float64) rgb { return rgb{a.r * k, a.g * k, a.b * k} }

func (a rgb) rgba() color.RGBA {
	ch := func(v float64) uint8 { return uint8(clamp01(v)*255 + 0.5) }
	return color.RGBA{R: ch(a.r), G: ch(a.g), B: ch(a.b), A: 0xff}
}

// luma is the colour's brightness as the eye weighs the channels.
func (a rgb) luma() float64 { return 0.3*a.r + 0.59*a.g + 0.11*a.b }

// distance is how far apart two colours look, weighted like luma.
func distance(a, b rgb) float64 {
	dr, dg, db := a.r-b.r, a.g-b.g, a.b-b.b
	return 0.3*dr*dr + 0.59*dg*dg + 0.11*db*db
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

func smoothstep(e0, e1, x float64) float64 {
	t := clamp01((x - e0) / (e1 - e0))
	return t * t * (3 - 2*t)
}

// quadrants are the glyphs for each pattern of lit sub-pixels: bit 0 is the top left, 1 the top right, 2 the bottom
// left and 3 the bottom right.
var quadrants = [16]string{" ", "▘", "▝", "▀", "▖", "▌", "▞", "▛", "▗", "▚", "▐", "▜", "▄", "▙", "▟", "█"}

// quad is a cell drawn from four sub-pixels: a glyph, its colour and the colour behind it.
type quad struct {
	glyph  string
	fg, bg rgb
}

// toQuad picks the glyph and the two colours that come closest to four sub-pixels.
func toQuad(px [4]rgb) quad {
	best := math.Inf(1)
	var q quad
	for m := 0; m < 15; m++ { // pattern 15 is the same picture as 0 with the colours swapped
		var on, off rgb
		n := 0
		for i := 0; i < 4; i++ {
			if m&(1<<i) != 0 {
				on = on.add(px[i])
				n++
			} else {
				off = off.add(px[i])
			}
		}
		if n > 0 {
			on = on.scale(1 / float64(n))
		}
		off = off.scale(1 / float64(4-n))
		e := 0.0
		for i := 0; i < 4; i++ {
			if m&(1<<i) != 0 {
				e += distance(px[i], on)
			} else {
				e += distance(px[i], off)
			}
		}
		if e < best-1e-9 {
			best = e
			q = quad{glyph: quadrants[m], fg: on, bg: off}
			if m == 0 {
				q.fg = off
			}
		}
	}
	return q
}

// toHalves draws four sub-pixels with an upper half block: the top two make its colour, the bottom two the colour
// behind it. It is the painting for consoles whose font has no quadrants.
func toHalves(px [4]rgb) quad {
	return quad{glyph: "▀", fg: px[0].add(px[1]).scale(0.5), bg: px[2].add(px[3]).scale(0.5)}
}

// hash is a fixed pseudo-random number in [0, 1) for a pair of integers and a stream.
func hash(i, j int64, stream uint64) float64 {
	x := uint64(i)*0x9E3779B97F4A7C15 ^ uint64(j)*0xC2B2AE3D27D4EB4F ^ stream*0x165667B19E3779F9
	x ^= x >> 33
	x *= 0xff51afd7ed558ccd
	x ^= x >> 33
	x *= 0xc4ceb9fe1a85ec53
	x ^= x >> 33
	return float64(x>>11) / float64(1<<53)
}
