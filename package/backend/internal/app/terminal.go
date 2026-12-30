package app

import (
	"context"
	"errors"
	"maps"
	"os"
	"slices"
	"time"

	"postpock/internal/connect"
	"postpock/internal/host"
	"postpock/internal/httpapi"
	"postpock/internal/stats"
	"postpock/internal/store"
	"postpock/internal/tasks"
	"postpock/internal/tui"
	"postpock/internal/workspace"
)

func (a *App) step(step tui.Step) {
	a.mu.Lock()
	a.service.Step = step
	a.mu.Unlock()
	a.notify()
}

// The terminal's rendering loop never touches SQLite. Refresh its snapshot
// once for a burst of changes, outside the terminal lock.
func (a *App) refreshLibrary(ctx context.Context, m *databases) {
	var state tui.Library
	var paths []string
	var language string
	var platforms []tui.Platform
	services, release, err := m.Acquire(ctx)
	if errors.Is(err, workspace.ErrSwitching) {
		return
	}
	path, _, problem := m.Status()
	state.Path = path
	if err == nil {
		defer release()
		language = services.Prefs.Snapshot().Language
		home, readErr := services.Libraries().Home(ctx)
		problem = readErr
		state.Authors = home.Overview.AuthorCount
		state.Posts = home.Overview.PostCount
		state.Files = home.Overview.FileCount
		state.Size = -1
		states := map[string]tui.Connection{connect.Connected: tui.Connected, connect.Expired: tui.Expired}
		var connections []connect.Status
		for _, d := range services.All() {
			paths = append(paths, d.Path)
			connections = append(connections, d.Connections.List()...)
		}
		for _, p := range home.Platforms {
			for _, c := range connections {
				if p.ID == c.PlatformID {
					platforms = append(platforms, tui.Platform{Name: p.Name, State: states[c.State]})
				}
			}
		}
	}
	if problem != nil {
		kind := tui.ProblemOther
		switch {
		case errors.Is(problem, store.ErrInvalidDatabase):
			kind = tui.ProblemInvalidDatabase
		case errors.Is(problem, host.ErrNetwork):
			kind = tui.ProblemNetwork
		case errors.Is(problem, os.ErrPermission):
			kind = tui.ProblemAccess
		}
		state.Problem = &tui.Problem{Kind: kind, Detail: problem.Error()}
	}
	a.mu.Lock()
	if slices.Equal(a.libraryPaths, paths) && a.library.Problem == nil {
		state.Size = a.library.Size
	}
	a.library, a.libraryPaths, a.language, a.platforms = state, paths, language, platforms
	a.mu.Unlock()
	a.notify()
}

