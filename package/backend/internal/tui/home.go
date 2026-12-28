package tui

import (
	"image/color"
	"strings"
	"time"
)

// The home page: the band with the mark and the state; then what needs attention, if anything; then the library, who
// can reach PostPock and what indexing runs on; then the tasks. Everything else is a command away.

func (m *model) drawHome(c *canvas, bottom int) {
	bh := m.bandHeight()
	inBand := m.drawHomeBand(c, bh)
	y := bh + 1
	if m.h < 22 {
		y = bh
	}
	y = m.drawNotices(c, y, bottom)
	y = m.drawSummary(c, y, bottom, !inBand)
	m.drawHomeTasks(c, y+1, bottom)
}

// notice is something wrong that the user should know about: it stands out from the page with a bar at its left.
type notice struct {
	head, body string
}

func (m *model) notices() []notice {
	var ns []notice
	if p := m.snap.Library.Problem; p != nil && m.snap.Service.Phase == Running {
		body := m.t.problems[min(int(p.Kind), len(m.t.problems)-1)]
		if p.Kind == ProblemOther && p.Detail != "" {
			body = p.Detail
		}
		ns = append(ns, notice{head: m.t.libraryDown, body: body + " " + m.t.libraryFix})
	}
	if w := m.snap.Web; !w.Served && m.snap.Service.Phase == Running {
		body := m.t.webReasons[min(int(w.Reason), len(m.t.webReasons)-1)]
		if w.Reason == WebUnreadable && w.Detail != "" {
			body += " " + w.Detail
		}
		ns = append(ns, notice{head: m.t.apiOnly, body: body})
	}
	return ns
}

// drawNotices draws the notices from row y and returns the row after them.
func (m *model) drawNotices(c *canvas, y, bottom int) int {
	for _, n := range m.notices() {
		if y+2 > bottom-4 {
			break
		}
		w := m.right() - margin - 2
		x := margin + 2
		c.text(margin, y, "▍", ink(m.th.warn))
		hx := c.text(x, y, n.head, ink(m.th.warn).bold())
		body := wrap(n.body, w-(hx-x)-2)
		if len(body) == 1 && m.right()-hx-2 >= width(body[0]) {
			c.text(hx+2, y, body[0], ink(m.th.ink2))
			y += 2
			continue
		}
		for _, l := range wrap(n.body, w) {
			y++
			c.text(margin, y, "▍", ink(m.th.warn))
			c.text(x, y, l, ink(m.th.ink2))
		}
		y += 2
	}
	return y
}

// column is one block of the summary: a title on a stitched rule, and a few short lines.
type column struct {
	title string
	lines []span
}

// span is a line of the summary.
type span struct {
	s    string
	co   color.Color
	kind spanKind
}

type spanKind int

const (
	plain   spanKind = iota
	figures          // a line of counts: the numbers stand out from the words
	path             // a folder: when too long it loses its middle, keeping the drive and the last folder
)

func (m *model) summary(platforms bool) []column {
	th, t := m.th, m.t
	var cols []column

	lib := m.snap.Library
	if lib.Problem == nil && lib.Path != "" {
		size := t.counting
		if lib.Size >= 0 {
			size = sizeText(lib.Size)
		}
		cols = append(cols, column{title: t.library, lines: []span{
			{t.postsBy(lib.Posts, lib.Authors), th.ink2, figures},
			{t.filesSize(lib.Files, size), th.ink2, figures},
			{lib.Path, th.ink3, path},
		}})
	}

	a := m.snap.Access
	reach := span{s: t.reach[b2i(a.ServerOn)], co: th.ink}
	if a.ServerSaved != a.ServerOn {
		reach = span{s: t.reachAfter[b2i(a.ServerSaved)], co: th.warn}
	}
	pwd := span{s: t.password[b2i(a.Password)], co: th.ink2}
	if !a.Password && (a.ServerOn || a.ServerSaved) {
		pwd.co = th.warn
	}
	cols = append(cols, column{title: t.access, lines: []span{reach, pwd, {s: t.mcp[b2i(a.MCP)], co: th.ink2}}})

	r := m.snap.Runtime
	var eng []span
	switch {
	case r.GPUUnavailable:
		eng = append(eng, span{s: t.errors["gpuUnavailable"], co: th.warn})
	case r.Engine == "":
		eng = append(eng, span{s: t.engineMissing, co: th.warn})
	case len(r.GPU) > 0:
		eng = append(eng, span{s: "ONNX Runtime " + r.Engine + " · " + strings.Join(r.GPU, ", "), co: th.ink})
	default:
		eng = append(eng, span{s: "ONNX Runtime " + r.Engine + " · CPU", co: th.ink})
	}
	for _, md := range r.Models {
		eng = append(eng, span{s: md.Name + " · " + md.Device + " · " + m.modelState(md), co: th.ink2})
	}
	if len(r.Models) == 0 {
		eng = append(eng, span{s: t.noModel, co: th.ink3})
	}
	cols = append(cols, column{title: t.engine, lines: eng})

	if platforms && len(m.snap.Platforms) > 0 {
		var ls []span
		for _, p := range m.snap.Platforms {
			co := th.ink
			switch p.State {
			case Expired:
				co = th.warn
			case NotConnected:
				co = th.ink3
			}
			ls = append(ls, span{s: p.Name + "  " + t.connection[p.State], co: co})
		}
		cols = append(cols, column{title: t.platforms, lines: ls})
	}
	return cols
}

