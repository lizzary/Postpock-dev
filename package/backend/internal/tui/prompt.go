package tui

import (
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

// The command line sits at the bottom of every page, under a stitched hem. Typing "/" opens a menu of commands above
// it that narrows as more is typed; Tab completes, Enter runs. Questions that need an answer take its place, and the
// outcome of a command is stitched into the hem for a few seconds.

// cmdline is what has been typed and where the cursor is.
type cmdline struct {
	runes   []rune
	pos     int
	history []string
	hist    int    // the entry being shown while going through the history; len(history) when not
	draft   string // what was typed before going into the history
	pick    int    // the chosen row of the menu
}

func (l *cmdline) value() string { return string(l.runes) }
func (l *cmdline) empty() bool   { return len(l.runes) == 0 }

func (l *cmdline) set(s string) {
	l.runes = []rune(s)
	l.pos = len(l.runes)
	l.pick = 0
}

// insert types s at the cursor. Line breaks in pasted text become spaces: a command is one line.
func (l *cmdline) insert(s string) {
	var rs []rune
	for _, r := range s {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			rs = append(rs, ' ')
		case unicode.IsPrint(r):
			rs = append(rs, r)
		}
	}
	l.runes = append(l.runes[:l.pos], append(rs, l.runes[l.pos:]...)...)
	l.pos += len(rs)
	l.pick = 0
	l.hist = len(l.history)
}

// edit applies an editing key and reports whether it was one.
func (l *cmdline) edit(key string) bool {
	switch key {
	case "left", "ctrl+b":
		l.pos = max(0, l.pos-1)
	case "right", "ctrl+f":
		l.pos = min(len(l.runes), l.pos+1)
	case "home", "ctrl+a":
		l.pos = 0
	case "end", "ctrl+e":
		l.pos = len(l.runes)
	case "backspace", "ctrl+h":
		if l.pos > 0 {
			l.runes = append(l.runes[:l.pos-1], l.runes[l.pos:]...)
			l.pos--
		}
	case "delete", "ctrl+d":
		if l.pos < len(l.runes) {
			l.runes = append(l.runes[:l.pos], l.runes[l.pos+1:]...)
		}
	case "ctrl+u":
		l.runes, l.pos = l.runes[l.pos:], 0
	case "ctrl+k":
		l.runes = l.runes[:l.pos]
	case "ctrl+w", "ctrl+backspace", "alt+backspace":
		i := l.pos
		for i > 0 && l.runes[i-1] == ' ' {
			i--
		}
		for i > 0 && l.runes[i-1] != ' ' {
			i--
		}
		l.runes, l.pos = append(l.runes[:i], l.runes[l.pos:]...), i
	default:
		return false
	}
	l.pick = 0
	return true
}

// recall steps through the commands run before: -1 goes back, +1 forward.
func (l *cmdline) recall(d int) {
	if len(l.history) == 0 {
		return
	}
	if l.hist == len(l.history) {
		l.draft = l.value()
	}
	l.hist = max(0, min(len(l.history), l.hist+d))
	if l.hist == len(l.history) {
		l.set(l.draft)
	} else {
		l.set(l.history[l.hist])
	}
}

// remember keeps a command that was run, once, as the newest of the history.
func (l *cmdline) remember(s string) {
	if n := len(l.history); n == 0 || l.history[n-1] != s {
		l.history = append(l.history, s)
		if len(l.history) > 100 {
			l.history = l.history[1:]
		}
	}
	l.hist = len(l.history)
}

// key handles a key press: a question waiting takes it first, then the command line, then the page.
func (m *model) key(k tea.KeyPressMsg) tea.Cmd {
	if m.ask != nil {
		return m.answer(k.String())
	}
	key := k.String()
	menu := m.suggestions()
	switch key {
	case "ctrl+c":
		return m.interrupt()
	case "enter":
		if len(menu) > 0 && !m.complete(menu) {
			m.line.set(menu[min(m.line.pick, len(menu)-1)].fill)
		}
		if name, arg, _ := strings.Cut(strings.TrimSpace(m.line.value()), " "); arg == "" && strings.HasPrefix(name, "/") {
			if c := findCommand(name[1:]); c != nil && c.need {
				m.line.set(name + " ")
				return nil // the command cannot run without its argument: the menu now offers the choices
			}
		}
		return m.enter()
	case "tab":
		if len(menu) > 0 {
			m.line.set(menu[min(m.line.pick, len(menu)-1)].fill)
		}
		return nil
	case "esc":
		switch {
		case !m.line.empty():
			m.line.set("")
		case m.page != pageHome:
			m.page = pageHome
		}
		return nil
	case "up", "down":
		d := 1
		if key == "up" {
			d = -1
		}
		switch {
		case len(menu) > 0:
			m.line.pick = (m.line.pick + d + len(menu)) % len(menu)
		case m.line.empty() && m.scroll(key):
		default:
			m.line.recall(d)
		}
		return nil
	case "pgup", "pgdown", "home", "end":
		if m.line.empty() && m.scroll(key) {
			return nil
		}
	}
	if m.line.edit(key) {
		return nil
	}
	if k.Text != "" {
		m.line.insert(k.Text)
	}
	return nil
}

