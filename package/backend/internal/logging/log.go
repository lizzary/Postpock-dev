// Package logging sends the same sanitized records to a daily JSON log,
// the terminal's in-memory history and, optionally, the console.
package logging

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

type Entry struct {
	Seq     uint64
	Time    time.Time
	Level   slog.Level
	Module  string
	Message string
	Attrs   []Attr
}

type Attr struct{ Key, Value string }

type Log struct {
	dir      string
	keepDays int
	logger   *slog.Logger
	console  slog.Handler
	changed  func()

	mu      sync.Mutex
	file    *os.File
	day     string
	disk    slog.Handler
	failure error
	seq     uint64
	entries [2000]Entry
}

func Open(dir, level string, keepDays int, console io.Writer, changed func()) (*Log, error) {
	if keepDays < 1 {
		return nil, errors.New("log retention must be at least one day")
	}
	var minimum slog.Level
	if err := minimum.UnmarshalText([]byte(level)); err != nil {
		return nil, fmt.Errorf("log level: %w", err)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("create log directory: %w", err)
	}
	l := &Log{dir: dir, keepDays: keepDays, changed: changed}
	if console != nil {
		l.console = slog.NewTextHandler(console, nil)
	}
	l.logger = slog.New(handler{log: l, minimum: minimum})
	if err := l.rotate(time.Now()); err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}

func (l *Log) Logger() *slog.Logger { return l.logger }

func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	return errors.Join(l.failure, err)
}

func (l *Log) rotate(now time.Time) error {
	day := now.Format(time.DateOnly)
	if day == l.day {
		return nil
	}
	path := filepath.Join(l.dir, day+".jsonl")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0600)
	if err != nil {
		return fmt.Errorf("open daily log: %w", err)
	}
	// Windows will not remove yesterday's file while we still hold it.
	if l.file != nil {
		err = l.file.Close()
	}
	l.file, l.day, l.disk = f, day, slog.NewJSONHandler(f, nil)
	if err := l.prune(now); err != nil {
		return fmt.Errorf("prune old logs: %w", err)
	}
	return err
}

func (l *Log) prune(now time.Time) error {
	files, err := os.ReadDir(l.dir)
	if err != nil {
		return err
	}
	cutoff := now.AddDate(0, 0, 1-l.keepDays).Format(time.DateOnly)
	for _, file := range files {
		day, ok := strings.CutSuffix(file.Name(), ".jsonl")
		if !ok || day >= cutoff || !file.Type().IsRegular() {
			continue
		}
		// Other files in this directory do not belong to us.
		if _, err := time.Parse(time.DateOnly, day); err == nil {
			if err := os.Remove(filepath.Join(l.dir, file.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

func (l *Log) remember(e Entry) {
	e.Seq = l.seq + 1
	l.entries[l.seq%uint64(len(l.entries))] = e
	l.seq++
}

// After returns a detached snapshot, oldest first, even after the ring wraps.
func (l *Log) After(seq uint64) []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	if seq >= l.seq {
		return nil
	}
	n := min(l.seq-seq, uint64(len(l.entries)))
	out := make([]Entry, n)
	for i := range out {
		e := l.entries[(l.seq-n+uint64(i))%uint64(len(l.entries))]
		e.Attrs = slices.Clone(e.Attrs)
		out[i] = e
	}
	return out
}

func (l *Log) write(ctx context.Context, r slog.Record, e Entry) error {
	l.mu.Lock()
	if l.file == nil {
		l.mu.Unlock()
		return os.ErrClosed
	}
	if l.changed != nil {
		defer l.changed()
	}
	defer l.mu.Unlock()
	l.remember(e)
	r.AddAttrs(slog.Uint64("seq", l.seq))
	now := time.Now()
	err := l.rotate(now)
	if err == nil || l.day == now.Format(time.DateOnly) {
		err = errors.Join(err, l.disk.Handle(ctx, r))
	}
	if l.console != nil {
		err = errors.Join(err, l.console.Handle(ctx, r))
	}
	// slog discards Handle errors. Surface the first failure without
	// recursing into the failed writer or flooding the history.
	if err != nil && l.failure == nil {
		l.failure = err
		msg := "Cannot write log: " + cleanText(err.Error())
		l.remember(Entry{Time: r.Time, Level: slog.LevelError, Module: "logging", Message: msg})
		if l.console != nil {
			failure := slog.NewRecord(r.Time, slog.LevelError, msg, 0)
			failure.AddAttrs(slog.String("module", "logging"))
			l.console.Handle(ctx, failure)
		}
	}
	return err
}
