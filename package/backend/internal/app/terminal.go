package app

import (
	"errors"

	"postpock/internal/host"
	"postpock/internal/httpapi"
	"postpock/internal/tui"
)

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
	a.mu.RUnlock()
	state := a.access.State("")
	snap := tui.Snapshot{
		Service: service,
		Access:  tui.Access{ServerSaved: state.ServerEnabled, ServerOn: state.ServerActive, Password: state.PasswordEnabled, MCP: state.MCPEnabled},
		Web:     tui.Web{Served: web.Served, Detail: web.Detail},
	}
	switch web.Reason {
	case httpapi.NoIndex:
		snap.Web.Reason = tui.WebNoIndex
	case httpapi.Unreadable:
		snap.Web.Reason = tui.WebUnreadable
	}
	if api != nil {
		for _, ad := range api.Addresses() {
			snap.Access.Addresses = append(snap.Access.Addresses, tui.Address{Name: ad.Name, Wireless: ad.Wireless, URL: ad.URL})
		}
	}
	return snap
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