// A large directory walk must not block the HTTP listener, a database
// switch or the rendering loop. Only publish a result for its original path.
func (a *App) measureSize(ctx context.Context, changes <-chan struct{}) {
	for {
		a.mu.RLock()
		paths, problem := a.libraryPaths, a.library.Problem
		a.mu.RUnlock()
		if problem == nil && len(paths) > 0 {
			var n int64
			var err error
			for _, path := range paths {
				var size int64
				size, err = stats.DirectorySize(ctx, path)
				if err != nil {
					break
				}
				n += size
			}
			if err == nil {
				a.mu.Lock()
				if slices.Equal(a.libraryPaths, paths) {
					a.library.Size = n
				}
				a.mu.Unlock()
				a.notify()
			} else if ctx.Err() == nil {
				a.log.Logger().Warn("Measure library size", "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-changes:
		}
		// Coalesce the many edits and notifications during an import.
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (a *App) notify() {
	select {
	case a.changed <- struct{}{}:
	default:
	}
}

func (a *App) Changed() <-chan struct{} { return a.changed }

func (a *App) Snapshot() tui.Snapshot {
	a.mu.RLock()
	service, api, web := a.service, a.api, a.web
	lib, language, platforms := a.library, a.language, slices.Clone(a.platforms)
	a.mu.RUnlock()
	if lib.Problem != nil {
		lib.Problem = new(*lib.Problem)
	}
	state := a.access.State("")
	snap := tui.Snapshot{
		Service: service,
		Library: lib, Language: language, Platforms: platforms,
		Access: tui.Access{ServerSaved: state.ServerEnabled, ServerOn: state.ServerActive, Password: state.PasswordEnabled, MCP: state.MCPEnabled},
		Web:    tui.Web{Served: web.Served, Detail: web.Detail},
	}
	switch web.Reason {
	case httpapi.NoIndex:
		snap.Web.Reason = tui.WebNoIndex
	case httpapi.Unreadable:
		snap.Web.Reason = tui.WebUnreadable
	}
	if api != nil {
		if state.MCPEnabled && service.URL != "" {
			snap.Access.MCPURL = service.URL + "/mcp"
		}
		if api.Models != nil {
			version, loaded := api.Models.Runtime()
			snap.Runtime.Engine = version
			if api.Models.GPU != nil {
				snap.Runtime.GPU = api.Models.GPU.Names()
				snap.Runtime.GPUUnavailable = len(snap.Runtime.GPU) == 0 && api.Models.GPU.Snapshot().Enabled
			}
			for _, md := range loaded {
				kind := tui.TextModel
				if md.Kind == "image" {
					kind = tui.ImageModel
				}
				snap.Runtime.Models = append(snap.Runtime.Models, tui.Model{Name: api.Models.Current(md.Kind).Name, Kind: kind, Device: md.Device, LastUsed: md.LastUsed})
			}
		}
		for _, v := range api.Tasks.List() {
			snap.Tasks = append(snap.Tasks, terminalTask(v))
		}
		for _, ad := range api.Addresses() {
			snap.Access.Addresses = append(snap.Access.Addresses, tui.Address{Name: ad.Name, Wireless: ad.Wireless, URL: ad.URL})
		}
	}
	return snap
}

var taskStates = map[string]tui.TaskState{
	tasks.Active: tui.Active, tasks.Queued: tui.Queued, tasks.Done: tui.Done,
	tasks.Failed: tui.Failed, tasks.Canceled: tui.Canceled,
}

var taskUnits = map[string]tui.Unit{
	"posts": tui.Posts, "files": tui.Files, "bytes": tui.Bytes, "authors": tui.Authors, "items": tui.Items,
}

func terminalTask(v tasks.View) tui.Task {
	t := tui.Task{
		ID: v.ID, Type: v.Type, State: taskStates[v.State], Stage: v.Stage,
		Platform: v.Platform, Subject: v.Subject, Error: v.Error,
		Done: v.Done, Total: v.Total, Unit: taskUnits[v.Unit], Queue: v.Queue,
	}
	if v.Author != "" {
		t.Authors, t.AuthorN = []string{v.Author}, 1
	} else if len(v.Authors) > 0 {
		t.AuthorN = len(v.Authors)
		for _, author := range v.Authors {
			t.Authors = append(t.Authors, author.Name)
		}
	}
	if v.ResumeAt != nil {
		t.Resume = *v.ResumeAt
	}
	if v.Started != nil {
		t.Started = *v.Started
	}
	if v.Finished != nil {
		t.Finished = *v.Finished
	}
	t.Result = taskCounts(v.Result)
	return t
}

func taskCounts(result tasks.Result) []tui.Count {
	var out []tui.Count
	for _, key := range slices.Sorted(maps.Keys(result)) {
		out = append(out, tui.Count{Key: key, N: result[key]})
	}
	return out
}

func (a *App) LogAfter(seq uint64) []tui.LogEntry {
	entries := a.log.After(seq)
	out := make([]tui.LogEntry, len(entries))
	for i, e := range entries {
		out[i] = tui.LogEntry{Seq: e.Seq, Time: e.Time, Level: e.Level, Module: e.Module, Message: e.Message}
		for _, attr := range e.Attrs {
			out[i].Attrs = append(out[i].Attrs, tui.Attr(attr))
		}
	}
	return out
}

// Bubble Tea executes each command in its own tea.Cmd. Report the actual
// outcome to that command so that a failed save never looks successful.
func (a *App) command(name string, err error) error {
	if err != nil {
		a.log.Logger().Error("Command failed", "command", name, "error", err)
	} else {
		a.log.Logger().Info("Command completed", "command", name)
	}
	return err
}

func (a *App) OpenBrowser() error {
	a.mu.RLock()
	url, api := a.service.URL, a.api
	a.mu.RUnlock()
	if api == nil || !api.Web().Served {
		return a.command("open", errors.New("web app unavailable"))
	}
	return a.command("open", host.OpenBrowser(url))
}

func (a *App) SetServerMode(on bool) error { return a.command("server", a.access.SetServer(nil, on)) }
func (a *App) SetMCP(on bool) error        { return a.command("mcp", a.access.SetMCP(nil, on)) }
func (a *App) ResetPassword() error        { return a.command("reset_pwd", a.access.ResetPassword()) }

func (a *App) Quit() {
	select {
	case a.quit <- struct{}{}:
	default:
	}
}
