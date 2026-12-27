package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// page is a screen of the terminal. The home page shows the state at a glance; the others are reached by command.
type page int

const (
	pageHome page = iota
	pageLog
	pageTasks
	pageAccess
	pageHelp
)

// model is the whole terminal: the latest state, the page on screen, the command line, and the clock of the sky.
type model struct {
	app  App
	snap Snapshot
	t    *text
	th   theme
	g    glyphs
	w, h int

	opened time.Time // when the terminal opened: the sky's clock starts here
	now    time.Time

	page  page
	line  cmdline
	ask   *question // a question waiting on the command line
	note  note      // the latest outcome of a command
	asked bool      // the user has asked to quit once

	entries []LogEntry // the kept log, oldest first
	logSeq  uint64
	logv    logView
	taskTop int // the first row shown on the tasks page
	helpTop int
	address int // the network address chosen on the access page
	paces   map[string]pace

	moon     moon
	skies    map[[3]int]*sky // painted skies by width, height and the column where their strokes may brighten
	screen   *canvas
	focused  bool
	frameDue bool
}

type (
	changedMsg struct{}
	tickMsg    time.Time
	frameMsg   time.Time
	resultMsg  note
)

func newModel(app App) *model {
	now := time.Now()
	m := &model{app: app, opened: now, now: now, w: 100, h: 30, th: newTheme(nil), g: glyphsHere(), focused: true, skies: map[[3]int]*sky{}}
	m.logv.level = levelInfo
	m.moon = newMoon(app.Snapshot().Service, now) // where it already is: it only moves for changes seen later
	m.refresh()
	return m
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(tea.RequestBackgroundColor, tick(), m.frame())
}

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// frame asks for the next frame while the window has the focus: the stars twinkle, the moon moves, and spinners turn,
// which takes frames at their own pace. Without the focus the picture holds still and only the second's tick updates
// it.
func (m *model) frame() tea.Cmd {
	if m.frameDue || !m.focused {
		return nil
	}
	m.frameDue = true
	every := time.Second / 8
	if m.spinning() {
		every = spinnerFrame
	}
	return tea.Tick(every, func(t time.Time) tea.Msg { return frameMsg(t) })
}

// spinning reports whether a spinner is on screen: while PostPock starts or stops, or while a task runs.
func (m *model) spinning() bool {
	running, _ := m.counts()
	return m.snap.Service.Phase != Running || running > 0
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		clear(m.skies)
		return m, nil
	case tea.BackgroundColorMsg:
		m.th = newTheme(msg.Color)
		return m, nil
	case tea.FocusMsg:
		m.focused = true
		return m, m.frame()
	case tea.BlurMsg:
		m.focused = false
		return m, nil
	case changedMsg:
		m.now = time.Now()
		m.refresh()
		return m, nil
	case tickMsg:
		m.now = time.Time(msg)
		m.refresh()
		return m, tick()
	case frameMsg:
		m.now = time.Time(msg)
		m.frameDue = false
		return m, m.frame()
	case resultMsg:
		m.say(note(msg))
		return m, nil
	case tea.PasteMsg:
		if m.ask == nil {
			m.line.insert(msg.Content)
		}
		return m, nil
	case tea.KeyPressMsg:
		m.now = time.Now()
		return m, m.key(msg)
	}
	return m, nil
}

// refresh takes a new snapshot and the log entries that came with it.
func (m *model) refresh() {
	m.snap = m.app.Snapshot()
	m.t = textFor(m.snap.Language)
	m.moon.follow(m.snap.Service, m.now)
	if fresh := m.app.LogAfter(m.logSeq); len(fresh) > 0 {
		m.logSeq = fresh[len(fresh)-1].Seq
		m.logv.arrived(m, fresh)
		m.entries = append(m.entries, fresh...)
		if over := len(m.entries) - logKept; over > 0 {
			m.entries = append(m.entries[:0:0], m.entries[over:]...)
		}
	}
	if m.snap.Service.Phase == Stopping {
		m.page = pageHome // the steps of the shutdown are shown there
	}
	m.address = max(0, min(m.address, len(m.snap.Access.Addresses)-1))
	m.trackPace()
}

// right is the column where the content of a page ends. On very wide terminals lines stop at a comfortable length;
// the sky and the hem still run across the whole width.
func (m *model) right() int { return min(m.w, 150) - margin }

// logKept is how many log entries the app keeps, and so the terminal too.
const logKept = 2000

func (m *model) View() tea.View {
	m.screen = m.screen.reset(m.w, m.h)
	c := m.screen
	bottom := m.h - 2 // the stitched hem and the command line take the last two rows
	switch m.page {
	case pageHome:
		m.drawHome(c, bottom)
	case pageLog:
		m.drawLog(c, bottom)
	case pageTasks:
		m.drawTasks(c, bottom)
	case pageAccess:
		m.drawAccess(c, bottom)
	case pageHelp:
		m.drawHelp(c, bottom)
	}
	m.drawCommandLine(c)

	v := tea.NewView(c.render())
	v.AltScreen = true
	v.ReportFocus = true
	v.WindowTitle = m.title()
	v.ProgressBar = m.progress()
	if x, y, ok := m.cursor(); ok {
		cur := tea.NewCursor(x, y)
		cur.Shape = tea.CursorBar
		cur.Blink = false
		cur.Color = m.th.gold
		v.Cursor = cur
	}
	return v
}

// title is the window's title: where PostPock can be opened, or what it is doing.
func (m *model) title() string {
	s := m.snap.Service
	switch {
	case s.Phase == Starting:
		return "PostPock · " + m.t.phases[Starting]
	case s.Phase == Stopping:
		return "PostPock · " + m.t.phases[Stopping]
	case s.URL != "":
		return "PostPock · " + hostPort(s.URL)
	}
	return "PostPock"
}

// hostPort is the host and port of an address, which is what the title has room for.
func hostPort(url string) string {
	_, rest, ok := strings.Cut(url, "://")
	if !ok {
		return url
	}
	host, _, _ := strings.Cut(rest, "/")
	return host
}

// progress is the running tasks' progress on the terminal's tab and the taskbar button.
func (m *model) progress() *tea.ProgressBar {
	if m.snap.Service.Phase != Running {
		return tea.NewProgressBar(tea.ProgressBarIndeterminate, 0)
	}
	var sum float64
	n, known := 0, 0
	for _, t := range m.snap.Tasks {
		if t.State != Active {
			continue
		}
		n++
		if t.Total > 0 {
			sum += float64(t.Done) / float64(t.Total)
			known++
		}
	}
	switch {
	case n == 0:
		return nil
	case known == 0:
		return tea.NewProgressBar(tea.ProgressBarIndeterminate, 0)
	}
	return tea.NewProgressBar(tea.ProgressBarDefault, int(sum/float64(known)*100))
}

func (m *model) say(n note) {
	n.until = m.now.Add(5 * time.Second)
	m.note = n
}

// counts are the tasks that are running and waiting.
func (m *model) counts() (running, queued int) {
	for _, t := range m.snap.Tasks {
		switch t.State {
		case Active:
			running++
		case Queued:
			queued++
		}
	}
	return running, queued
}
