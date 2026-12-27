package tui

import (
	"image/color"

	"rsc.io/qr"
)

// The access page: the addresses PostPock can be opened at, with a code a phone can scan for the chosen network
// address, and what server mode, the password and MCP are set to.

// pageTop is the first row under the band of a page.
func (m *model) pageTop() int {
	if m.h < 22 {
		return 3
	}
	return 4
}

// phoneCode is the code a phone can scan for the chosen network address, when there is one and room to show it at
// the right of the page.
func (m *model) phoneCode() *qr.Code {
	a := m.snap.Access
	if !a.ServerOn || len(a.Addresses) == 0 {
		return nil
	}
	code, err := qr.Encode(a.Addresses[m.address].URL, qr.L)
	if err != nil {
		return nil
	}
	w, h := code.Size+4, (code.Size+5)/2
	if m.h-2-1-m.pageTop() < h+2 || m.right()-margin-w-4 < 44 {
		return nil
	}
	return code
}

func (m *model) drawAccess(c *canvas, bottom int) {
	th, t, a := m.th, m.t, m.snap.Access
	y := m.drawPageBand(c, t.pageTitles[pageAccess], "") + 1
	end := m.right()

	code := m.phoneCode()
	if code != nil {
		cw, ch := code.Size+4, (code.Size+5)/2
		x := end - cw
		m.drawCode(c, x, y, code)
		c.fit(x, y+ch, cw, t.scan, ink(th.ink3))
		end = x - 4
	}

	y = m.heading(c, y, t.addresses, end)
	nameW := width(t.thisComputer)
	for _, ad := range a.Addresses {
		nameW = max(nameW, width(ad.Name))
	}
	url := m.snap.Service.URL
	if url == "" {
		url = t.notYet
	}
	x := c.text(margin+2, y, pad(t.thisComputer, nameW), ink(th.ink2))
	c.textTo(x+3, y, end, url, ink(th.blue).to(m.snap.Service.URL))
	y++
	if a.ServerOn {
		for i, ad := range a.Addresses {
			nc, mark := th.ink2, " "
			if i == m.address && code != nil {
				nc, mark = th.ink, "›"
			}
			c.text(margin, y, mark, ink(th.gold))
			x := c.text(margin+2, y, pad(ad.Name, nameW), ink(nc))
			c.textTo(x+3, y, end, ad.URL, ink(th.blue).to(ad.URL))
			y++
		}
	}
	y++

	// server mode, saved and actual
	y = m.heading(c, y, t.network, end)
	var tone color.Color = th.ink
	state := t.networkState[b2i(a.ServerOn)]
	if a.ServerSaved != a.ServerOn {
		state, tone = t.networkAfter[b2i(a.ServerSaved)], th.warn
	}
	y = m.stateRow(c, y, end, state, tone, t.networkHint[b2i(a.ServerSaved)])
	if a.ServerOn && len(a.Addresses) == 0 {
		y = m.stateRow(c, y, end, t.noNetwork, th.warn, "")
	}
	y++

	y = m.heading(c, y, t.passwordTitle, end)
	tone = th.ink
	if !a.Password && (a.ServerOn || a.ServerSaved) {
		tone = th.warn
	}
	hint := ""
	if a.Password {
		hint = "/reset_pwd"
	}
	y = m.stateRow(c, y, end, t.passwordState[b2i(a.Password)], tone, hint)
	y++

	y = m.heading(c, y, "MCP", end)
	state = t.mcpState[b2i(a.MCP)]
	if a.MCP && a.MCPURL != "" {
		x := c.textTo(margin+2, y, end, state, ink(th.ink))
		c.textTo(x+3, y, end, a.MCPURL, ink(th.blue).to(a.MCPURL))
		c.right(end, y, t.mcpHint[1], ink(th.ink3))
		return
	}
	m.stateRow(c, y, end, state, th.ink, t.mcpHint[b2i(a.MCP)])
}

// heading draws a section's title on a stitched rule that runs to end, and returns the row under it.
func (m *model) heading(c *canvas, y int, title string, end int) int {
	x := c.text(margin, y, title, ink(m.th.ink3))
	m.stitch(c, x+1, y, end-x-1)
	return y + 1
}

// stateRow draws a sentence and, at the right when it fits, the command that changes it.
func (m *model) stateRow(c *canvas, y, end int, s string, tone color.Color, hint string) int {
	lines := wrap(s, end-margin-2-width(hint)-4)
	for i, l := range lines {
		c.text(margin+2, y+i, l, ink(tone))
	}
	if hint != "" {
		c.right(end, y, hint, ink(m.th.ink3))
	}
	return y + len(lines)
}

// drawCode draws a QR code as dark squares on paper, two rows of squares to a row of cells, inside a quiet margin
// of two squares that scanners need.
func (m *model) drawCode(c *canvas, x, y int, code *qr.Code) {
	paper, dot := hexRGB(0xf3efe7).rgba(), hexRGB(0x1d2536).rgba()
	n := code.Size + 4
	dark := func(i, j int) bool {
		i, j = i-2, j-2
		return i >= 0 && j >= 0 && i < code.Size && j < code.Size && code.Black(i, j)
	}
	for r := 0; r < (n+1)/2; r++ {
		for i := 0; i < n; i++ {
			top, low := dark(i, 2*r), dark(i, 2*r+1)
			g := " "
			switch {
			case top && low:
				g = "█"
			case top:
				g = "▀"
			case low:
				g = "▄"
			}
			c.set(x+i, y+r, 1, g, pen{fg: dot, bg: paper})
		}
	}
}
