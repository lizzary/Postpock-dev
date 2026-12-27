package tui

import (
	"strings"
	"time"
)

// A task takes one row: what it is, whom it is about, and how far it has got. Running tasks sew a thread across the
// row, the stitching of the pocket: what is done is sewn in gold, what is left is still a dotted line.

// taskCols is where the parts of a task row go.
type taskCols struct {
	glyph, name, subject, thread, end int
	threadW                           int
	stage                             bool // there is room for the stage and the time left
}

func (m *model) taskColumns() taskCols {
	nameW, subjectW, countW, stageW := 0, 0, 10, 0
	for _, t := range m.snap.Tasks {
		nameW = max(nameW, width(m.t.taskType(t.Type)))
		subjectW = max(subjectW, width(m.taskSubject(t)))
		if t.State == Active {
			countW = max(countW, width(m.t.progress(t)))
			stageW = max(stageW, width(m.stageText(t))+width(m.t.left(59*time.Minute))+3)
		}
	}
	c := taskCols{glyph: margin, name: margin + 2, end: m.right(), stage: m.w >= 96}
	c.subject = c.name + min(nameW, 18) + 3
	// whom the task is about gets what the thread can spare, and the thread what the count and the stage leave
	after := 2 + countW
	if c.stage {
		after += 3 + stageW
	}
	const minThread = 12
	subjectW = max(12, min(subjectW, c.end-c.subject-2-minThread-after, 44))
	c.thread = c.subject + subjectW + 2
	c.threadW = max(8, min(28, c.end-c.thread-after))
	if m.w < 72 {
		// no room for whom the task is about
		c.thread, c.subject = c.subject, 0
		c.threadW = max(8, min(20, c.end-c.thread-2-countW))
	}
	return c
}

// drawTaskRow draws one task on row y.
func (m *model) drawTaskRow(c *canvas, y int, t Task, cols taskCols) {
	th := m.th
	// as in Prism: the spinner while it runs, an open circle while it waits, and once it has finished a green dot,
	// a cross or a quiet point
	glyph, gc, nc := "○", th.ink4, th.ink2
	switch t.State {
	case Active:
		glyph, gc, nc = m.spinner(), th.gold, th.ink
	case Done:
		glyph, gc = "●", th.ok
	case Failed:
		glyph, gc = "×", th.danger
	case Canceled:
		glyph, gc, nc = "·", th.ink3, th.ink3
	}
	c.text(cols.glyph, y, glyph, ink(gc))
	limit := cols.thread - 2
	if cols.subject > 0 {
		limit = cols.subject - 2
	}
	c.fit(cols.name, y, limit-cols.name, m.t.taskType(t.Type), ink(nc))
	if cols.subject > 0 {
		c.fit(cols.subject, y, cols.thread-2-cols.subject, m.taskSubject(t), ink(th.ink3))
	}

	x := cols.thread
	switch t.State {
	case Active:
		m.drawThread(c, x, y, cols.threadW, t)
		x += cols.threadW + 2
		x = c.textTo(x, y, cols.end, m.t.progress(t), ink(th.ink2))
		if cols.stage {
			right := m.stageText(t)
			if left, ok := m.timeLeft(t); ok {
				right += " · " + left
			}
			if x+2+width(right) <= cols.end {
				c.right(cols.end, y, right, ink(th.ink3))
			}
		}
	case Queued:
		c.textTo(x, y, cols.end, m.t.queued(t.Queue), ink(th.ink3))
	case Done:
		x = c.textTo(x, y, cols.end, m.t.result(t), ink(th.ink2))
		m.finishedAt(c, x, y, cols, t)
	case Failed:
		x = c.textTo(x, y, cols.end, m.t.failure(t), ink(th.danger))
		m.finishedAt(c, x, y, cols, t)
	case Canceled:
		x = c.textTo(x, y, cols.end, m.t.canceled, ink(th.ink3))
		m.finishedAt(c, x, y, cols, t)
	}
}

// finishedAt says at the row's end how long ago the task finished: "just now", then the minutes, then the time.
func (m *model) finishedAt(c *canvas, x, y int, cols taskCols, t Task) {
	if t.Finished.IsZero() {
		return
	}
	if ago := m.t.ago(t.Finished, m.now); x+2+width(ago) <= cols.end {
		c.right(cols.end, y, ago, ink(m.th.ink4))
	}
}

// drawThread sews the task's progress across w columns.
func (m *model) drawThread(c *canvas, x, y, w int, t Task) {
	done, left := ink(m.th.gold), ink(m.th.rule)
	if t.Stage == "waiting" {
		done = ink(m.th.ink3) // paused until the platform takes requests again
	}
	c.repeat(x, y, w, m.g.unsewn, left)
	if t.Total <= 0 {
		// not known yet: a short length of thread travels along
		n := min(4, w)
		at := int(max(0, m.now.Sub(m.opened))/(110*time.Millisecond)) % (w + n)
		for i := 0; i < n; i++ {
			if p := at - n + i; p >= 0 && p < w {
				c.set(x+p, y, 1, m.g.sewn, done)
			}
		}
		return
	}
	f := float64(min(t.Done, t.Total)) / float64(t.Total)
	half := int(f*float64(w)*2 + 0.5)
	c.repeat(x, y, half/2, m.g.sewn, done)
	if half%2 == 1 && m.g.half != "" {
		c.set(x+half/2, y, 1, m.g.half, done)
	}
}

