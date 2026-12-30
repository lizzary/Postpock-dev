package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func readConfig(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestFirstRunAndUpdate(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	c := s.Snapshot()
	if c.Database.Path != "data" || c.Models.Directory != "model" ||
		c.Server.Port != 6180 || !c.Server.OpenBrowser || c.Server.LAN ||
		c.Security.PasswordHash != "" || c.Security.PasswordChangedAt != "" ||
		c.MCP.Enabled || c.Setup.Done || c.Performance.Parallelism != 0 ||
		c.Browser.Choice != "auto" || c.Log.KeepDays != 14 || c.Log.Level != "info" {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	for _, field := range []string{"[server]", "open_browser", "password_hash", "parallelism", "[sources]", "# "} {
		if !strings.Contains(readConfig(t, dir), field) {
			t.Errorf("missing %q", field)
		}
	}
	if err := s.Update(func(c *Config) error {
		c.Database.Path = `E:\测试目录\我的文章`
		c.Server.LAN = true
		c.Security.PasswordChangedAt = "2026-12-26T23:16:22+08:00"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if c.Server.LAN || c.Database.Path != "data" {
		t.Error("previous snapshot changed")
	}
	other, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := other.Snapshot(); !reflect.DeepEqual(got, s.Snapshot()) || !got.Server.LAN || got.Database.Path != `E:\测试目录\我的文章` {
		t.Errorf("saved settings differ: %+v", got)
	}
	if !strings.Contains(readConfig(t, dir), "# ") {
		t.Error("lost configuration comments")
	}
}

func TestPartialConfigAndFieldLocations(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	const input = "\ufeff# comment\r\nserver.port = 65000\r\n[security]\r\n'password_hash' = 'sensitive'\r\n"
	if err := os.WriteFile(path, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c := s.Snapshot(); c.Server.Port != 65000 || !c.Server.OpenBrowser || c.Log.KeepDays != 14 {
		t.Fatalf("incorrect defaults: %+v", c)
	}
	err = s.FieldError("security.password_hash", errors.New("invalid hash"))
	if !strings.Contains(err.Error(), "line 4") || strings.Contains(err.Error(), "sensitive") {
		t.Errorf("unexpected error: %v", err)
	}
	if readConfig(t, dir) != input {
		t.Error("opening a partial config rewrote it")
	}
}

func TestInvalidConfigWithLine(t *testing.T) {
	for i, tc := range []struct {
		input string
		line  int
	}{
		{"[server]\nportt = 9", 2},
		{"# note\n[servers]", 2},
		{"[server]\nPort = 80", 2},
		{"[server]\nport = 0", 2},
		{"[server]\nport = 65536", 2},
		{"[server]\nport = 'sensitive'", 2},
		{"[server]\nport = 1.5", 2},
		{"[server]\nport = []", 2},
		{"[server]\nport = {}", 2},
		{"[server]\n[server.port]", 2},
		{"# note\nserver = false", 2},
		{"[server]\nport = 9223372036854775808", 2},
		{"[server]\nport = 6553\n[bad]", 3},
		{"[server]\nport = 6553\n[[server]]", 3},
		{"[server]\nlan = 1", 2},
		{"[server]\nport = 123\nport = 234", 3},
		{"[server]\nlan = true\nopen_browser = ", 3},
		{"server = { port = -1 }", 1},
		{"database.path = ''", 1},
		{"[models]\ndirectory = ' '", 2},
		{"[security]\npassword_hash = 'sensitive'\npassword_changed_at = 'sensitive'", 3},
		{"# note\nperformance.parallelism = -1", 2},
		{"[performance]\nparallelism = 33", 2},
		{"[browser]\nchoice = 'unknown'", 2},
		{"[sources]\nnuget = 'file:///sensitive'", 2},
		{"[log]\nlevel = 'trace'", 2},
		{"[log]\nkeep_days = 0", 2},
		{"[setup]\ndone = 'false'", 2},
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(tc.input), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := Open(dir)
			if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("line %d", tc.line)) ||
				strings.Contains(err.Error(), "sensitive") {
				t.Errorf("expected an error on line %d without field values, got %v", tc.line, err)
			}
			if readConfig(t, dir) != tc.input {
				t.Error("overwrote invalid config")
			}
		})
	}
}

func TestUpdateRollback(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	before, contents := s.Snapshot(), readConfig(t, dir)
	rejected := errors.New("abort")
	if err := s.Update(func(c *Config) error {
		c.MCP.Enabled = true
		return rejected
	}); !errors.Is(err, rejected) {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := s.Update(func(c *Config) error { c.Server.Port = 0; return nil }); err == nil {
		t.Fatal("accepted invalid port")
	}
	s.path = filepath.Join(dir, "missing", "config.toml")
	if err := s.Update(func(c *Config) error { c.Server.LAN = true; return nil }); err == nil {
		t.Fatal("expected save to fail")
	}
	if !reflect.DeepEqual(s.Snapshot(), before) || readConfig(t, dir) != contents {
		t.Error("failed edit was published")
	}
}

func TestConcurrentUpdates(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	const edits = 12
	var wg sync.WaitGroup
	for range edits {
		wg.Go(func() {
			_ = s.Snapshot()
			if err := s.Update(func(c *Config) error { c.Log.KeepDays++; return nil }); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c := reopened.Snapshot(); !reflect.DeepEqual(c, s.Snapshot()) || c.Log.KeepDays != 14+edits {
		t.Error("lost update")
	}
}
