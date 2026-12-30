package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"postpock/internal/access"
	"postpock/internal/config"
	"postpock/internal/events"
	"postpock/internal/store"
)

// Use a separate process so Run sees real redirected standard handles and
// installs its own signal handlers without affecting the test runner.
func TestRunHelper(t *testing.T) {
	mode := os.Getenv("POSTPOCK_TEST_MODE")
	if mode == "" {
		return
	}
	if err := Run(".", "test", mode == "no_tui"); err != nil {
		t.Fatal(err)
	}
}

func TestLogModeLifecycle(t *testing.T) {
	dir := t.TempDir()
	run := func(mode, commands string, want ...string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRunHelper$")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "POSTPOCK_TEST_MODE="+mode)
		cmd.Stdin = strings.NewReader(commands + "/quit\n")
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", mode, err, output)
		}
		remaining := string(output)
		for _, part := range append(want, "Stopping PostPock") {
			_, rest, ok := strings.Cut(remaining, part)
			if !ok {
				t.Fatalf("%s: expected %q in order\n%s", mode, part, output)
			}
			remaining = rest
		}
	}

	checkMCP := func(want bool) {
		t.Helper()
		db, err := store.Open(t.Context(), filepath.Join(dir, "data", "postpock.db"), 2)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		got, err := access.NewKeys(db, &events.Bus{}).Enabled(t.Context())
		if err != nil || got != want {
			t.Fatalf("saved primary MCP switch = %v, want %v: %v", got, want, err)
		}
	}
	run("no_tui", "/server on\n/mcp on\n/access\n/log warn\n",
		"no_tui=true logMode=true", "API only", "Listening", "http://127.0.0.1:",
		"LAN: false (saved: true)", "MCP: true http://127.0.0.1:", "/mcp", "WARN app API only")
	checkMCP(true)
	store, err := config.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c := store.Snapshot(); !c.Server.LAN || c.MCP.Enabled {
		t.Fatal("server and MCP settings did not persist")
	}

	// Check the next start's access state without binding to the LAN. Turn
	// it off and set a password before the next real listener is created.
	service, err := access.New(store, func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	if !service.State("").ServerActive {
		t.Fatal("saved server setting was not applied on restart")
	}
	if _, err := service.Setup("", "test-password", false, true); err != nil {
		t.Fatal(err)
	}
	if store.Snapshot().Server.LAN {
		t.Fatal("expected loopback-only configuration")
	}

	run("auto", "/access\n/reset_pwd\nno\n/access\n/reset_pwd\nyes\n/access\n/mcp off\n",
		"no_tui=false logMode=true", "Password: true", "MCP: true",
		"Disable the password", "Reset canceled", "Password: true",
		"Disable the password", "Password disabled", "Password: false")
	checkMCP(false)
	store, err = config.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c := store.Snapshot(); c.Security.PasswordHash != "" || !c.Setup.Done {
		t.Fatal("reset or MCP setting did not persist")
	}
}