// modelState says whether a model is in use or since when it has been idle.
func (m *model) modelState(md Model) string {
	idle := m.now.Sub(md.LastUsed)
	if idle < 10*time.Second {
		return m.t.inUse
	}
	return m.t.idle(idle)
}

// drawSummary draws the summary's columns side by side, as many to a row as fit, and returns the row after them.
func (m *model) drawSummary(c *canvas, y, bottom int, platforms bool) int {
	cols := m.summary(platforms)
	avail := m.right() - margin
	const gap = 4
	per := len(cols)
	for per > 1 && (avail-(per-1)*gap)/per < 28 {
		per--
	}
	cw := (avail - (per-1)*gap) / per
	for i := 0; i < len(cols); i += per {
		row := cols[i:min(i+per, len(cols))]
		h := 0
		for _, col := range row {
			h = max(h, 1+len(col.lines))
		}
		if y+h > bottom-4 {
			// too little room: keep the first line of each column, and the tasks below
			h = 2
			if y+h > bottom-4 {
				return y
			}
		}
		for j, col := range row {
			m.drawColumn(c, margin+j*(cw+gap), y, cw, h, col)
		}
		y += h + 1
	}
	return y
}

func (m *model) drawColumn(c *canvas, x, y, w, h int, col column) {
	tx := c.text(x, y, col.title, ink(m.th.ink3))
	m.stitch(c, tx+1, y, x+w-tx-1)
	for i, l := range col.lines {
		if i+1 >= h {
			break
		}
		switch l.kind {
		case figures:
			c.figures(x, y+1+i, w, l.s, ink(m.th.ink).bold(), ink(l.co))
		case path:
			c.text(x, y+1+i, cutMiddle(l.s, w), ink(l.co))
		default:
			c.fit(x, y+1+i, w, l.s, ink(l.co))
		}
	}
}

// stitch draws a stitched rule n columns long.
func (m *model) stitch(c *canvas, x, y, n int) {
	c.repeat(x, y, n, "┄", ink(m.th.rule))
}

// drawHomeTasks draws the tasks from row y: the running ones, then those waiting, then the latest finished.
func (m *model) drawHomeTasks(c *canvas, y, bottom int) {
	if y >= bottom-1 {
		return
	}
	running, queued := m.counts()
	tx := c.text(margin, y, m.t.tasks, ink(m.th.ink3))
	note := m.t.taskCounts(running, queued)
	end := m.right()
	nx := end - width(note)
	m.stitch(c, tx+1, y, nx-tx-2)
	c.text(nx, y, note, ink(m.th.ink3))
	y++
	if len(m.snap.Tasks) == 0 {
		c.text(margin, y+1, m.t.noTasks, ink(m.th.ink4))
		return
	}
	room := bottom - 1 - y // a blank row stays above the hem
	tasks := m.snap.Tasks
	if len(tasks) > room {
		tasks = tasks[:max(room-1, 0)]
	}
	cols := m.taskColumns()
	for i, t := range tasks {
		m.drawTaskRow(c, y+i, t, cols)
	}
	if more := len(m.snap.Tasks) - len(tasks); more > 0 && room > 0 {
		c.text(cols.name, y+len(tasks), m.t.moreTasks(more), ink(m.th.ink3))
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
