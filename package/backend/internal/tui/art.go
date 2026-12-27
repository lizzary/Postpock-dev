package tui

import (
	"embed"
	"strings"
)

// The mark is the web app's logo drawn for the terminal: a denim pocket keeping a crescent moon. The pictures are
// pixel art in art/, described in art/README.md.

//go:embed art/*.txt
var artFiles embed.FS

// picture is a grid of pixels, each a byte naming its colour; '.' is transparent.
type picture []string

func loadPicture(name string) picture {
	b, err := artFiles.ReadFile("art/" + name)
	if err != nil {
		panic(err) // embedded: a missing file is a build mistake
	}
	return picture(strings.Fields(string(b)))
}

func (p picture) at(x, y int) byte {
	if y < 0 || y >= len(p) || x < 0 || x >= len(p[y]) {
		return '.'
	}
	return p[y][x]
}

// size is the picture's size in cells.
func (p picture) size() (w, h int) { return (len(p[0]) + 1) / 2, (len(p) + 1) / 2 }

// mark is the moon and the pocket of one size.
type mark struct {
	moon, pocket picture
	moonX, moonY float64 // the middle of the moon in pixels, where its glow is centred
	hem          int     // the pocket's top row: the moon sinks behind it and never shows below it
}

func newMark(moon, pocket string, moonX, moonY float64) mark {
	k := mark{moon: loadPicture(moon), pocket: loadPicture(pocket), moonX: moonX, moonY: moonY}
	for k.hem < len(k.pocket) && !strings.Contains(k.pocket[k.hem], "h") {
		k.hem++
	}
	return k
}

var (
	markLarge = newMark("moon-large.txt", "pocket-large.txt", 15, 3.5)
	markSmall = newMark("moon-small.txt", "pocket-small.txt", 10, 2.5)
)

var artColors = map[byte]rgb{
	'M': hexRGB(0xf3d070), 'm': hexRGB(0xc9963f),
	'D': hexRGB(0x3c5c92), 'd': hexRGB(0x2b4673),
	'h': hexRGB(0x172644),
	'c': hexRGB(0xeadbad),
}

// pixel returns the mark's colour at pixel (x, y) with the moon lowered by sink pixels, if anything is there. The
// moon sits inside the pocket: in front of its inside, behind its front.
func (k mark) pixel(x, y, sink int) (rgb, bool) {
	p := k.pocket.at(x, y)
	if p != '.' && p != 'h' {
		return artColors[p], true
	}
	if y <= k.hem {
		if c, ok := artColors[k.moon.at(x, y-sink)]; ok {
			return c, true
		}
	}
	c, ok := artColors[p]
	return c, ok
}
