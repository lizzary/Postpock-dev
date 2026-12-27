package access

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"postpock/internal/config"
)

func openService(t *testing.T, dir string) *Service {
	t.Helper()
	store, err := config.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(store, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func watch(t *testing.T, s *Service, token string) <-chan struct{} {
	t.Helper()
	done, ok := s.Authorize(token)
	if !ok || done == nil {
		t.Fatal("expected an active connection")
	}
	return done
}

func assertClosed(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	default:
		t.Fatal("connection still active")
	}
}

func TestSetupAndRestart(t *testing.T) {
	dir := t.TempDir()
	s := openService(t, dir)
	anon := watch(t, s, "")
	if got := s.State(""); got != (State{FirstRun: true}) {
		t.Fatalf("unexpected defaults: %+v", got)
	}
	for _, invalid := range []string{"只三字", strings.Repeat("字", 129)} {
		if _, err := s.Setup("", invalid, true, true); !errors.Is(err, ErrPasswordLength) {
			t.Fatalf("invalid setup password: %v", err)
		}
	}
	if got := s.State(""); got != (State{FirstRun: true}) {
		t.Fatalf("failed setup changed state: %+v", got)
	}
	const password = "四个字符"
	token, err := s.Setup("", password, true, true)
	if err != nil || token == "" {
		t.Fatalf("setup: %v", err)
	}
	assertClosed(t, anon)
	state := s.State(token)
	if state.FirstRun || state.LoginRequired || !state.PasswordEnabled || state.PasswordChangedAt == nil ||
		!state.ServerEnabled || state.ServerActive || !state.MCPEnabled {
		t.Fatalf("after setup: %+v", state)
	}
	if _, err := s.Setup(token, "", false, false); !errors.Is(err, ErrConflict) {
		t.Fatalf("second setup: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "config.toml"))
	if err != nil || strings.Contains(string(data), password) || strings.Contains(string(data), token) ||
		!strings.Contains(string(data), "$argon2id$") {
		t.Fatalf("unexpected password persistence: %v", err)
	}
	restarted := openService(t, dir)
	if got := restarted.State(token); !got.LoginRequired || !got.ServerActive || !got.MCPEnabled || got.FirstRun {
		t.Fatalf("after restart: %+v", got)
	}
	id, err := restarted.Login(token, "one", password)
	if err != nil || id == token || id == "" {
		t.Fatalf("login after restart: %v", err)
	}
	if err := restarted.SetServer(&id, false); err != nil {
		t.Fatal(err)
	}
	if err := restarted.SetMCP(&id, false); err != nil {
		t.Fatal(err)
	}
	if got := restarted.State(id); got.ServerEnabled || !got.ServerActive || got.MCPEnabled {
		t.Fatalf("after changing settings: %+v", got)
	}
	done := watch(t, restarted, id)
	restarted.Close()
	assertClosed(t, done)
	if _, ok := restarted.Authorize(id); ok {
		t.Fatal("closed service authorized a session")
	}
}

func TestLoginRotatesOnlyTheCurrentSession(t *testing.T) {
	s := openService(t, t.TempDir())
	a, err := s.Setup("", "pass", false, false)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Login("", "two", "pass")
	if err != nil {
		t.Fatal(err)
	}
	first, other := watch(t, s, a), watch(t, s, b)
	if _, err := s.Login(a, "one", "wrong"); !errors.Is(err, ErrUnauthorized) || watch(t, s, a) != first {
		t.Fatal("unsuccessful login invalidated the current session")
	}
	next, err := s.Login(a, "one", "pass")
	if err != nil || next == a || s.State(next).LoginRequired {
		t.Fatalf("failed to issue a new session: %v", err)
	}
	assertClosed(t, first)
	if !s.State(a).LoginRequired || watch(t, s, b) != other {
		t.Fatal("rotation did not revoke only the original session")
	}
}

func TestSettingChangesRecheckAuthorization(t *testing.T) {
	s := openService(t, t.TempDir())
	token, err := s.Setup("", "pass", false, false)
	if err != nil {
		t.Fatal(err)
	}
	watch(t, s, token)
	s.Lock(token)
	for _, toggle := range []func(*string, bool) error{s.SetServer, s.SetMCP} {
		if err := toggle(&token, true); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("stale request: %v", err)
		}
	}
	if state := s.State(""); state.ServerEnabled || state.MCPEnabled {
		t.Fatal("locked session changed settings")
	}
	if err := s.SetServer(nil, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMCP(nil, true); err != nil {
		t.Fatal(err)
	}
	if state := s.State(""); !state.ServerEnabled || !state.MCPEnabled {
		t.Fatal("terminal changes not persisted")
	}
}

func TestPasswordChangesAndLock(t *testing.T) {
	s := openService(t, t.TempDir())
	const password = "before"
	anon := watch(t, s, "forged")
	first, err := s.SetPassword("forged", "one", "", password)
	if err != nil {
		t.Fatal(err)
	}
	assertClosed(t, anon)
	if _, ok := s.Authorize("forged"); ok {
		t.Fatal("trusted an anonymous caller's cookie when enabling authentication")
	}
	if _, err := s.Setup("", "", false, false); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("anonymous setup bypassed password: %v", err)
	}
	if _, err := s.Setup(first, "replace", false, false); !errors.Is(err, ErrConflict) {
		t.Fatalf("setup bypassed old password: %v", err)
	}
	if got, err := s.Setup(first, "", false, false); got != first || err != nil {
		t.Fatalf("setup with password enabled: %v", err)
	}
	second, err := s.Login("", "two", password)
	if err != nil {
		t.Fatal(err)
	}
	a, b := watch(t, s, first), watch(t, s, second)
	if _, err := s.SetPassword(first, "one", "wrong", ""); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("disabled without current password: %v", err)
	}
	next := strings.Repeat("字", 128)
	if got, err := s.SetPassword(first, "one", password, next); got != first || err != nil {
		t.Fatalf("changing password: %v", err)
	}
	assertClosed(t, b)
	if _, ok := s.Authorize(second); ok || watch(t, s, first) != a {
		t.Fatal("change did not keep only the current session")
	}
	if _, err := s.Login("", "two", password); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("old password still accepted: %v", err)
	}
	third, err := s.Login("", "two", next)
	if err != nil {
		t.Fatal(err)
	}
	c := watch(t, s, third)
	s.Lock(first)
	assertClosed(t, a)
	if _, ok := s.Authorize(first); ok || watch(t, s, third) != c {
		t.Fatal("lock did not affect only the requesting session")
	}
	if got, err := s.SetPassword(third, "two", next, ""); got != "" || err != nil {
		t.Fatalf("disabling password: %v", err)
	}
	assertClosed(t, c)
	if got := s.State(""); got.PasswordEnabled || got.LoginRequired || got.PasswordChangedAt != nil {
		t.Fatalf("after disabling password: %+v", got)
	}
}