// complete reports whether the line already holds the chosen suggestion, so Enter runs what was typed.
func (m *model) complete(menu []suggestion) bool {
	return strings.TrimSpace(m.line.value()) == strings.TrimSpace(menu[min(m.line.pick, len(menu)-1)].fill)
}

// enter runs the line.
func (m *model) enter() tea.Cmd {
	s := strings.TrimSpace(m.line.value())
	m.line.set("")
	if s == "" {
		return nil
	}
	m.line.remember(s)
	return m.run(s)
}

// question is something the user must answer before a command goes ahead.
type question struct {
	text string
	yes  func(m *model) tea.Cmd
	quit bool // a question about quitting: Ctrl+C pressed again answers it with yes
}

func (m *model) answer(key string) tea.Cmd {
	q := m.ask
	switch {
	case key == "enter" || key == "y" || key == "Y" || key == "ctrl+c" && q.quit:
		m.ask = nil
		return q.yes(m)
	case key == "esc" || key == "n" || key == "N" || key == "ctrl+c":
		m.ask = nil
	}
	return nil
}

// note is the outcome of a command, shown in the hem for a while.
type note struct {
	text  string
	kind  noteKind
	until time.Time
}

type noteKind int

const (
	noteOK noteKind = iota
	noteInfo
	noteError
)

// suggestion is a row of the command menu.
type suggestion struct {
	fill string // the line that Tab or Enter makes of it
	name string // the command or the argument, as the menu shows it
	args string // what the command takes, such as "on | off"
	desc string
}

// suggestions are the menu's rows for what has been typed so far: commands while the name is being typed, then the
// command's choices once a space follows it.
func (m *model) suggestions() []suggestion {
	v := strings.TrimLeft(m.line.value(), " ")
	if !strings.HasPrefix(v, "/") || m.line.hist != len(m.line.history) {
		return nil
	}
	name, rest, spaced := strings.Cut(v[1:], " ")
	var out []suggestion
	if !spaced {
		// names that start with what was typed come first, then those that contain it
		for pass := 0; pass < 2; pass++ {
			for _, c := range commands {
				starts := strings.HasPrefix(c.name, name)
				if (pass == 0) != starts || (pass == 1 && !strings.Contains(c.name, name)) {
					continue
				}
				fill := "/" + c.name
				if len(c.args) > 0 {
					fill += " "
				}
				out = append(out, suggestion{fill: fill, name: "/" + c.name, args: m.t.argsText(c), desc: m.t.commandDesc[c.name]})
			}
		}
		return out
	}
	c := findCommand(name)
	if c == nil || strings.Contains(strings.TrimSpace(rest), " ") {
		return nil
	}
	typed := strings.TrimSpace(rest)
	for _, a := range c.args {
		if strings.HasPrefix(a, typed) {
			out = append(out, suggestion{fill: "/" + c.name + " " + a, name: a, desc: m.t.argDesc[c.name+" "+a]})
		}
	}
	if len(out) == 1 && out[0].name == typed {
		return nil // nothing left to choose
	}
	return out
}

