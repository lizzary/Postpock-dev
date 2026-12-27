package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"postpock"
	"postpock/internal/tui"
)

// app is a made-up server: its state moves on by itself, as a real one would, and the terminal's commands change it.
type app struct {
	mu      sync.Mutex
	snap    tui.Snapshot
	log     []tui.LogEntry
	seq     uint64
	changed chan struct{}
	stop    context.CancelFunc
	rnd     *rand.Rand
	quits   int
}

func newApp(scene, lang string, stop context.CancelFunc) *app {
	a := &app{changed: make(chan struct{}, 1), stop: stop, rnd: rand.New(rand.NewPCG(7, 11))}
	now := time.Now()
	a.snap = tui.Snapshot{
		Language: lang,
		Service: tui.Service{
			Version: postpock.Version(), Phase: tui.Running, Started: now.Add(-2*time.Hour - 14*time.Minute),
			URL: "http://127.0.0.1:6180", Port: 6180,
		},
		Access: tui.Access{
			ServerSaved: true, ServerOn: true, Password: true, MCP: true, MCPURL: "http://127.0.0.1:6180/mcp",
			Addresses: []tui.Address{
				{Name: "Wi-Fi", Wireless: true, URL: "http://192.168.1.20:6180"},
				{Name: "Ethernet", URL: "http://10.0.0.5:6180"},
			},
		},
		Library: tui.Library{Path: `D:\PostPock\data`, Authors: 128, Posts: 2431, Files: 18204, Size: 657_543_168_000},
		Web:     tui.Web{Served: true},
		Platforms: []tui.Platform{
			{Name: "Fanbox", State: tui.Connected},
			{Name: "X", State: tui.Expired},
		},
		Runtime: tui.Runtime{
			Engine: "1.26.0",
			Models: []tui.Model{{Name: "Qwen3-Embedding-0.6B", Kind: tui.TextModel, Device: "CPU", LastUsed: now.Add(-3 * time.Minute)}},
		},
	}
	if lang == "zh-CN" {
		a.snap.Access.Addresses[1].Name = "以太网"
	}
	a.snap.Tasks = sampleTasks(now)
	switch scene {
	case "start":
		a.snap.Service.Phase, a.snap.Service.Step, a.snap.Service.URL = tui.Starting, tui.StepLibrary, ""
		a.snap.Service.Started = now
		a.snap.Tasks = nil
		a.snap.Runtime.Models = nil
	case "quiet":
		a.snap.Access = tui.Access{MCPURL: "http://127.0.0.1:6180/mcp"}
		a.snap.Tasks = nil
		a.snap.Runtime.Models = nil
		a.snap.Platforms[1].State = tui.NotConnected
	case "trouble":
		a.snap.Service.Port, a.snap.Service.Wanted, a.snap.Service.URL = 6181, 6180, "http://127.0.0.1:6181"
		a.snap.Library = tui.Library{Path: `\\nas\share\PostPock`, Problem: &tui.Problem{Kind: tui.ProblemNetwork}}
		a.snap.Web = tui.Web{Reason: tui.WebMissing}
		a.snap.Access.Password = false
		a.snap.Runtime = tui.Runtime{}
		a.snap.Tasks = nil
	case "busy":
		a.snap.Runtime.GPU = []string{"NVIDIA GeForce RTX 4070"}
		a.snap.Runtime.Models = append(a.snap.Runtime.Models, tui.Model{Name: "SigLIP 2 Base/16-224", Kind: tui.ImageModel, Device: "NVIDIA GeForce RTX 4070", LastUsed: now})
		a.snap.Runtime.Models[0].LastUsed = now
		a.snap.Platforms = append(a.snap.Platforms, tui.Platform{Name: "Fantia"}, tui.Platform{Name: "Patreon", State: tui.Connected})
		a.snap.Tasks = append(a.snap.Tasks, moreTasks(now)...)
	}
	for i := 0; i < 60; i++ {
		a.logLine(now.Add(time.Duration(i-60)*47*time.Second), true)
	}
	return a
}

// Snapshot hands out a copy: the terminal keeps it while the made-up state moves on, so the lists that change in place
// must not be shared.
func (a *app) Snapshot() tui.Snapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.snap
	s.Tasks = slices.Clone(s.Tasks)
	s.Runtime.Models = slices.Clone(s.Runtime.Models)
	return s
}