func TestCooldownAndInactivity(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := openService(t, t.TempDir())
		first, err := s.Setup("", "pass", false, false)
		if err != nil {
			t.Fatal(err)
		}
		a := watch(t, s, first)
		for range 4 {
			if _, err := s.Login("", "one", "wrong"); !errors.Is(err, ErrUnauthorized) {
				t.Fatalf("before cooldown: %v", err)
			}
		}
		var rate *RateLimitError
		if _, err := s.Login("", "one", "wrong"); !errors.As(err, &rate) || rate.RetryAfter != 30 {
			t.Fatalf("fifth attempt: %v", err)
		}
		second, err := s.Login("", "two", "pass")
		if err != nil {
			t.Fatal(err)
		}
		b := watch(t, s, second)
		time.Sleep(29500 * time.Millisecond)
		if _, err := s.Login("", "one", "pass"); !errors.As(err, &rate) || rate.RetryAfter != 1 {
			t.Fatalf("cooldown did not round up: %v", err)
		}
		time.Sleep(500 * time.Millisecond)
		if _, err := s.Login("", "one", "pass"); err != nil {
			t.Fatalf("still blocked: %v", err)
		}
		watch(t, s, second)
		time.Sleep(30*24*time.Hour - 30*time.Second)
		synctest.Wait()
		assertClosed(t, a)
		if s.State(second).LoginRequired {
			t.Fatal("active session expired early")
		}
		time.Sleep(30 * time.Second)
		synctest.Wait()
		assertClosed(t, b)
	})
}

func TestResetIsAtomic(t *testing.T) {
	dir := t.TempDir()
	s := openService(t, dir)
	token, err := s.Setup("", "pass", false, false)
	if err != nil {
		t.Fatal(err)
	}
	done := watch(t, s, token)
	file := filepath.Join(dir, "config.toml")
	if err := os.Rename(file, file+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file, 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.ResetPassword(); err == nil || !s.State("").LoginRequired || watch(t, s, token) != done {
		t.Fatal("failed save broke authentication")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := s.ResetPassword(); err != nil {
		t.Fatal(err)
	}
	assertClosed(t, done)
	if got := openService(t, dir).State(""); got.PasswordEnabled || got.LoginRequired || got.FirstRun {
		t.Fatalf("restart after reset: %+v", got)
	}
}

func TestConcurrentSetup(t *testing.T) {
	s := openService(t, t.TempDir())
	results := make(chan error, 12)
	var wg sync.WaitGroup
	for range cap(results) {
		wg.Go(func() {
			_, err := s.Setup("", "", true, true)
			results <- err
			s.State("")
			s.Authorize("")
		})
	}
	wg.Wait()
	close(results)
	var completed int
	for err := range results {
		if err == nil {
			completed++
		} else if !errors.Is(err, ErrConflict) {
			t.Fatal(err)
		}
	}
	if completed != 1 {
		t.Fatalf("completed %d setups", completed)
	}
}

func TestInvalidHashReportsLocationOnly(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[security]\npassword_hash = 'bad-secret'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := config.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = New(store, func() {})
	if err == nil || !strings.Contains(err.Error(), "line 2") || strings.Contains(err.Error(), "bad-secret") {
		t.Fatalf("invalid hash should report only its location: %v", err)
	}
}
