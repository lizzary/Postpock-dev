package tui

import "image/color"

// theme is the web app's palette for the terminal's background: ink on paper for a light terminal, cream on night for
// a dark one. The terminal's own background is never painted over, except by the night sky, which is a picture and
// looks the same on both.
type theme struct {
	dark bool
	bg   rgb // the terminal's background, as it reported it

	ink, ink2, ink3, ink4 color.RGBA // text, from strongest to faintest
	rule                  color.RGBA // stitches and hairlines
	field                 color.RGBA // the chosen row of a menu, and other raised areas
	gold, blue            color.RGBA // the moon's gold and the evening blue of links
	ok, warn, danger      color.RGBA
}

// defaultBackground is what Windows Terminal shows when the terminal does not say.
var defaultBackground = hexRGB(0x0c0c0c)

func newTheme(bg color.Color) theme {
	b := defaultBackground
	if bg != nil {
		b = fromColor(bg)
	}
	c := func(h uint32) color.RGBA { return hexRGB(h).rgba() }
	if b.luma() > 0.45 {
		return theme{
			dark: false, bg: b,
			ink: c(0x232a37), ink2: c(0x535b6a), ink3: c(0x80858f), ink4: c(0xa9acb2),
			rule:  b.mix(hexRGB(0x232a37), 0.22).rgba(),
			field: b.mix(hexRGB(0x5e4b2a), 0.09).rgba(),
			gold:  c(0xa87a1a), blue: c(0x3b5b9b),
			ok: c(0x3f7a52), warn: c(0xa86a1c), danger: c(0xb2564a),
		}
	}
	return theme{
		dark: true, bg: b,
		ink: c(0xe8e3d6), ink2: c(0xadb0b8), ink3: c(0x7d828c), ink4: c(0x50555f),
		rule:  b.mix(hexRGB(0xe8e3d6), 0.2).rgba(),
		field: b.mix(hexRGB(0xc8d2e6), 0.09).rgba(),
		gold:  c(0xe3c066), blue: c(0x94acde),
		ok: c(0x82b490), warn: c(0xdda85d), danger: c(0xdd8a7d),
	}
}

// The night sky is a picture: its text has colours of its own, whatever the terminal's background.
var (
	nightInk  = hexRGB(0xf1ebdc).rgba()
	nightInk2 = hexRGB(0xb3b8c4).rgba()
	nightInk3 = hexRGB(0x8189a0).rgba()
	nightGold = hexRGB(0xf0cf72).rgba()
	nightBlue = hexRGB(0xa9c0ec).rgba()
	nightOK   = hexRGB(0x93cba4).rgba()
	nightWarn = hexRGB(0xf0b86a).rgba()
	nightRed  = hexRGB(0xf09d8f).rgba()
)
