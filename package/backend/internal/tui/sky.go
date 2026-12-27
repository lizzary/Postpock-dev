package tui

import "math"

// The night sky is the band at the top of every page, as the Starry Night is at the top of the web app's home page:
// short brush strokes that follow a wind and its eddies, the arms of the great swirl, twinkling stars, and the mark
// with the moon's light around it. The strokes are worked out once for each size; the stars twinkle and the moon
// moves from frame to frame.
//
// Positions are in units of a cell's width: x grows to the right, y downwards, and a row is two units tall.

type sky struct {
	w, h  int // cells
	quiet int // columns left of this carry text, so the strokes there stay dark
	still [][]rgb
	vort  []vortex
	stars []star
}

type vortex struct{ x, y, r, spin, rings float64 }

type star struct {
	x, y  float64
	size  float64 // the radius of its glow, in units; the larger stars also have rays
	phase float64 // where in its twinkle it starts
	tint  rgb     // the colour of its light
	dim   bool    // only a faint point: a platform that is not connected
}

type stroke struct {
	x, y, dx, dy, half, w, z float64
	c                        rgb
}

// rect is a block of cells.
type rect struct{ x0, y0, x1, y1 int }

// skyLook is what changes between frames of the same sky.
type skyLook struct {
	t      float64 // seconds since the terminal opened
	mark   *mark
	mx, my int     // the cell of the mark's top left
	sink   int     // pixels the moon has sunk into the pocket
	glow   float64 // how strongly the moon lights the sky, 0 to 1
	fade   rgb     // the terminal's background, which the last row fades into
	calm   []rect  // where text sits: the sky darkens under it
	named  []star  // the platforms' stars
	g      glyphs
}

var (
	skyTop     = hexRGB(0x081124)
	skyMid     = hexRGB(0x0d1b39)
	skyLow     = hexRGB(0x13284d)
	skyCalm    = hexRGB(0x0a142b)
	strokeInks = []rgb{
		hexRGB(0x0a1631), hexRGB(0x0f2147), hexRGB(0x152c5a), hexRGB(0x1d3a70), hexRGB(0x294d8a),
		hexRGB(0x3d66a6), hexRGB(0x6489c2), hexRGB(0x9ab6da), hexRGB(0xd3deea),
	}
	strokeTeals = []rgb{hexRGB(0x22495b), hexRGB(0x30606c), hexRGB(0x4b7c7d)}
	starGold    = hexRGB(0xe2bd57)
	starCore    = hexRGB(0xfff4cf)
	haloBlue    = hexRGB(0x8fb0d6)
)

func newSky(w, h, quiet int) *sky {
	s := &sky{w: w, h: h, quiet: quiet}
	W, H, Q := float64(w), float64(h)*2, float64(quiet)
	// the great double swirl right of the text, with smaller eddies around it
	sx := math.Max(Q+H*1.1, W*0.66)
	s.vort = []vortex{
		{x: sx, y: H * 0.42, r: H * 0.62, spin: 1, rings: 2.4},
		{x: sx + H*1.05, y: H * 0.6, r: H * 0.42, spin: -0.9, rings: 1.8},
		{x: sx - H*1.25, y: H * 0.3, r: H * 0.36, spin: 0.7, rings: 1.4},
		{x: W - H*0.45, y: H * 0.3, r: H * 0.3, spin: 0.6, rings: 1.2},
	}
	// a loose scatter of stars, none over the text
	for i, x := int64(0), Q+5; x < W-2; i, x = i+1, x+9+8*hash(i, 1, 21) {
		st := star{
			x:     math.Floor(x) + 0.5,
			y:     math.Floor(hash(i, 2, 22)*float64(h-1))*2 + 1,
			size:  2 + 1.6*hash(i, 3, 23),
			phase: hash(i, 4, 24) * 2 * math.Pi,
			tint:  starGold,
		}
		s.stars = append(s.stars, st)
	}
	s.paintStrokes()
	return s
}

// flow is the direction of the wind at (x, y): it runs to the right in long waves and turns around the eddies.
func (s *sky) flow(x, y float64) (float64, float64) {
	dx, dy := 1.0, 0.25*math.Sin(x*0.17+y*0.45)
	for _, v := range s.vort {
		ex, ey := x-v.x, y-v.y
		r2 := ex*ex + ey*ey
		r := math.Sqrt(r2) + 1e-6
		f := v.spin * math.Exp(-r2/(v.r*v.r)) * 3
		dx += f * -ey / r
		dy += f * ex / r
	}
	l := math.Hypot(dx, dy)
	return dx / l, dy / l
}

