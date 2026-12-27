package tui

import (
	"image/color"
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// canvas is the frame being drawn. Pages place text and pictures at exact cells, later drawing covers earlier
// drawing, and whatever falls outside is clipped. It renders to one string for Bubble Tea.
type canvas struct {
	buf  *uv.Buffer
	w, h int
}

// reset readies the canvas for a frame of w×h cells, reusing its cells when the size is unchanged.
func (c *canvas) reset(w, h int) *canvas {
	if c == nil || c.w != w || c.h != h {
		return &canvas{buf: uv.NewBuffer(w, h), w: w, h: h}
	}
	c.buf.Clear()
	return c
}

func (c *canvas) render() string { return c.buf.Render() }

// pen is how text is drawn. A nil background leaves the cell's own background, so text can sit on a picture.
type pen struct {
	fg, bg color.Color
	attrs  uint8
	link   string
}

func ink(c color.Color) pen { return pen{fg: c} }

func (p pen) bold() pen             { p.attrs |= uv.AttrBold; return p }
func (p pen) on(bg color.Color) pen { p.bg = bg; return p }
func (p pen) to(url string) pen     { p.link = url; return p }

func (c *canvas) in(x, y int) bool { return x >= 0 && y >= 0 && x < c.w && y < c.h }

// set puts one grapheme of width w at (x, y).
func (c *canvas) set(x, y, w int, g string, p pen) {
	if !c.in(x, y) || x+w > c.w {
		return
	}
	bg := p.bg
	if bg == nil {
		if under := c.buf.CellAt(x, y); under != nil {
			bg = under.Style.Bg
		}
	}
	c.buf.SetCell(x, y, &uv.Cell{Content: g, Width: w, Style: uv.Style{Fg: p.fg, Bg: bg, Attrs: p.attrs}, Link: uv.Link{URL: p.link}})
}

// text draws s from x and returns the column after it.
func (c *canvas) text(x, y int, s string, p pen) int {
	return c.textTo(x, y, c.w, s, p)
}

// textTo draws s from x without passing column right; a wide character that would cross it is left out.
func (c *canvas) textTo(x, y, right int, s string, p pen) int {
	for s != "" {
		g, w := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		s = s[len(g):]
		if w == 0 {
			continue
		}
		if x+w > right {
			break
		}
		if g == "\t" || g == "\n" || g == "\r" {
			g = " "
		}
		c.set(x, y, w, g, p)
		x += w
	}
	return x
}

// fit draws s cut to w columns, with an ellipsis where it was cut.
func (c *canvas) fit(x, y, w int, s string, p pen) int {
	return c.text(x, y, cut(s, w), p)
}

// figures draws s cut to w columns, with its numbers in num and the words around them in rest.
func (c *canvas) figures(x, y, w int, s string, num, rest pen) int {
	rs := []rune(cut(s, w))
	for i := 0; i < len(rs); {
		fig := isFigure(rs, i)
		j := i + 1
		for j < len(rs) && isFigure(rs, j) == fig {
			j++
		}
		p := rest
		if fig {
			p = num
		}
		x = c.text(x, y, string(rs[i:j]), p)
		i = j
	}
	return x
}

// isFigure reports whether rs[i] belongs to a number: a digit, or the comma or point between two digits.
func isFigure(rs []rune, i int) bool {
	digit := func(r rune) bool { return r >= '0' && r <= '9' }
	if digit(rs[i]) {
		return true
	}
	return (rs[i] == ',' || rs[i] == '.') && i > 0 && i+1 < len(rs) && digit(rs[i-1]) && digit(rs[i+1])
}

// right draws s so that it ends just before column end, and returns where it starts.
func (c *canvas) right(end, y int, s string, p pen) int {
	x := end - width(s)
	c.text(x, y, s, p)
	return x
}

// fill paints a w×h block in the background colour bg.
func (c *canvas) fill(x, y, w, h int, bg color.Color) {
	cell := &uv.Cell{Content: " ", Width: 1, Style: uv.Style{Bg: bg}}
	for j := max(y, 0); j < min(y+h, c.h); j++ {
		for i := max(x, 0); i < min(x+w, c.w); i++ {
			c.buf.SetCell(i, j, cell)
		}
	}
}

// repeat draws glyph n times from x.
func (c *canvas) repeat(x, y, n int, glyph string, p pen) {
	for i := 0; i < n; i++ {
		c.set(x+i, y, 1, glyph, p)
	}
}

// quad draws a painted cell.
func (c *canvas) quad(x, y int, q quad) {
	if c.in(x, y) {
		c.buf.SetCell(x, y, &uv.Cell{Content: q.glyph, Width: 1, Style: uv.Style{Fg: q.fg.rgba(), Bg: q.bg.rgba()}})
	}
}

// width is the number of columns s takes.
func width(s string) int {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] >= 0x80 {
			return ansi.StringWidth(s)
		}
	}
	return len(s)
}

// cut shortens s to w columns, ending in an ellipsis when anything was cut.
func cut(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if width(s) <= w {
		return s
	}
	return ansi.Truncate(s, w, "…")
}

// cutMiddle shortens s to w columns by taking out its middle, which keeps a path's drive and last folder.
func cutMiddle(s string, w int) string {
	if width(s) <= w {
		return s
	}
	if w < 5 {
		return cut(s, w)
	}
	head := (w - 1) / 2
	tail := w - 1 - head
	return ansi.Truncate(s, head, "") + "…" + ansi.TruncateLeft(s, width(s)-tail, "")
}

// pad fills s with spaces up to w columns.
func pad(s string, w int) string {
	if d := w - width(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

// wrap breaks s into lines of at most w columns, between words where it can. CJK text, which has no spaces, breaks
// between any two characters.
func wrap(s string, w int) []string {
	if w <= 0 {
		return nil
	}
	var lines []string
	for _, para := range strings.Split(s, "\n") {
		line, lw := "", 0
		for para != "" {
			g, gw := ansi.FirstGraphemeCluster(para, ansi.GraphemeWidth)
			// take a whole word when the next grapheme starts one
			word, ww := g, gw
			if g != " " && gw == 1 {
				rest := para[len(g):]
				for rest != "" {
					n, nw := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
					if n == " " || nw != 1 {
						break
					}
					word += n
					ww += nw
					rest = rest[len(n):]
				}
			}
			para = para[len(word):]
			switch {
			case lw+ww <= w:
				line += word
				lw += ww
			case word == " ":
				lines = append(lines, line)
				line, lw = "", 0
			case ww > w:
				// a word longer than the line is broken where the line ends
				for word != "" {
					n, nw := ansi.FirstGraphemeCluster(word, ansi.GraphemeWidth)
					if lw+nw > w {
						lines = append(lines, line)
						line, lw = "", 0
					}
					line += n
					lw += nw
					word = word[len(n):]
				}
			default:
				lines = append(lines, strings.TrimRight(line, " "))
				line, lw = word, ww
			}
		}
		lines = append(lines, strings.TrimRight(line, " "))
	}
	return lines
}
