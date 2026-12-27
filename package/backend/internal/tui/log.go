package tui

import (
	"log/slog"
	"strings"
)

// The log page shows the server's log, newest at the bottom, from a chosen level up. It follows new entries until
// the user scrolls back; then it holds still and counts what arrives below.

const (
	levelDebug = slog.LevelDebug
	levelInfo  = slog.LevelInfo
	levelWarn  = slog.LevelWarn
	levelError = slog.LevelError
)

func levelNamed(s string) slog.Level {
	switch s {
	case "debug":
		return levelDebug
	case "warn":
		return levelWarn
	case "error":
		return levelError
	}
	return levelInfo
}

// levelIndex is a level's place among debug, info, warn and error.
func levelIndex(l slog.Level) int {
	switch {
	case l >= levelError:
		return 3
	case l >= levelWarn:
		return 2
	case l >= levelInfo:
		return 1
	}
	return 0
}

// logView is how the log page is scrolled.
type logView struct {
	level  slog.Level
	back   int // lines scrolled up from the newest; 0 follows the log
	unseen int // entries that arrived below while scrolled up
}

// arrived keeps a scrolled-up view still while new entries push the log up.
func (v *logView) arrived(m *model, fresh []LogEntry) {
	if v.back == 0 {
		return
	}
	lay := m.logLayout()
	for _, e := range fresh {
		if e.Level >= v.level {
			v.back += len(lay.lines(e))
			v.unseen++
		}
	}
}

// logLayout is where the columns of the log go.
type logLayout struct{ level, module, msg, end int }

func (m *model) logLayout() logLayout {
	l := logLayout{level: margin + 10, end: m.right() - 1}
	l.module = l.level + m.t.levelWidth + 2
	modW := 0
	for _, e := range m.entries {
		modW = max(modW, width(e.Module))
	}
	l.msg = l.module + min(modW, 10) + 2
	if l.end-l.msg < 30 {
		// narrow: the module goes, the message starts after the level
		l.msg = l.module
		l.module = 0
	}
	return l
}

// logLine is one row of an entry: the first carries its time, level and module.
type logLine struct {
	msg, attrs string
	first      bool
}

// lines breaks an entry into rows: the message, wrapped, then its attributes, on the message's last row when they fit.
func (l logLayout) lines(e LogEntry) []logLine {
	w := max(10, l.end-l.msg)
	var out []logLine
	for i, s := range wrap(e.Message, w) {
		out = append(out, logLine{msg: s, first: i == 0})
	}
	if len(e.Attrs) == 0 {
		return out
	}
	parts := make([]string, len(e.Attrs))
	for i, a := range e.Attrs {
		parts[i] = a.Key + "=" + a.Value
	}
	attrs := strings.Join(parts, "  ")
	if last := &out[len(out)-1]; width(last.msg)+3+width(attrs) <= w {
		last.attrs = attrs
		return out
	}
	for _, s := range wrap(attrs, w) {
		out = append(out, logLine{attrs: strings.TrimSpace(s)})
	}
	return out
}

func (m *model) drawLog(c *canvas, bottom int) {
	v := &m.logv
	note := m.t.levelFrom(levelIndex(v.level))
	y := m.drawPageBand(c, m.t.pageTitles[pageLog], note) + 1
	room := bottom - 1 - y
	if room <= 0 {
		return
	}
	lay := m.logLayout()
	// gather rows from the newest back, as many as the view needs and one more, to know whether there is more above
	type row struct {
		e    *LogEntry
		line logLine
	}
	var rows []row // newest first
	for i := len(m.entries) - 1; i >= 0 && len(rows) <= room+v.back; i-- {
		e := &m.entries[i]
		if e.Level < v.level {
			continue
		}
		ls := lay.lines(*e)
		for j := len(ls) - 1; j >= 0; j-- {
			rows = append(rows, row{e, ls[j]})
		}
	}
	if len(rows) == 0 {
		c.text(margin, y, m.t.noLog, ink(m.th.ink3))
		return
	}
	v.back = max(0, min(v.back, len(rows)-room))
	if v.back == 0 {
		v.unseen = 0
	}
	// the newest row sits at the bottom, unless the log does not fill the page yet
	shown := min(room, len(rows)-v.back)
	for i := 0; i < shown; i++ {
		r := rows[v.back+shown-1-i]
		m.drawLogLine(c, y+i, lay, r.e, r.line)
	}
	if len(rows) > v.back+room {
		c.text(m.right(), y, "↑", ink(m.th.ink3))
	}
	if v.back > 0 {
		s := m.t.below(v.unseen)
		c.fill(m.right()-width(s)-2, bottom-1, width(s)+2, 1, m.th.bg.rgba())
		c.right(m.right(), bottom-1, s, ink(m.th.gold))
	}
}

func (m *model) drawLogLine(c *canvas, y int, lay logLayout, e *LogEntry, l logLine) {
	th := m.th
	tag, tc, mc := m.t.levels[0], th.ink4, th.ink3
	switch {
	case e.Level >= levelError:
		tag, tc, mc = m.t.levels[3], th.danger, th.ink
	case e.Level >= levelWarn:
		tag, tc, mc = m.t.levels[2], th.warn, th.ink
	case e.Level >= levelInfo:
		tag, tc, mc = m.t.levels[1], th.blue, th.ink
	}
	if l.first {
		c.text(margin, y, e.Time.Format("15:04:05"), ink(th.ink3))
		c.text(lay.level, y, tag, ink(tc))
		if lay.module > 0 {
			c.fit(lay.module, y, lay.msg-lay.module-2, e.Module, ink(th.ink2))
		}
	}
	x := lay.msg
	if l.msg != "" {
		x = c.textTo(x, y, lay.end, l.msg, ink(mc)) + 3
	}
	if l.attrs != "" {
		m.drawAttrs(c, x, y, lay.end, l.attrs)
	}
}

// drawAttrs draws key=value pairs with the keys quieter than the values.
func (m *model) drawAttrs(c *canvas, x, y, end int, s string) {
	for i, part := range strings.Split(s, "  ") {
		if i > 0 {
			x += 2
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			x = c.textTo(x, y, end, part, ink(m.th.ink3))
			continue
		}
		x = c.textTo(x, y, end, k+"=", ink(m.th.ink4))
		x = c.textTo(x, y, end, v, ink(m.th.ink3))
	}
}

// scroll moves the page's list for a key and reports whether the page has one to move.
func (m *model) scroll(key string) bool {
	room := m.h - 3 - m.pageTop()
	step := map[string]int{"up": -1, "down": 1, "pgup": -(room - 1), "pgdown": room - 1, "home": -1 << 30, "end": 1 << 30}[key]
	switch m.page {
	case pageLog:
		m.logv.back = max(0, m.logv.back-step) // drawLog keeps it within the log
		if m.logv.back == 0 {
			m.logv.unseen = 0
		}
	case pageTasks:
		m.taskTop = max(0, m.taskTop+step)
	case pageHelp:
		m.helpTop = max(0, m.helpTop+step)
	case pageAccess:
		n := len(m.snap.Access.Addresses)
		if key != "up" && key != "down" || n < 2 || m.phoneCode() == nil {
			return false
		}
		m.address = (m.address + step + n) % n
	default:
		return false
	}
	return true
}
