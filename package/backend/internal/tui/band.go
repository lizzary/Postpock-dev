package tui

import (
	"image/color"
	"math"
	"time"
)

// The band is the night sky across the top of every page, as the Starry Night is across the top of the web app's home
// page. On the home page it is tall enough for the mark, the name and the state beside it, and the platforms' stars
// further along; the other pages have a narrow strip of it with their title.

const margin = 2 // columns left free at both sides of the terminal

// moon is where the moon sits in the pocket. It rises step by step while PostPock starts and sinks back in while it
// stops; between two places it glides.
type moon struct {
	from, to float64 // pixels sunk into the pocket
	since    time.Time
}

const moonGlide = 900 * time.Millisecond

func newMoon(s Service, now time.Time) moon {
	d := moonDepth(s)
	return moon{from: d, to: d, since: now}
}

func (mo *moon) follow(s Service, now time.Time) {
	if d := moonDepth(s); d != mo.to {
		mo.from, mo.to, mo.since = mo.at(now), d, now
	}
}

func (mo moon) at(now time.Time) float64 {
	t := clamp01(float64(now.Sub(mo.since)) / float64(moonGlide))
	return mo.from + (mo.to-mo.from)*(1-math.Pow(1-t, 3))
}

// moonDepth is how deep the moon sits for the state of the service: all the way out while running.
func moonDepth(s Service) float64 {
	switch s.Phase {
	case Starting:
		return []float64{6, 4, 2}[min(int(s.Step), 2)]
	case Stopping:
		return []float64{1, 3, 5, 7}[min(int(s.Step), 3)]
	}
	return 0
}

// skyFor returns the painted sky of a size, painting it the first time it is needed.
func (m *model) skyFor(w, h, quiet int) *sky {
	k := [3]int{w, h, quiet}
	s, ok := m.skies[k]
	if !ok {
		s = newSky(w, h, quiet)
		m.skies[k] = s
	}
	return s
}

// drawHomeBand draws the home page's band in the top h rows. It reports whether the platforms found room on it.
func (m *model) drawHomeBand(c *canvas, h int) (platforms bool) {
	var k *mark
	switch {
	case h >= 7:
		k = &markLarge
	case h >= 5:
		k = &markSmall
	}
	rows := h - 1 // the last row fades into the terminal
	tx, mx, my := margin+1, margin, 0
	if k != nil {
		mw, mh := k.pocket.size()
		my = max(0, (rows-mh)/2)
		tx = mx + mw + 3
	}
	// three lines beside the mark: the name, the state and how long it has run, with a gap under the name when
	// there is room for one
	lines := []int{0, 1, 2}
	if rows >= 5 {
		lines = []int{0, 2, 3}
	}
	top := max(0, (rows-lines[2]-1)/2)
	step, warn := m.stepLine()
	textW := max(width(m.t.phases[Running])+width(m.snap.Service.URL)+6, width(step), 34)
	calm := []rect{{tx - 1, top, tx + textW + 1, top + lines[2] + 1}}

	// the platforms' stars, at the far end when the sky is wide enough
	var named []star
	var labels []label
	if n := len(m.snap.Platforms); n > 0 && n <= rows {
		labelW := 0
		for _, p := range m.snap.Platforms {
			labelW = max(labelW, width(p.Name)+2+width(m.t.connection[p.State]))
		}
		px := m.w - margin - labelW - 2
		if px-(tx+textW) >= 24 {
			py := (rows - n) / 2
			named, labels = m.platformStars(px, py)
			calm = append(calm, rect{px + 1, py, m.w - margin + 1, py + n})
			platforms = true
		}
	}
	// the strokes stay dark up to a fixed column, so that the picture holds still when the text beside it changes
	quiet := tx + 40
	m.skyFor(m.w, h, quiet).draw(c, 0, 0, m.look(k, mx, my, calm, named))

	x := c.text(tx, top+lines[0], "PostPock", ink(nightInk).bold())
	c.text(x+2, top+lines[0], m.snap.Service.Version, ink(nightInk3))
	m.stateLine(c, tx, top+lines[1], m.w-margin)
	stepInk := nightInk3
	if warn {
		stepInk = nightWarn
	}
	c.fit(tx, top+lines[2], m.w-margin-tx, step, ink(stepInk))
	for _, l := range labels {
		x := c.text(l.x, l.y, l.name, ink(l.name0))
		c.text(x+2, l.y, l.state, ink(l.state0))
	}
	return platforms
}