func (s *sky) base(y float64) rgb {
	t := y / (float64(s.h) * 2)
	if t < 0.5 {
		return skyTop.mix(skyMid, t*2)
	}
	return skyMid.mix(skyLow, t*2-1)
}

const strokeGapX, strokeGapY = 1.5, 1.25 // the grid that strokes are scattered on

// strokeAt is the brush stroke of grid cell (i, j): where it lies, which way and how long, and its colour, which is
// lighter on the rings of the eddies and along the stream of light that crosses the sky.
func (s *sky) strokeAt(i, j int64) stroke {
	x := (float64(i) + hash(i, j, 1)) * strokeGapX
	y := (float64(j) + hash(i, j, 2)) * strokeGapY
	dx, dy := s.flow(x, y)
	light := 0.18 + 0.22*hash(i, j, 5)
	for _, v := range s.vort {
		rr := math.Hypot(x-v.x, y-v.y) / v.r
		if rr < 1.3 {
			// bands that wind inwards along the spin, like the arms of the painting's swirl
			arm := math.Atan2(y-v.y, x-v.x) * math.Copysign(1, v.spin)
			ring := 0.5 + 0.5*math.Cos(rr*math.Pi*2*v.rings+arm)
			k := math.Exp(-rr * rr * 0.9)
			light = light*(1-k) + (0.25+0.75*math.Pow(ring, 1.5))*k
		}
	}
	H := float64(s.h) * 2
	stream := math.Exp(-math.Pow((y-H*0.55-2.2*math.Sin(x*0.11))/(H*0.16), 2))
	light = math.Max(light, 0.15+0.45*stream*hash(i, j, 10))
	if x < float64(s.quiet) {
		light *= 0.45
	}
	n := len(strokeInks) - 1
	c := strokeInks[max(0, min(n, int(light*float64(n)+0.6*(hash(i, j, 6)-0.5))))]
	if hash(i, j, 7) < 0.08 && x > float64(s.quiet) {
		c = strokeTeals[int(hash(i, j, 8)*float64(len(strokeTeals)))]
	}
	return stroke{x: x, y: y, dx: dx, dy: dy, half: 1 + 1.1*hash(i, j, 3), w: 0.36 + 0.2*hash(i, j, 4), z: hash(i, j, 9), c: c}
}

// paintStrokes works out the colour of every sub-pixel from the strokes that cover it, averaged over nine samples.
func (s *sky) paintStrokes() {
	cols, rows := int64(float64(s.w)/strokeGapX)+3, int64(float64(s.h)*2/strokeGapY)+3
	grid := make([]stroke, cols*rows)
	for j := int64(0); j < rows; j++ {
		for i := int64(0); i < cols; i++ {
			grid[j*cols+i] = s.strokeAt(i-1, j-1)
		}
	}
	at := func(x, y float64) rgb {
		c := s.base(y)
		i0, j0 := int64(x/strokeGapX)+1, int64(y/strokeGapY)+1
		top := -1.0
		for j := max(j0-2, 0); j <= min(j0+2, rows-1); j++ {
			for i := max(i0-2, 0); i <= min(i0+2, cols-1); i++ {
				st := &grid[j*cols+i]
				px, py := x-st.x, y-st.y
				along := math.Max(-st.half, math.Min(st.half, px*st.dx+py*st.dy))
				if math.Hypot(px-along*st.dx, py-along*st.dy) < st.w && st.z > top {
					top, c = st.z, st.c
				}
			}
		}
		return c
	}
	s.still = make([][]rgb, s.h*2)
	for j := range s.still {
		s.still[j] = make([]rgb, s.w*2)
		for i := range s.still[j] {
			var sum rgb
			for a := 0; a < 3; a++ {
				for b := 0; b < 3; b++ {
					sum = sum.add(at((float64(i)+(float64(a)+0.5)/3)/2, float64(j)+(float64(b)+0.5)/3))
				}
			}
			s.still[j][i] = sum.scale(1.0 / 9)
		}
	}
}

// draw paints the sky with its top left at (x0, y0).
func (s *sky) draw(c *canvas, x0, y0 int, l skyLook) {
	stars := append(append([]star(nil), s.stars...), l.named...)
	for cy := 0; cy < s.h; cy++ {
		for cx := 0; cx < s.w; cx++ {
			var px [4]rgb
			for k := range px {
				i, j := cx*2+k&1, cy*2+k>>1
				px[k] = s.subpixel(i, j, stars, l)
			}
			if l.g.quadrants {
				c.quad(x0+cx, y0+cy, toQuad(px))
			} else {
				c.quad(x0+cx, y0+cy, toHalves(px))
			}
		}
	}
	s.drawStars(c, x0, y0, l)
}

