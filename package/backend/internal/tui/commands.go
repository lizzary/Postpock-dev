package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// command is one of the terminal's slash commands. The menu lists them in this order.
type command struct {
	name string
	args []string // the choices for its argument, if it takes one
	need bool     // it cannot run without one of them
	run  func(m *model, arg string) tea.Cmd
}

var commands []command

func init() {
	// assigned here rather than in the declaration: the commands refer back to the table through run
	commands = []command{
		{name: "help", run: goTo(pageHelp)},
		{name: "home", run: goTo(pageHome)},
		{name: "log", args: []string{"debug", "info", "warn", "error"}, run: (*model).showLog},
		{name: "tasks", run: goTo(pageTasks)},
		{name: "access", run: goTo(pageAccess)},
		{name: "open", run: (*model).open},
		{name: "server", args: []string{"on", "off"}, need: true, run: (*model).server},
		{name: "mcp", args: []string{"on", "off"}, need: true, run: (*model).mcp},
		{name: "reset_pwd", run: (*model).resetPassword},
		{name: "quit", run: func(m *model, _ string) tea.Cmd { return m.quit() }},
	}
}

func findCommand(name string) *command {
	for i := range commands {
		if commands[i].name == name {
			return &commands[i]
		}
	}
	return nil
}

func goTo(p page) func(*model, string) tea.Cmd {
	return func(m *model, _ string) tea.Cmd {
		m.page = p
		m.taskTop, m.helpTop = 0, 0
		return nil
	}
}

// run carries out a line typed on the command line. The slash may be left out.
func (m *model) run(line string) tea.Cmd {
	name, arg, _ := strings.Cut(strings.TrimPrefix(line, "/"), " ")
	arg = strings.ToLower(strings.TrimSpace(arg))
	c := findCommand(strings.ToLower(name))
	if c == nil {
		m.say(note{text: m.t.unknown(line), kind: noteError})
		return nil
	}
	if arg != "" && len(c.args) > 0 && !contains(c.args, arg) || arg == "" && c.need || arg != "" && len(c.args) == 0 {
		m.say(note{text: m.t.usage(c.name, c.args), kind: noteError})
		return nil
	}
	return c.run(m, arg)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func (m *model) showLog(arg string) tea.Cmd {
	if arg != "" {
		m.logv.level = levelNamed(arg)
		m.logv.back, m.logv.unseen = 0, 0
	}
	m.page = pageLog
	return nil
}

// act runs an operation of the app away from the update loop and reports how it went. f must not touch the model.
func (m *model) act(f func() error, done string) tea.Cmd {
	t := m.t
	return func() tea.Msg {
		if err := f(); err != nil {
			return resultMsg{text: t.failed(err.Error()), kind: noteError}
		}
		return resultMsg{text: done, kind: noteOK}
	}
}

func (m *model) open(string) tea.Cmd {
	if m.snap.Service.URL == "" {
		m.say(note{text: m.t.notYet, kind: noteInfo})
		return nil
	}
	return m.act(m.app.OpenBrowser, m.t.opened)
}

func (m *model) server(arg string) tea.Cmd {
	on := arg == "on"
	a := m.snap.Access
	if on == a.ServerSaved {
		m.say(note{text: m.t.serverAlready[b2i(on)], kind: noteInfo})
		return nil
	}
	done := m.t.serverSaved[b2i(on)]
	if on == a.ServerOn {
		done = m.t.serverKept[b2i(on)] // turned back before a restart: nothing changes
	}
	app := m.app
	return m.act(func() error { return app.SetServerMode(on) }, done)
}

func (m *model) mcp(arg string) tea.Cmd {
	on := arg == "on"
	if on == m.snap.Access.MCP {
		m.say(note{text: m.t.mcpAlready[b2i(on)], kind: noteInfo})
		return nil
	}
	app := m.app
	return m.act(func() error { return app.SetMCP(on) }, m.t.mcpDone[b2i(on)])
}

func (m *model) resetPassword(string) tea.Cmd {
	if !m.snap.Access.Password {
		m.say(note{text: m.t.noPassword, kind: noteInfo})
		return nil
	}
	m.ask = &question{text: m.t.askReset, yes: func(m *model) tea.Cmd {
		return m.act(m.app.ResetPassword, m.t.resetDone)
	}}
	return nil
}

// quit stops PostPock: at once when nothing is running, after a question when tasks would be cut short. Asked again
// while stopping, it stops without waiting.
func (m *model) quit() tea.Cmd {
	if m.asked || m.snap.Service.Phase == Stopping {
		m.app.Quit()
		return nil
	}
	if running, queued := m.counts(); running+queued > 0 {
		m.ask = &question{text: m.t.askQuitTasks(running + queued), yes: (*model).stop, quit: true}
		return nil
	}
	return m.stop()
}

// interrupt is Ctrl+C. It asks first, because it is pressed by accident more often than /quit is typed and a server
// that stops cannot be started again from here; pressed a second time, it answers the question. While stopping, it
// stops at once.
func (m *model) interrupt() tea.Cmd {
	if m.asked || m.snap.Service.Phase == Stopping {
		m.app.Quit()
		return nil
	}
	text := m.t.askQuit
	if running, queued := m.counts(); running+queued > 0 {
		text = m.t.askQuitTasks(running + queued)
	}
	m.ask = &question{text: text, yes: (*model).stop, quit: true}
	return nil
}

func (m *model) stop() tea.Cmd {
	m.asked = true
	m.page = pageHome
	m.app.Quit()
	return nil
}
