package app

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"postpock/internal/tasks"
	"postpock/internal/tui"
)

const help = "/home  /access  /log [debug|info|warn|error]  /tasks  /open  /server on|off  /mcp on|off  /reset_pwd  /quit"

// EOF means a service may have been started with redirected standard input.
// It must keep serving until a signal or an explicit quit.
func (a *App) readCommands(ctx context.Context, in io.Reader, out io.Writer) {
	scanner := bufio.NewScanner(in)
	confirm := ""
	for scanner.Scan() && ctx.Err() == nil {
		line := strings.ToLower(strings.TrimSpace(scanner.Text()))
		if confirm != "" {
			command := confirm
			confirm = ""
			if line == "" || line == "yes" || line == "y" {
				if command == "quit" {
					a.Quit()
				} else if err := a.ResetPassword(); err == nil {
					fmt.Fprintln(out, "Password disabled. All sessions ended.")
				}
				continue
			}
			if command == "quit" {
				fmt.Fprintln(out, "Quit canceled.")
			} else {
				fmt.Fprintln(out, "Reset canceled.")
			}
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
				fmt.Fprintf(out, "MCP enabled: %t\n", on)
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
			fmt.Fprintf(out, "PostPock %s %s  Web: %t  LAN: %t (saved: %t)  Password: %t  MCP: %t %s\n", s.Service.Version, s.Service.URL, s.Web.Served, s.Access.ServerOn, s.Access.ServerSaved, s.Access.Password, s.Access.MCP, s.Access.MCPURL)
			if name == "home" {
				if p := s.Library.Problem; p != nil {
					fmt.Fprintln(out, "Database unavailable:", p.Detail)
				} else {
					size := "counting"
					if s.Library.Size >= 0 {
						size = fmt.Sprint(s.Library.Size)
					}
					fmt.Fprintf(out, "Database %s  Authors: %d  Posts: %d  Files: %d  Bytes: %s\n", s.Library.Path, s.Library.Authors, s.Library.Posts, s.Library.Files, size)
				}
				for _, p := range s.Platforms {
					fmt.Fprintf(out, "%s  %s\n", p.Name, []string{"not connected", "connected", "expired"}[p.State])
				}
				switch {
				case s.Runtime.GPUUnavailable:
					fmt.Fprintln(out, "GPU unavailable")
				case s.Runtime.Engine == "":
					fmt.Fprintln(out, "ONNX Runtime unavailable")
				case len(s.Runtime.GPU) > 0:
					fmt.Fprintln(out, "ONNX Runtime", s.Runtime.Engine, strings.Join(s.Runtime.GPU, ", "))
				default:
					fmt.Fprintln(out, "ONNX Runtime", s.Runtime.Engine, "CPU")
				}
				for _, md := range s.Runtime.Models {
					fmt.Fprintf(out, "%s  %s  last used %s\n", md.Name, md.Device, md.LastUsed.Format("15:04:05"))
				}
			}
			if s.Access.ServerOn {
				for _, addr := range s.Access.Addresses {
					fmt.Fprintln(out, addr.Name, addr.URL)
				}
			}
		case "tasks":
			printTasks(out, a.api.Tasks.List())
		case "open":
			a.OpenBrowser()
		case "reset_pwd":
			if !a.Snapshot().Access.Password {
				fmt.Fprintln(out, "Password already disabled.")
				continue
			}
			fmt.Fprintln(out, "Disable the password and end all sessions? Press Enter or type yes to confirm.")
			confirm = name
		case "quit":
			s := a.Snapshot()
			if s.Service.Phase != tui.Stopping && len(s.Tasks) != 0 && s.Tasks[0].State <= tui.Active {
				fmt.Fprintln(out, "Tasks are still pending. Quit? Press Enter or type yes to confirm.")
				confirm = name
				continue
			}
			a.Quit()
		default:
			fmt.Fprintln(out, help)
		}
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		a.log.Logger().Warn("Cannot read commands", "error", err)
	}
}

func printTasks(out io.Writer, list []tasks.View) {
	if len(list) == 0 {
		fmt.Fprintln(out, "No tasks")
		return
	}
	for _, t := range list {
		fmt.Fprintf(out, "%s  %s  %s", t.ID, t.Type, t.State)
		if t.Author != "" {
			fmt.Fprintf(out, "  author=%q", t.Author)
		}
		for _, author := range t.Authors {
			fmt.Fprintf(out, "  author=%q", author.Name)
		}
		if t.Subject != "" {
			fmt.Fprintf(out, "  subject=%q", t.Subject)
		}
		switch t.State {
		case tasks.Queued:
			fmt.Fprintf(out, "  queue=%d", t.Queue)
		case tasks.Active:
			fmt.Fprintf(out, "  %s  %d/%d %s", t.Stage, t.Done, t.Total, t.Unit)
			if t.ResumeAt != nil {
				fmt.Fprintf(out, "  resume=%s", t.ResumeAt.Format("15:04:05"))
			}
		case tasks.Done:
			for _, n := range taskCounts(t.Result) {
				fmt.Fprintf(out, "  %s=%d", n.Key, n.N)
			}
		case tasks.Failed:
			fmt.Fprintf(out, "  error=%s", t.Error)
		}
		fmt.Fprintln(out)
	}
}
