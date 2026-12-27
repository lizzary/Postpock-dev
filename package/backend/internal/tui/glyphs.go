package tui

import (
	"os"
	"runtime"
)

// glyphs are the characters the terminal draws with besides text. Windows Terminal draws block and line characters
// itself and finds the others in fallback fonts. The old console host of Windows draws everything with one font and
// shows a box for what that font lacks, so there the terminal keeps to the WGL4 characters that every Windows console
// font has: the sky is painted with half blocks instead of quadrants, and stitches become plain lines.
type glyphs struct {
	quadrants  bool     // the sky may use quadrants; otherwise it is painted with upper half blocks only
	rays       bool     // stars may have rays
	phases     []string // the sign that something is under way, one after another
	stitch     string   // the stitched rules and hem
	sewn, half string   // the done part of a task's thread, and half a cell of it
	unsewn     string   // the part still to do
	bar        string   // the bar at the left of a notice
	done       string   // a task that finished
}

var (
	richGlyphs = glyphs{
		quadrants: true, rays: true, phases: []string{"◐", "◓", "◑", "◒"},
		stitch: "┄", sewn: "━", half: "╸", unsewn: "┄", bar: "▍", done: "✓",
	}
	plainGlyphs = glyphs{
		phases: []string{"●", "○"},
		stitch: "─", sewn: "─", unsewn: "·", bar: "▌", done: "√",
	}
)

// glyphsHere picks the glyphs for the terminal the program runs in. Terminals other than the console host say who
// they are in the environment.
func glyphsHere() glyphs {
	if runtime.GOOS != "windows" {
		return richGlyphs
	}
	for _, v := range []string{"WT_SESSION", "TERM_PROGRAM", "ConEmuPID"} {
		if os.Getenv(v) != "" {
			return richGlyphs
		}
	}
	return plainGlyphs
}
