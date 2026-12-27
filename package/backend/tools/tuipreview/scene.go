package main

import (
	"fmt"
	"log/slog"
	"time"

	"postpock/internal/tui"
)

var authors = []string{"雨宮ことり", "白樺ノア", "青葉ひより", "Mira Okada", "灯里", "Hanami Studio", "夜長", "Kestrel"}

func sampleTasks(now time.Time) []tui.Task {
	return []tui.Task{
		{
			ID: "t1", Type: "sync", State: tui.Active, Stage: "downloading", Platform: "Fanbox",
			Authors: authors[:3], AuthorN: 3, Done: 128, Total: 412, Unit: tui.Posts, Started: now.Add(-3 * time.Minute),
		},
		{
			ID: "t2", Type: "index", State: tui.Active, Stage: "indexing-text",
			Done: 31, Total: 38, Unit: tui.Posts, Started: now.Add(-40 * time.Second),
		},
		{ID: "t3", Type: "model-download", State: tui.Queued, Queue: 1, Subject: "SigLIP 2 Base/16-224", Unit: tui.Bytes},
		{
			ID: "t4", Type: "status-check", State: tui.Done, Platform: "Fanbox", Authors: authors[:5], AuthorN: 12,
			Started: now.Add(-9 * time.Minute), Finished: now.Add(-6 * time.Minute),
			Result: []tui.Count{{Key: "synced", N: 412}, {Key: "unsynced", N: 31}, {Key: "expired", N: 3}},
		},
		{
			ID: "t5", Type: "update-check", State: tui.Failed, Platform: "X", Authors: authors[3:5], AuthorN: 18,
			Started: now.Add(-15 * time.Minute), Finished: now.Add(-14 * time.Minute), Error: "connectionExpired",
		},
		{
			ID: "t6", Type: "export", State: tui.Done, Authors: authors[:1], AuthorN: 1,
			Started: now.Add(-26 * time.Minute), Finished: now.Add(-25 * time.Minute),
			Result: []tui.Count{{Key: "files", N: 240}, {Key: "bytes", N: 1_396_703_232}},
		},
	}
}

func moreTasks(now time.Time) []tui.Task {
	return []tui.Task{
		{ID: "b1", Type: "snapshot-create", State: tui.Active, Stage: "writing", Done: 2_100_000_000, Total: 5_400_000_000, Unit: tui.Bytes, Started: now.Add(-2 * time.Minute)},
		{ID: "b2", Type: "update-check", State: tui.Queued, Queue: 2, Platform: "Fanbox", Authors: authors[2:6], AuthorN: 40},
		{ID: "b3", Type: "sync", State: tui.Active, Stage: "waiting", Platform: "Patreon", Authors: authors[7:], AuthorN: 1, Done: 12, Total: 96, Unit: tui.Posts, Started: now.Add(-7 * time.Minute), Resume: now.Add(4 * time.Minute)},
		{ID: "b4", Type: "status-check", State: tui.Active, Stage: "listing", Platform: "Fanbox", Authors: authors, AuthorN: 52, Done: 9, Total: 52, Unit: tui.Authors, Started: now.Add(-1 * time.Minute)},
		{ID: "b5", Type: "ingest", State: tui.Done, Subject: "Sketchbook, March", Started: now.Add(-31 * time.Minute), Finished: now.Add(-30 * time.Minute), Result: []tui.Count{{Key: "files", N: 6}}},
		{ID: "b6", Type: "index", State: tui.Failed, Started: now.Add(-50 * time.Minute), Finished: now.Add(-48 * time.Minute), Error: "modelGone"},
		{ID: "b7", Type: "sync", State: tui.Canceled, Platform: "Fanbox", Authors: authors[5:6], AuthorN: 1, Started: now.Add(-55 * time.Minute), Finished: now.Add(-54 * time.Minute)},
		{ID: "b8", Type: "gpu-check", State: tui.Done, Started: now.Add(-70 * time.Minute), Finished: now.Add(-70 * time.Minute)},
		{ID: "b9", Type: "snapshot-export", State: tui.Done, Subject: "PostPock-2026-12-24.ppsnap", Started: now.Add(-80 * time.Minute), Finished: now.Add(-78 * time.Minute), Result: []tui.Count{{Key: "snapshots", N: 3}}},
		{ID: "b10", Type: "sync", State: tui.Done, Platform: "Fanbox", Authors: authors[1:4], AuthorN: 3, Started: now.Add(-2 * time.Hour), Finished: now.Add(-100 * time.Minute), Result: []tui.Count{{Key: "saved", N: 57}, {Key: "kept", N: 2}, {Key: "failed", N: 1}}},
	}
}