// taskSubject is whom or what the task is about: the platform and its authors, or the model, snapshot or file.
func (m *model) taskSubject(t Task) string {
	var parts []string
	if t.Platform != "" {
		parts = append(parts, t.Platform)
	}
	switch {
	case t.AuthorN == 1 && len(t.Authors) > 0:
		parts = append(parts, t.Authors[0])
	case t.AuthorN > 1 && len(t.Authors) > 0:
		parts = append(parts, m.t.andMore(t.Authors[0], 1, t.AuthorN))
	case t.AuthorN > 1:
		parts = append(parts, m.t.authors(t.AuthorN))
	}
	if t.Subject != "" {
		parts = append(parts, t.Subject)
	}
	return strings.Join(parts, " · ")
}

// stageText names the task's stage. Waiting for a platform also says until when.
func (m *model) stageText(t Task) string {
	if t.Stage == "waiting" && !t.Resume.IsZero() {
		return m.t.waiting(t.Platform, t.Resume.Format("15:04"))
	}
	return m.t.stage(t.Stage)
}

// pace is where a running task stood when the terminal first saw it, to tell how long it still needs.
type pace struct {
	at   time.Time
	done int64
}

// trackPace notes the first sighting of every running task and forgets the tasks that have ended.
func (m *model) trackPace() {
	if m.paces == nil {
		m.paces = map[string]pace{}
	}
	seen := map[string]bool{}
	for _, t := range m.snap.Tasks {
		if t.State != Active || t.Total <= 0 {
			continue
		}
		seen[t.ID] = true
		if _, ok := m.paces[t.ID]; !ok {
			m.paces[t.ID] = pace{at: m.now, done: t.Done}
		}
	}
	for id := range m.paces {
		if !seen[id] {
			delete(m.paces, id)
		}
	}
}

// timeLeft estimates how long a running task still needs, from its pace since the terminal first saw it.
func (m *model) timeLeft(t Task) (string, bool) {
	p, ok := m.paces[t.ID]
	el := m.now.Sub(p.at)
	if !ok || t.Total <= 0 || t.Done <= p.done || el < 5*time.Second {
		return "", false
	}
	rate := float64(t.Done-p.done) / el.Seconds()
	left := time.Duration(float64(t.Total-t.Done)/rate) * time.Second
	return m.t.left(left), true
}

// drawTasks is the tasks page: every task, with what it is about and when it ran under each.
func (m *model) drawTasks(c *canvas, bottom int) {
	running, queued := m.counts()
	y := m.drawPageBand(c, m.t.pageTitles[pageTasks], m.t.taskCounts(running, queued)) + 1
	if len(m.snap.Tasks) == 0 {
		c.text(margin, y, m.t.noTasks, ink(m.th.ink3))
		return
	}
	cols := m.taskColumns()
	var rows []func(y int)
	section := func(title string) {
		rows = append(rows, func(y int) {
			x := c.text(margin, y, title, ink(m.th.ink3))
			m.stitch(c, x+1, y, m.right()-x-1)
		})
	}
	groups := []struct {
		title string
		has   func(TaskState) bool
	}{
		{m.t.running, func(s TaskState) bool { return s == Active }},
		{m.t.waitingTasks, func(s TaskState) bool { return s == Queued }},
		{m.t.finished, func(s TaskState) bool { return s >= Done }},
	}
	for _, g := range groups {
		first := true
		for _, t := range m.snap.Tasks {
			if !g.has(t.State) {
				continue
			}
			if first {
				if len(rows) > 0 {
					rows = append(rows, func(int) {})
				}
				section(g.title)
				first = false
			}
			rows = append(rows, func(y int) { m.drawTaskRow(c, y, t, cols) })
			if detail := m.taskDetail(t); detail != "" {
				rows = append(rows, func(y int) { c.fit(cols.name, y, cols.end-cols.name, detail, ink(m.th.ink3)) })
			}
		}
	}
	room := bottom - 1 - y
	m.taskTop = max(0, min(m.taskTop, len(rows)-room))
	for i := m.taskTop; i < len(rows) && i-m.taskTop < room; i++ {
		rows[i](y + i - m.taskTop)
	}
	m.scrollMarks(c, y, room, m.taskTop, len(rows))
}

// taskDetail is the second line of a task on the tasks page: all its authors, and when it ran.
func (m *model) taskDetail(t Task) string {
	var parts []string
	if len(t.Authors) > 1 {
		names := strings.Join(t.Authors, m.t.listSep)
		if t.AuthorN > len(t.Authors) {
			names = m.t.andMore(names, len(t.Authors), t.AuthorN)
		}
		parts = append(parts, names)
	}
	switch {
	case t.State == Active && !t.Started.IsZero():
		parts = append(parts, m.t.startedAt(t.Started.Format("15:04"), m.now.Sub(t.Started)))
	case t.State >= Done && !t.Started.IsZero() && !t.Finished.IsZero():
		parts = append(parts, m.t.ranFrom(t.Started.Format("15:04"), t.Finished.Sub(t.Started)))
	}
	return strings.Join(parts, " · ")
}

// scrollMarks shows, at the right edge of a scrolling list, that there is more above or below.
func (m *model) scrollMarks(c *canvas, y, room, top, total int) {
	if top > 0 {
		c.text(m.right(), y, "↑", ink(m.th.ink3))
	}
	if top+room < total {
		c.text(m.right(), y+room-1, "↓", ink(m.th.ink3))
	}
}
