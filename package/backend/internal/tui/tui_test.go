package tui

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// fakeApp is an app with fixed state that records the commands it is given.
type fakeApp struct {
	snap  Snapshot
	log   []LogEntry
	calls []string
}

func (a *fakeApp) Snapshot() Snapshot { return a.snap }
func (a *fakeApp) LogAfter(seq uint64) []LogEntry {
	for i, e := range a.log {
		if e.Seq > seq {
			return a.log[i:]
		}
	}
	return nil
}
func (a *fakeApp) Changed() <-chan struct{} { return nil }
func (a *fakeApp) OpenBrowser() error       { a.calls = append(a.calls, "open"); return nil }
func (a *fakeApp) SetServerMode(on bool) error {
	a.calls = append(a.calls, fmt.Sprint("server ", on))
	return nil
}
func (a *fakeApp) SetMCP(on bool) error {
	a.calls = append(a.calls, fmt.Sprint("mcp ", on))
	return nil
}
func (a *fakeApp) ResetPassword() error { a.calls = append(a.calls, "reset"); return nil }
func (a *fakeApp) Quit()                { a.calls = append(a.calls, "quit") }
func (a *fakeApp) called() string       { return strings.Join(a.calls, ", ") }

func running(lang string) *fakeApp {
	now := time.Now()
	long := strings.Repeat("長い名前の作者", 6)
	a := &fakeApp{snap: Snapshot{
		Language: lang,
		Service:  Service{Version: "0.1.0", Phase: Running, Started: now.Add(-time.Hour), URL: "http://127.0.0.1:6181", Port: 6181, Wanted: 6180},
		Access: Access{ServerSaved: true, ServerOn: true, Password: true, MCP: true, MCPURL: "http://127.0.0.1:6181/mcp",
			Addresses: []Address{{Name: "Wi-Fi", Wireless: true, URL: "http://192.168.1.20:6181"}, {Name: "以太网", URL: "http://10.0.0.5:6181"}}},
		Library:   Library{Path: `D:\PostPock\` + long, Authors: 128, Posts: 2431, Files: 18204, Size: -1},
		Web:       Web{Served: true},
		Platforms: []Platform{{Name: "Fanbox", State: Connected}, {Name: "X", State: Expired}, {Name: "Fantia"}},
		Runtime:   Runtime{Engine: "1.26.0", GPU: []string{"NVIDIA GeForce RTX 4070"}, Models: []Model{{Name: "Qwen3-Embedding-0.6B", Device: "CPU", LastUsed: now}}},
	}}
	for i := 0; i < 40; i++ {
		state := TaskState(i % 5)
		a.snap.Tasks = append(a.snap.Tasks, Task{
			ID: fmt.Sprint(i), Type: []string{"sync", "index", "snapshot-create", "unknown-type", "status-check"}[i%5], State: state,
			Stage: "downloading", Platform: "Fanbox", Authors: []string{long, "白樺ノア"}, AuthorN: 30, Done: int64(i * 7), Total: int64(i * 9),
			Unit: Unit(i % 5), Queue: i, Started: now.Add(-time.Minute), Finished: now,
			Result: []Count{{Key: "saved", N: 3}, {Key: "odd", N: 1}}, Error: "someNewCode",
		})
	}
	for i := 1; i <= 300; i++ {
		a.log = append(a.log, LogEntry{Seq: uint64(i), Time: now, Level: slog.Level(i%4*4 - 4), Module: "sync",
			Message: strings.Repeat("a message that is long enough to wrap ", i%4), Attrs: []Attr{{Key: "post", Value: long}}})
	}
	return a
}

func scenes() map[string]*fakeApp {
	s := map[string]*fakeApp{"running": running("en"), "zh": running("zh-CN")}
	start := running("en")
	start.snap.Service.Phase, start.snap.Service.Step, start.snap.Service.URL = Starting, StepModules, ""
	s["starting"] = start
	stop := running("zh-CN")
	stop.snap.Service.Phase, stop.snap.Service.Step = Stopping, StepClose
	s["stopping"] = stop
	trouble := running("en")
	trouble.snap.Library = Library{Path: `\\nas\share`, Problem: &Problem{Kind: ProblemOther, Detail: strings.Repeat("the folder is gone ", 9)}}
	trouble.snap.Web = Web{Reason: WebUnreadable, Detail: "access is denied"}
	trouble.snap.Runtime = Runtime{}
	s["trouble"] = trouble
	empty := &fakeApp{}
	s["empty"] = empty
	return s
}

func newTestModel(a App, w, h int) *model {
	m := newModel(a)
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return m
}

func key(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "pgup":
		return tea.KeyPressMsg{Code: tea.KeyPgUp}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	}
	r := []rune(s)[0]
	return tea.KeyPressMsg{Code: r, Text: s}
}

// press sends keys to the model, typing a string a character at a time, and runs what the keys return.
func press(m *model, keys ...string) {
	for _, k := range keys {
		var msgs []tea.Msg
		if len([]rune(k)) > 1 && !strings.Contains("enter esc tab up down pgup ctrl+c", k) {
			for _, r := range k {
				msgs = append(msgs, key(string(r)))
			}
		} else {
			msgs = append(msgs, key(k))
		}
		for _, msg := range msgs {
			_, cmd := m.Update(msg)
			if cmd != nil {
				if res, ok := cmd().(resultMsg); ok {
					m.Update(res)
				}
			}
		}
	}
}

// checkFrame renders the model and checks that the frame fills the terminal exactly.
func checkFrame(t *testing.T, m *model, what string) {
	t.Helper()
	v := m.View()
	lines := strings.Split(v.Content, "\n")
	if len(lines) != m.h {
		t.Fatalf("%s: %d lines for a terminal %d tall", what, len(lines), m.h)
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w > m.w {
			t.Fatalf("%s: line %d is %d wide in a terminal %d wide", what, i, w, m.w)
		}
	}
	if c := v.Cursor; c != nil && (c.X < 0 || c.Y < 0 || c.X >= m.w || c.Y >= m.h) {
		t.Fatalf("%s: cursor at %d,%d", what, c.X, c.Y)
	}
}

func TestEveryPageFitsEverySize(t *testing.T) {
	sizes := [][2]int{{20, 8}, {40, 12}, {60, 15}, {72, 20}, {80, 24}, {100, 30}, {120, 30}, {160, 45}, {220, 60}}
	for name, a := range scenes() {
		for _, sz := range sizes {
			for p := pageHome; p <= pageHelp; p++ {
				m := newTestModel(a, sz[0], sz[1])
				m.page = p
				what := fmt.Sprintf("%s %dx%d page %d", name, sz[0], sz[1], p)
				checkFrame(t, m, what)
				press(m, "pgup", "up", "/")
				checkFrame(t, m, what+" with the menu")
				press(m, "esc", "esc")
			}
			m := newTestModel(a, sz[0], sz[1])
			press(m, "/reset_pwd", "enter")
			checkFrame(t, m, fmt.Sprintf("%s %dx%d asking", name, sz[0], sz[1]))
		}
	}
}

func TestCommands(t *testing.T) {
	a := running("en")
	m := newTestModel(a, 120, 30)

	press(m, "/mcp off", "enter", "/server o", "tab", "enter", "/open", "enter")
	if got := a.called(); got != "mcp false, open" {
		t.Errorf("calls = %q (server mode is already saved as on, so /server on changes nothing)", got)
	}
	press(m, "/server off", "enter")
	if !strings.HasSuffix(a.called(), "server false") {
		t.Errorf("calls = %q", a.called())
	}

	press(m, "/reset_pwd", "enter")
	if m.ask == nil {
		t.Fatal("/reset_pwd should ask first")
	}
	press(m, "esc")
	if m.ask != nil || strings.Contains(a.called(), "reset") {
		t.Fatal("Esc should cancel the reset")
	}
	press(m, "/reset_pwd", "enter", "y")
	if !strings.HasSuffix(a.called(), "reset") {
		t.Errorf("calls = %q", a.called())
	}

	press(m, "/log warn", "enter")
	if m.page != pageLog || m.logv.level != levelWarn {
		t.Errorf("page %d, level %v", m.page, m.logv.level)
	}
	press(m, "esc")
	if m.page != pageHome {
		t.Errorf("Esc on an empty line should go home, page %d", m.page)
	}

	press(m, "/nothing", "enter")
	if m.note.kind != noteError || !strings.Contains(m.note.text, "/nothing") {
		t.Errorf("note = %+v", m.note)
	}
	press(m, "/mcp", "enter")
	if got := m.line.value(); got != "/mcp " {
		t.Errorf("Enter on a command that needs an argument should offer its choices, the line is %q", got)
	}
	press(m, "esc", "/mcp x", "enter")
	if m.note.kind != noteError || !strings.Contains(m.note.text, "/mcp on") {
		t.Errorf("a wrong argument should say how to use the command, note = %+v", m.note)
	}

	press(m, "up")
	if got := m.line.value(); got != "/mcp x" {
		t.Errorf("up recalls %q", got)
	}
}

func TestQuit(t *testing.T) {
	// with tasks running, /quit asks; Ctrl+C always asks, and a second Ctrl+C answers yes
	a := running("en")
	m := newTestModel(a, 100, 30)
	press(m, "/quit", "enter")
	if m.ask == nil || len(a.calls) > 0 {
		t.Fatal("/quit with tasks running should ask first")
	}
	press(m, "n", "ctrl+c")
	if m.ask == nil {
		t.Fatal("Ctrl+C should ask")
	}
	press(m, "ctrl+c")
	if a.called() != "quit" {
		t.Fatalf("calls = %q", a.called())
	}
	// asked again while stopping, it stops at once
	a.snap.Service.Phase = Stopping
	m.refresh()
	press(m, "/quit", "enter")
	if a.called() != "quit, quit" {
		t.Errorf("calls = %q", a.called())
	}

	// with nothing running, /quit stops without a question
	idle := &fakeApp{snap: Snapshot{Service: Service{Phase: Running}}}
	m = newTestModel(idle, 100, 30)
	press(m, "/quit", "enter")
	if idle.called() != "quit" || m.ask != nil {
		t.Errorf("calls = %q", idle.called())
	}
}

func TestSuggestions(t *testing.T) {
	m := newTestModel(&fakeApp{}, 100, 30)
	names := func() string {
		var s []string
		for _, x := range m.suggestions() {
			s = append(s, x.name)
		}
		return strings.Join(s, " ")
	}
	cases := map[string]string{
		"/":          "/help /home /log /tasks /access /open /server /mcp /reset_pwd /quit",
		"/se":        "/server /reset_pwd",
		"/log ":      "debug info warn error",
		"/log w":     "warn",
		"/log warn":  "",
		"/server x":  "",
		"hello":      "",
		"/quit now":  "",
		"/mcp o":     "on off",
		"/mcp of":    "off",
		"/nothing ":  "",
		"/ACCESS":    "",
		"  /access":  "/access",
		"/reset_pwd": "/reset_pwd",
	}
	for typed, want := range cases {
		m.line.set(typed)
		if got := names(); got != want {
			t.Errorf("%q suggests %q, want %q", typed, got, want)
		}
	}
}

func BenchmarkHomeFrame(b *testing.B) {
	m := newTestModel(running("en"), 120, 30)
	for i := 0; i < b.N; i++ {
		m.now = m.now.Add(125 * time.Millisecond)
		m.View()
	}
}

// TestPlainGlyphs checks that the old Windows console host only gets characters its fonts have.
func TestPlainGlyphs(t *testing.T) {
	missing := func(r rune) bool {
		return r >= 0x2800 && r <= 0x28ff || strings.ContainsRune("▖▗▘▙▚▛▜▝▞▟┄━╸▍╶╴", r) // braille, quadrants, stitches
	}
	for name, a := range scenes() {
		for p := pageHome; p <= pageHelp; p++ {
			m := newTestModel(a, 120, 30)
			m.g, m.page = plainGlyphs, p
			press(m, "/")
			for _, r := range ansi.Strip(m.View().Content) {
				if missing(r) {
					t.Errorf("%s page %d draws %q, which the console's fonts lack", name, p, r)
					break
				}
			}
		}
	}
}

// TestTaskMarks checks the marks of Prism: six dots going round while a task runs, a green dot once it is done.
func TestTaskMarks(t *testing.T) {
	now := time.Now()
	a := &fakeApp{snap: Snapshot{Service: Service{Phase: Running}, Tasks: []Task{
		{ID: "1", Type: "sync", State: Active, Done: 3, Total: 9, Unit: Posts},
		{ID: "2", Type: "index", State: Done, Finished: now.Add(-10 * time.Second)},
		{ID: "3", Type: "export", State: Queued, Queue: 1},
	}}}
	m := newTestModel(a, 120, 30)
	m.opened = now
	m.now = now
	rows := strings.Split(ansi.Strip(m.View().Content), "\n")
	find := func(word string) string {
		for _, r := range rows {
			if strings.Contains(r, word) {
				return r
			}
		}
		t.Fatalf("no row with %q", word)
		return ""
	}
	if r := []rune(strings.TrimSpace(find("Sync")))[0]; r < 0x2800 || r > 0x28ff {
		t.Errorf("a running task should spin six dots, got %q", r)
	}
	if r := find("Index"); !strings.HasPrefix(strings.TrimSpace(r), "●") || !strings.HasSuffix(strings.TrimSpace(r), "just now") {
		t.Errorf("a finished task should show a dot and when it ended: %q", r)
	}
	if r := find("Export"); !strings.HasPrefix(strings.TrimSpace(r), "○") {
		t.Errorf("a queued task should show an open circle: %q", r)
	}
	// the spinner moves on every 80 ms, and frames come at that pace while it turns
	first := m.spinner()
	m.now = m.now.Add(spinnerFrame)
	if m.spinner() == first {
		t.Error("the spinner did not move on")
	}
	if !m.spinning() {
		t.Error("a running task should keep frames coming at the spinner's pace")
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 12, 26, 15, 30, 0, 0, time.Local)
	cases := []struct {
		at     time.Time
		en, zh string
	}{
		{now.Add(-20 * time.Second), "just now", "刚刚"},
		{now.Add(-3 * time.Minute), "3 min ago", "3 分钟前"},
		{now.Add(-2 * time.Hour), "13:30", "13:30"},
		{now.Add(-24 * time.Hour), "Dec 25 15:30", "12月25日 15:30"},
	}
	for _, c := range cases {
		if got := en.ago(c.at, now); got != c.en {
			t.Errorf("en.ago(%v) = %q, want %q", now.Sub(c.at), got, c.en)
		}
		if got := zh.ago(c.at, now); got != c.zh {
			t.Errorf("zh.ago(%v) = %q, want %q", now.Sub(c.at), got, c.zh)
		}
	}
}
