package logging

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRedactionBeforeFanout(t *testing.T) {
	var console bytes.Buffer
	dir := t.TempDir()
	l, err := Open(dir, "info", 14, &console, nil)
	if err != nil {
		t.Fatal(err)
	}
	log := l.Logger().With("module", "httpapi", "requestId", "r1", "Cookie", "sid=LEAK")
	log.Debug("filtered")
	log.WithGroup("http").Info("failure at https://cdn.test/img?s=LEAK",
		"status", 401, "Authorization", "Bearer LEAK", "currentPassword", "LEAK",
		"error", errors.New("download failed: https://user:LEAK@cdn.test/a"),
		"browser", map[string]string{"data": "LEAK"}, "searchText", "LEAK",
		slog.Group("nested", "sessionId", "LEAK", "path", "/api/?q=LEAK"),
		slog.Group("session", "data", "LEAK"))
	log.Warn("retry: Set-Cookie: sid=LEAK; Path=/", "detail", "Authorization: Bearer LEAK")
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	history := l.After(0)
	if len(history) != 2 || history[0].Module != "httpapi" || history[0].Level != slog.LevelInfo ||
		history[1].Level != slog.LevelWarn || history[1].Seq != 2 || history[0].Time.IsZero() {
		t.Fatalf("unexpected history: %+v", history)
	}
	raw := read(t, filepath.Join(dir, l.day+".jsonl"))
	for sink, data := range map[string]string{
		"console": console.String(), "disk": string(raw), "history": fmt.Sprint(history),
	} {
		if strings.Contains(data, "LEAK") || strings.Contains(data, "filtered") ||
			!strings.Contains(data, redacted) || !strings.Contains(data, "download failed") ||
			!strings.Contains(data, "requestId") {
			t.Errorf("%s failed sanitization: %s", sink, data)
		}
	}
	lines := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
	if len(lines) != 2 {
		t.Fatalf("expected two JSON lines, got %s", raw)
	}
	for i, line := range lines {
		var fields map[string]any
		if err := json.Unmarshal(line, &fields); err != nil {
			t.Fatal(err)
		}
		if fields["requestId"] != "r1" || fields["module"] != "httpapi" || fields["seq"] != float64(i+1) {
			t.Errorf("missing metadata: %s", line)
		}
		if i == 0 && fields["http.status"] != float64(401) {
			t.Fatalf("lost nested numeric field: %s", line)
		}
	}
}

func TestRotationAndCalendarRetention(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		today := time.Now()
		path := func(offset int) string {
			return filepath.Join(dir, today.AddDate(0, 0, offset).Format(time.DateOnly)+".jsonl")
		}
		other := filepath.Join(dir, "0000-other.jsonl")
		for _, name := range []string{other, path(-14), path(-13), path(-1)} {
			if err := os.WriteFile(name, []byte("prior\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		open := func(keep int) *Log {
			l, err := Open(dir, "debug", keep, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			return l
		}
		gone := func(name string) {
			if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("expected %s to be pruned, got %v", name, err)
			}
		}
		l := open(14)
		gone(path(-14))
		read(t, path(-13))
		l.Logger().Debug("before restart")
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		l = open(1)
		defer l.Close()
		gone(path(-1))
		l.Logger().Info("after restart")
		if bytes.Count(read(t, path(0)), []byte("\n")) != 2 {
			t.Error("log did not append on restart")
		}
		time.Sleep(24 * time.Hour)
		l.Logger().Info("new day")
		gone(path(0))
		if !bytes.Contains(read(t, path(1)), []byte("new day")) {
			t.Fatal("missing rotated log")
		}
		read(t, other)
	})
}

func TestConcurrentRingAndDetachedSnapshots(t *testing.T) {
	var updates atomic.Int32
	l, err := Open(t.TempDir(), "info", 14, nil, func() { updates.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var group sync.WaitGroup
	log := l.Logger().With("module", "app", "id", "unchanged")
	for i := range 4 {
		group.Go(func() {
			for j := range 510 {
				log.Info("event", "worker", i, "item", j)
				if j%100 == 0 {
					l.After(0)
				}
			}
		})
	}
	group.Wait()
	all := l.After(0)
	if len(all) != 2000 || updates.Load() != 2040 {
		t.Fatalf("got %d entries and %d updates", len(all), updates.Load())
	}
	for i, e := range all {
		if e.Seq != uint64(i+41) {
			t.Fatalf("entry %d has sequence %d", i, e.Seq)
		}
	}
	all[1999].Attrs[0].Value = "changed"
	if tail := l.After(2039); len(tail) != 1 || tail[0].Attrs[0].Value != "unchanged" || len(l.After(2040)) != 0 {
		t.Fatalf("invalid tail snapshot: %+v", tail)
	}
}

func TestBrokenConsoleDoesNotDisableLogging(t *testing.T) {
	reader, writer := io.Pipe()
	reader.Close()
	defer writer.Close()
	dir := t.TempDir()
	signals := 0
	l, err := Open(dir, "info", 14, writer, func() { signals++ })
	if err != nil {
		t.Fatal(err)
	}
	l.Logger().Error("first")
	l.Logger().Info("second")
	if err := l.Close(); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("expected console error on close, got %v", err)
	}
	got := l.After(0)
	if len(got) != 3 || got[1].Module != "logging" || got[2].Message != "second" || signals != 2 {
		t.Fatalf("history after console failure: %+v, %d updates", got, signals)
	}
	if bytes.Count(read(t, filepath.Join(dir, l.day+".jsonl")), []byte("\n")) != 2 {
		t.Error("missing disk records")
	}
}