// subpixel is the colour of sub-pixel (i, j) in this frame.
func (s *sky) subpixel(i, j int, stars []star, l skyLook) rgb {
	x, y := (float64(i)+0.5)/2, float64(j)+0.5
	if l.mark != nil {
		if c, ok := l.mark.pixel(i-l.mx*2, j-l.my*2, l.sink); ok {
			return c
		}
	}
	c := s.still[j][i]
	// text needs a calm, dark sky behind it
	calm := 0.0
	for _, r := range l.calm {
		dx := math.Max(math.Max(float64(r.x0)-x, x-float64(r.x1)), 0)
		dy := math.Max(math.Max(float64(r.y0)*2-y, y-float64(r.y1)*2), 0)
		calm = math.Max(calm, 1-smoothstep(0, 4, math.Hypot(dx, dy*1.4)))
	}
	if calm > 0 {
		c = c.mix(skyCalm, 0.8*calm)
	}
	// the moon's light: a warm glow close to it, and a pale ring further out
	if l.mark != nil && l.glow > 0 {
		mx := float64(l.mx) + l.mark.moonX/2
		my := float64(l.my)*2 + l.mark.moonY + float64(l.sink)
		if d := math.Hypot(x-mx, y-my); d < 8 {
			k := d / 8
			warm := (1 - smoothstep(0.2, 0.6, k)) * 0.45
			ring := math.Max(0, 1-math.Abs(k-0.78)/0.1) * 0.22
			c = c.mix(haloBlue, ring*l.glow).mix(hexRGB(0xd9a94a), warm*l.glow)
		}
	}
	for k, st := range stars {
		if k < len(s.stars) && covered(l.calm, int(st.x), int(st.y/2)) {
			continue
		}
		c = st.light(x, y, l.t, c)
	}
	// the last row fades into a dark terminal's background; on a light one the picture keeps a clean edge, as
	// the few shades between night and paper would only look muddy
	if fy := y - float64(s.h-1)*2; fy > 0 {
		if l.fade.luma() < 0.45 {
			c = c.mix(l.fade, 0.15+0.75*fy/2)
		} else if fy > 1 {
			c = l.fade
		}
	}
	return c
}

// light is the colour at (x, y) under the star's faint glow, which breathes as the star twinkles. The star itself is
// drawn in glyphs over the painting by drawStars.
func (st star) light(x, y, t float64, c rgb) rgb {
	d := math.Hypot(x-st.x, (y-st.y)*1.3)
	if d > st.size {
		return c
	}
	glow := (1 - smoothstep(0, 1, d/st.size)) * (0.18 + 0.14*st.twinkle(t))
	if st.dim {
		glow *= 0.5
	}
	return c.mix(st.tint, glow)
}

// twinkle is how bright the star is at time t, from 0 to 1.
func (st star) twinkle(t float64) float64 { return 0.5 + 0.5*math.Sin(t*1.9+st.phase) }

// drawStars draws the stars over the painted sky: a point, and for the larger ones thin rays that come and go as
// they twinkle. Stars of the scatter that fall where text goes are left out.
func (s *sky) drawStars(c *canvas, x0, y0 int, l skyLook) {
	for i, st := range append(append([]star(nil), s.stars...), l.named...) {
		x, y := int(st.x), int(st.y/2)
		if i < len(s.stars) && covered(l.calm, x, y) {
			continue
		}
		x, y = x0+x, y0+y
		tw := st.twinkle(l.t)
		if st.dim {
			c.set(x, y, 1, "·", ink(haloBlue.mix(skyLow, 0.25).rgba()))
			continue
		}
		core := st.tint.mix(starCore, 0.35+0.65*tw)
		if st.size < 2.8 {
			c.set(x, y, 1, "·", ink(core.rgba()))
			continue
		}
		c.set(x, y, 1, "•", ink(core.rgba()))
		if l.g.rays && tw > 0.55 && i < len(s.stars) && !covered(l.calm, x-x0+1, y-y0) {
			ray := ink(st.tint.mix(skyMid, 1.25-tw).rgba())
			c.set(x-1, y, 1, "╶", ray)
			c.set(x+1, y, 1, "╴", ray)
		}
	}
}

// covered reports whether cell (x, y) is in one of the rects or next to it.
func covered(rs []rect, x, y int) bool {
	for _, r := range rs {
		if x >= r.x0-1 && x <= r.x1 && y >= r.y0 && y < r.y1 {
			return true
		}
	}
	return false
}
