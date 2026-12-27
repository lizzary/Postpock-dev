package app

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
)

const help = "/home  /access  /log [debug|info|warn|error]  /tasks  /open  /server on|off  /mcp on|off  /reset_pwd  /quit"

// EOF means a service may have been started with redirected standard input.
// It must keep serving until a signal or an explicit quit.
func (a *App) readCommands(ctx context.Context, in io.Reader, out io.Writer) {
	scanner := bufio.NewScanner(in)
	confirm := false
	for scanner.Scan() && ctx.Err() == nil {
		line := strings.ToLower(strings.TrimSpace(scanner.Text()))
		if confirm {
			confirm = false
			if line == "" || line == "yes" || line == "y" {
				if err := a.ResetPassword(); err == nil {
					fmt.Fprintln(out, "Password disabled. All sessions ended.")
				}
				continue
			}
			fmt.Fprintln(out, "Reset canceled.")
			if !strings.HasPrefix(line, "/") {
				continue
			}
		}
		args := strings.Fields(strings.TrimPrefix(line, "/"))
		if len(args) == 0 {
			continue
		}
		name := args[0]
		if name == "server" || name == "mcp" {
			if len(args) != 2 || (args[1] != "on" && args[1] != "off") {
				fmt.Fprintf(out, "Usage: /%s on|off\n", name)
				continue
			}
			on := args[1] == "on"
			if name == "server" {
				if err := a.SetServerMode(on); err == nil {
					fmt.Fprintln(out, "Server mode saved. Restart to apply.")
				}
			} else if err := a.SetMCP(on); err == nil {
				fmt.Fprintln(out, "MCP preference saved.")
			}
			continue
		}
		if name == "log" && len(args) <= 2 {
			level := slog.LevelDebug
			if len(args) == 2 && level.UnmarshalText([]byte(args[1])) != nil {
				fmt.Fprintln(out, "Usage: /log [debug|info|warn|error]")
				continue
			}
			for _, e := range a.LogAfter(0) {
				if e.Level >= level {
					fmt.Fprintf(out, "%s %s %s %s", e.Time.Format("15:04:05"), e.Level, e.Module, e.Message)
					for _, attr := range e.Attrs {
						fmt.Fprintf(out, " %s=%q", attr.Key, attr.Value)
					}
					fmt.Fprintln(out)
				}
			}
			continue
		}
		if len(args) != 1 {
			fmt.Fprintln(out, help)
			continue
		}
		switch name {
		case "home", "access":
			s := a.Snapshot()
			fmt.Fprintf(out, "PostPock %s %s  Web: %t  LAN: %t (saved: %t)  Password: %t  MCP preference: %t\n", s.Service.Version, s.Service.URL, s.Web.Served, s.Access.ServerOn, s.Access.ServerSaved, s.Access.Password, s.Access.MCP)
			if name == "home" {
				if p := s.Library.Problem; p != nil {
					fmt.Fprintln(out, "Library unavailable:", p.Detail)
				} else {
					fmt.Fprintf(out, "Library %s  Authors: %d  Posts: %d  Files: %d  Bytes: %d\n", s.Library.Path, s.Library.Authors, s.Library.Posts, s.Library.Files, s.Library.Size)
				}
			}
			if s.Access.ServerOn {
				for _, addr := range s.Access.Addresses {
					fmt.Fprintln(out, addr.Name, addr.URL)
				}
			}
		case "tasks":
			fmt.Fprintln(out, "No tasks")
		case "open":
			a.OpenBrowser()
		case "reset_pwd":
			if !a.Snapshot().Access.Password {
				fmt.Fprintln(out, "Password already disabled.")
				continue
			}
			fmt.Fprintln(out, "Disable the password and end all sessions? Press Enter or type yes to confirm.")
			confirm = true
		case "quit":
			a.Quit()
		default:
			fmt.Fprintln(out, help)
		}
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		a.log.Logger().Warn("Cannot read commands", "error", err)
	}
}