// drawPageBand draws the narrow band of a page with its title and, at the right, the given note.
func (m *model) drawPageBand(c *canvas, title, note string) int {
	h := m.pageTop() - 1
	tx := margin + 1
	quiet := tx + 24
	calm := []rect{{tx - 1, 0, tx + width("PostPock") + width(title) + 5, 1}}
	nx := m.w - margin - width(note)
	if note != "" {
		calm = append(calm, rect{nx - 1, 0, m.w - margin + 1, 1})
	}
	m.skyFor(m.w, h, quiet).draw(c, 0, 0, m.look(nil, 0, 0, calm, nil))
	y := (h - 1) / 2
	x := c.text(tx, y, "PostPock", ink(nightInk3))
	x = c.text(x+1, y, "›", ink(nightInk3))
	c.text(x+1, y, title, ink(nightInk).bold())
	if note != "" {
		c.text(nx, y, note, ink(nightInk2))
	}
	return h
}

// look is what the sky shows in this frame.
func (m *model) look(k *mark, mx, my int, calm []rect, named []star) skyLook {
	l := skyLook{t: m.now.Sub(m.opened).Seconds(), fade: m.th.bg, calm: calm, named: named}
	if k != nil {
		d := m.moon.at(m.now)
		l.mark, l.mx, l.my = k, mx, my
		l.sink = int(math.Round(d))
		l.glow = 1 - d/8
	}
	return l
}

// bandHeight is the height of the home page's band for the terminal's height.
func (m *model) bandHeight() int {
	switch {
	case m.h >= 34:
		return 8
	case m.h >= 27:
		return 7
	case m.h >= 22:
		return 6
	case m.h >= 18:
		return 5
	}
	return 4
}

// stateLine draws the phase and the address at (x, y) on the sky.
func (m *model) stateLine(c *canvas, x, y, right int) {
	s := m.snap.Service
	dot, tone := "●", nightOK
	switch {
	case s.Phase == Starting:
		dot, tone = m.spinner(), nightGold
	case s.Phase == Stopping:
		dot, tone = m.spinner(), nightWarn
	case m.snap.Library.Problem != nil || !m.snap.Web.Served:
		tone = nightWarn
	}
	x = c.text(x, y, dot, ink(tone))
	x = c.textTo(x+1, y, right, m.t.phases[s.Phase], ink(nightInk).bold())
	if s.Phase != Stopping && s.URL != "" {
		c.textTo(x+2, y, right, s.URL, ink(nightBlue).to(s.URL))
	}
}

// stepLine is what the line under the state says, and whether it is a warning: how far starting or stopping has got,
// that the port moved, or since when PostPock runs.
func (m *model) stepLine() (string, bool) {
	s := m.snap.Service
	switch s.Phase {
	case Starting:
		return m.t.startSteps[min(int(s.Step), len(m.t.startSteps)-1)], false
	case Stopping:
		return m.t.stopSteps[min(int(s.Step), len(m.t.stopSteps)-1)] + " · " + m.t.stopAgain, true
	}
	if s.Wanted != 0 && s.Port != s.Wanted {
		return m.t.portMoved(s.Wanted, s.Port), true
	}
	if s.Started.IsZero() {
		return "", false
	}
	return m.t.since(s.Started.Format("15:04"), m.now.Sub(s.Started)), false
}

// spinner is the sign that something is under way, as in Prism: the dots of a six-dot braille cell going round, a
// frame every 80 ms.
func (m *model) spinner() string {
	return spinnerFrames[int(max(0, m.now.Sub(m.opened))/spinnerFrame)%len(spinnerFrames)]
}

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

const spinnerFrame = 80 * time.Millisecond

// label is a platform's name and connection beside its star.
type label struct {
	x, y          int
	name, state   string
	name0, state0 color.Color // their colours
}

// platformStars places a star for every platform, one under another from (x, y), with its name and connection beside
// it. A connected platform shines gold, an expired one glows amber, and one that is not connected is only a faint point.
func (m *model) platformStars(x, y int) ([]star, []label) {
	var stars []star
	var labels []label
	for i, p := range m.snap.Platforms {
		st := star{x: float64(x) + 0.5, y: float64(y+i)*2 + 1, size: 3, phase: float64(i) * 1.7, tint: starGold}
		l := label{x: x + 2, y: y + i, name: p.Name, state: m.t.connection[p.State], name0: nightInk, state0: nightInk3}
		switch p.State {
		case Expired:
			st.tint, l.name0, l.state0 = hexRGB(0xe8925c), nightWarn, nightWarn
		case NotConnected:
			st.dim, st.tint, l.name0 = true, haloBlue, nightInk3
		}
		stars = append(stars, st)
		labels = append(labels, l)
	}
	return stars, labels
}