func (a *app) LogAfter(seq uint64) []tui.LogEntry {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i, e := range a.log {
		if e.Seq > seq {
			return append([]tui.LogEntry(nil), a.log[i:]...)
		}
	}
	return nil
}

func (a *app) Changed() <-chan struct{} { return a.changed }

func (a *app) signal() {
	select {
	case a.changed <- struct{}{}:
	default:
	}
}

// change runs f on the state under the lock and tells the terminal.
func (a *app) change(f func(s *tui.Snapshot)) {
	a.mu.Lock()
	f(&a.snap)
	a.mu.Unlock()
	a.signal()
}

func (a *app) OpenBrowser() error {
	a.info("host", "Opened the browser", "url", a.Snapshot().Service.URL)
	return nil
}

func (a *app) SetServerMode(on bool) error {
	a.change(func(s *tui.Snapshot) { s.Access.ServerSaved = on })
	a.info("access", "Saved server mode", "on", fmt.Sprint(on))
	return nil
}

func (a *app) SetMCP(on bool) error {
	a.change(func(s *tui.Snapshot) { s.Access.MCP = on })
	a.info("mcp", "MCP service switched", "on", fmt.Sprint(on))
	return nil
}

func (a *app) ResetPassword() error {
	if !a.Snapshot().Access.Password {
		return errors.New("no password is set")
	}
	a.change(func(s *tui.Snapshot) { s.Access.Password = false })
	a.add(slog.LevelWarn, "access", "Password login turned off from the terminal; all web sessions ended", nil)
	return nil
}

// Quit goes through the steps of a shutdown, a little slower than a real one so they can be seen. A second call
// stops at once.
func (a *app) Quit() {
	a.mu.Lock()
	a.quits++
	first := a.quits == 1
	a.mu.Unlock()
	if !first {
		a.stop()
		return
	}
	go func() {
		for step := tui.StepRequests; step <= tui.StepClose; step++ {
			a.change(func(s *tui.Snapshot) {
				s.Service.Phase, s.Service.Step = tui.Stopping, step
				if step == tui.StepTasks {
					for i := range s.Tasks {
						if s.Tasks[i].State <= tui.Active {
							s.Tasks[i].State, s.Tasks[i].Finished = tui.Canceled, time.Now()
						}
					}
				}
			})
			time.Sleep(1200 * time.Millisecond)
		}
		a.stop()
	}()
}

func (a *app) info(module, msg string, kv ...string) { a.add(slog.LevelInfo, module, msg, kv) }

func (a *app) add(level slog.Level, module, msg string, kv []string) {
	a.mu.Lock()
	a.seq++
	e := tui.LogEntry{Seq: a.seq, Time: time.Now(), Level: level, Module: module, Message: msg}
	for i := 0; i+1 < len(kv); i += 2 {
		e.Attrs = append(e.Attrs, tui.Attr{Key: kv[i], Value: kv[i+1]})
	}
	a.log = append(a.log, e)
	if len(a.log) > 2000 {
		a.log = a.log[len(a.log)-2000:]
	}
	a.mu.Unlock()
	a.signal()
}

// live moves the made-up state on: it starts up when the scene starts there, tasks make progress and finish, and the
// log keeps growing.
func (a *app) live(ctx context.Context) {
	if a.Snapshot().Service.Phase == tui.Starting {
		for _, step := range []tui.Step{tui.StepModules, tui.StepListen} {
			if !sleep(ctx, 1500*time.Millisecond) {
				return
			}
			a.change(func(s *tui.Snapshot) { s.Service.Step = step })
		}
		if !sleep(ctx, 1200*time.Millisecond) {
			return
		}
		a.change(func(s *tui.Snapshot) {
			s.Service.Phase, s.Service.URL = tui.Running, "http://127.0.0.1:6180"
			s.Service.Started = time.Now()
		})
		a.info("server", "Listening", "addr", "127.0.0.1:6180")
	}
	tick := time.NewTicker(400 * time.Millisecond)
	defer tick.Stop()
	for n := 0; ; n++ {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			if a.Snapshot().Service.Phase != tui.Running {
				continue
			}
			a.change(func(s *tui.Snapshot) { a.advance(s, now) })
			if n%4 == 0 {
				a.logLine(now, false)
			}
		}
	}
}

func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