// drawCommandLine draws the hem, the command line and, while one is being typed, the menu of commands.
func (m *model) drawCommandLine(c *canvas) {
	th := m.th
	hem, y := m.h-2, m.h-1
	if hem < 0 {
		return
	}
	rule := th.rule
	if m.ask != nil {
		rule = th.warn
	}
	c.repeat(0, hem, m.w, m.g.stitch, ink(rule))
	if n := m.note; n.text != "" && m.now.Before(n.until) {
		glyph, co := m.g.done, th.ok
		switch n.kind {
		case noteInfo:
			glyph, co = "·", th.ink2
		case noteError:
			glyph, co = "×", th.danger
		}
		text := cut(n.text, m.w-2*margin-6)
		x := m.w - margin - width(text) - 4
		c.text(x, hem, " "+glyph+" ", ink(co))
		c.text(x+3, hem, text+" ", ink(co))
	}

	if m.ask != nil {
		x := c.text(margin, y, "?", ink(th.warn).bold())
		x = c.textTo(x+2, y, m.w-margin, m.ask.text, ink(th.ink))
		hint := m.t.yesNo
		if x+3+width(hint) <= m.w-margin {
			c.right(m.w-margin, y, hint, ink(th.ink3))
		}
		return
	}

	x := c.text(margin, y, "›", ink(th.gold).bold())
	x += 2
	if m.line.empty() {
		c.textTo(x, y, m.w-margin, m.t.placeholder, ink(th.ink4))
		if hint := m.hint(); hint != "" && x+width(m.t.placeholder)+4+width(hint) <= m.w-margin {
			c.right(m.w-margin, y, hint, ink(th.ink4))
		}
	} else {
		v := m.line.value()
		name, _, _ := strings.Cut(v, " ")
		known := strings.HasPrefix(name, "/") && findCommand(name[1:]) != nil
		end := m.w - margin
		if known {
			nx := c.textTo(x, y, end, name, ink(th.gold))
			c.textTo(nx, y, end, v[len(name):], ink(th.ink))
		} else {
			c.textTo(x, y, end, v, ink(th.ink))
		}
		menu := m.suggestions()
		if len(menu) > 0 && m.line.pos == len(m.line.runes) {
			if fill := menu[min(m.line.pick, len(menu)-1)].fill; strings.HasPrefix(fill, v) {
				c.textTo(x+width(v), y, end, strings.TrimRight(fill[len(v):], " "), ink(th.ink4))
			}
		}
		m.drawMenu(c, menu, hem)
	}
}

// hint is the quiet reminder at the right of an empty command line: what the page's keys do.
func (m *model) hint() string {
	switch m.page {
	case pageLog:
		return m.t.keysLog
	case pageTasks, pageHelp:
		return m.t.keysScroll
	case pageAccess:
		if len(m.snap.Access.Addresses) > 1 && m.phoneCode() != nil {
			return m.t.keysAccess
		}
	}
	return m.t.keysHome
}

// drawMenu draws the command menu over the page, rising from the hem.
func (m *model) drawMenu(c *canvas, menu []suggestion, hem int) {
	if len(menu) == 0 {
		return
	}
	th := m.th
	n := min(len(menu), max(1, hem-2), 10)
	pick := min(m.line.pick, len(menu)-1)
	first := max(0, min(pick-n+1, len(menu)-n))
	nameW, argsW, descW := 0, 0, 0
	for _, s := range menu {
		nameW = max(nameW, width(s.name))
		argsW = max(argsW, width(s.args))
		descW = max(descW, width(s.desc))
	}
	w := min(m.w-2*margin, max(48, nameW+argsW+descW+8))
	sheet := th.bg.mix(fromColor(th.ink), 0.07).rgba()
	chosen := th.bg.mix(fromColor(th.gold), 0.2).rgba()
	top := hem - n - 1
	c.fill(margin-1, top, w+2, n+1, sheet)
	for i := 0; i < n; i++ {
		s := menu[first+i]
		y := top + 1 + i
		bg := sheet
		nameInk := th.ink
		if first+i == pick {
			bg, nameInk = chosen, th.gold
			c.fill(margin-1, y, w+2, 1, bg)
		}
		x := c.text(margin+1, y, pad(s.name, nameW), ink(nameInk).on(bg).bold())
		if argsW > 0 {
			x = c.text(x+2, y, pad(s.args, argsW), ink(th.ink3).on(bg))
		}
		c.fit(x+3, y, margin+w-x-3, s.desc, ink(th.ink2).on(bg))
	}
}

// cursor is where the terminal's cursor goes: in the command line, unless a question is waiting.
func (m *model) cursor() (int, int, bool) {
	if m.ask != nil || m.h < 2 {
		return 0, 0, false
	}
	return margin + 2 + width(string(m.line.runes[:m.line.pos])), m.h - 1, true
}