// advance moves the running tasks on, finishes those that are done, starts the next in line, and now and then adds
// a new one, so that the preview never runs dry.
func (a *app) advance(s *tui.Snapshot, now time.Time) {
	active := 0
	for i := range s.Tasks {
		t := &s.Tasks[i]
		if t.State != tui.Active || t.Stage == "waiting" {
			continue
		}
		active++
		if t.Total == 0 {
			continue
		}
		step := int64(1 + a.rnd.IntN(3))
		if t.Unit == tui.Bytes {
			step = int64(20_000_000 + a.rnd.IntN(60_000_000))
		}
		t.Done = min(t.Total, t.Done+step)
		if t.Type == "index" {
			for j := range s.Runtime.Models {
				s.Runtime.Models[j].LastUsed = now
			}
		}
		if t.Done == t.Total {
			t.State, t.Finished = tui.Done, now
			t.Result = resultOf(*t)
			active--
		}
	}
	for i := range s.Tasks {
		if t := &s.Tasks[i]; t.State == tui.Queued && active < 2 {
			t.State, t.Started, t.Queue, active = tui.Active, now, 0, active+1
			if t.Total == 0 {
				t.Total, t.Stage = 1_500_000_000, "downloading"
			}
		}
	}
	queued := 0
	for i := range s.Tasks {
		if t := &s.Tasks[i]; t.State == tui.Queued {
			queued++
			t.Queue = queued
		}
	}
	if active == 0 && queued == 0 && a.rnd.IntN(10) == 0 {
		n := 1 + a.rnd.IntN(len(authors)-1)
		next := tui.Task{
			ID: fmt.Sprintf("n%d", now.UnixNano()), Type: "sync", State: tui.Queued, Queue: 1, Platform: "Fanbox",
			Authors: authors[:n], AuthorN: n, Total: int64(40 + a.rnd.IntN(200)), Unit: tui.Posts, Stage: "downloading",
		}
		s.Tasks = append([]tui.Task{next}, s.Tasks...)
	}
	// keep the newest finished tasks only, as the server keeps 200
	if len(s.Tasks) > 30 {
		s.Tasks = s.Tasks[:30]
	}
	sortTasks(s.Tasks)
}

// sortTasks puts running tasks first, then queued ones, then finished ones, newest first, as the server does.
func sortTasks(ts []tui.Task) {
	rank := func(t tui.Task) int {
		switch t.State {
		case tui.Active:
			return 0
		case tui.Queued:
			return 1
		}
		return 2
	}
	for i := 1; i < len(ts); i++ {
		for j := i; j > 0; j-- {
			a, b := ts[j-1], ts[j]
			if rank(a) < rank(b) || rank(a) == rank(b) && (rank(a) < 2 || !a.Finished.Before(b.Finished)) {
				break
			}
			ts[j-1], ts[j] = b, a
		}
	}
}

func resultOf(t tui.Task) []tui.Count {
	switch t.Type {
	case "sync":
		return []tui.Count{{Key: "saved", N: t.Total}}
	case "index":
		return []tui.Count{{Key: "posts", N: t.Total}, {Key: "files", N: t.Total * 3}}
	case "model-download":
		return []tui.Count{{Key: "bytes", N: t.Total}}
	}
	return []tui.Count{{Key: "files", N: t.Total}}
}

// logLine adds a made-up line to the log, now and then a warning or an error.
func (a *app) logLine(at time.Time, quiet bool) {
	type line struct {
		level  slog.Level
		module string
		msg    string
		kv     []string
	}
	post := fmt.Sprintf("%d", 8_000_000+a.rnd.IntN(999_999))
	lines := []line{
		{slog.LevelInfo, "sync", "Saved post", []string{"post", post, "author", authors[a.rnd.IntN(3)], "files", fmt.Sprint(1 + a.rnd.IntN(9))}},
		{slog.LevelInfo, "sync", "Saved post", []string{"post", post, "author", authors[a.rnd.IntN(3)], "files", fmt.Sprint(1 + a.rnd.IntN(9))}},
		{slog.LevelDebug, "http", "GET /api/home 200", []string{"ms", fmt.Sprint(3 + a.rnd.IntN(40)), "from", "192.168.1.31"}},
		{slog.LevelDebug, "http", "GET /media/thumbs/01JH8R2N4K.webp 200", []string{"ms", fmt.Sprint(1 + a.rnd.IntN(9))}},
		{slog.LevelInfo, "index", "Indexed a batch of posts", []string{"posts", fmt.Sprint(4 + a.rnd.IntN(8)), "ms", fmt.Sprint(700 + a.rnd.IntN(500))}},
		{slog.LevelInfo, "connect", "Session refreshed", []string{"platform", "Fanbox"}},
		{slog.LevelWarn, "sync", "Fanbox limits requests; waiting before the next one", []string{"wait", "40s", "task", "01JH8R2N4KQX"}},
		{slog.LevelError, "sync", "A download failed after three tries and the post was skipped. The platform answered with a server error each time, so it will be tried again on the next sync.", []string{"post", post, "status", "502"}},
		{slog.LevelInfo, "http", "Signed in from another device", []string{"from", "192.168.1.31"}},
	}
	l := lines[a.rnd.IntN(len(lines))]
	if quiet && l.level == slog.LevelError {
		l = lines[0]
	}
	a.mu.Lock()
	a.seq++
	e := tui.LogEntry{Seq: a.seq, Time: at, Level: l.level, Module: l.module, Message: l.msg}
	for i := 0; i+1 < len(l.kv); i += 2 {
		e.Attrs = append(e.Attrs, tui.Attr{Key: l.kv[i], Value: l.kv[i+1]})
	}
	a.log = append(a.log, e)
	a.mu.Unlock()
	a.signal()
}
