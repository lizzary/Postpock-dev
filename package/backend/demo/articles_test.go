package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"postpock/internal/connect"
	"postpock/internal/syncing"
)

func TestXArticleChoices(t *testing.T) {
	authors := []author{{ID: "11", Handle: "One"}, {ID: "22", Handle: "Two"}}
	for _, key := range []string{"2", "@tWO"} {
		if a, err := selectAuthor(authors, key); err != nil || a.ID != "22" {
			t.Fatalf("author %q: %+v %v", key, a, err)
		}
	}
	for _, key := range []string{"", "0", "-1", "3", "@other"} {
		if _, err := selectAuthor(authors, key); err == nil {
			t.Fatalf("accepted %q", key)
		}
	}
	now := time.Date(2026, 1, 2, 0, 1, 0, 0, time.Local)
	for key, want := range map[string]string{"": "2025-12-04", "30": "2025-12-04", "7": "2025-12-27", "all": "", "since": ""} {
		scope, err := checkScope(key, now)
		if err != nil || scope.SinceLastSync != (key == "since") || (scope.From == nil) != (want == "") || scope.From != nil && *scope.From != want {
			t.Errorf("scope %q: %+v %v", key, scope, err)
		}
	}
	if _, err := checkScope("typo", now); err == nil {
		t.Fatal("invalid scope silently accepted")
	}
	list := []syncing.Item{
		{RemoteID: "1", Status: "unsynced"}, {RemoteID: "2", Status: "synced"}, {RemoteID: "3", Status: "updated"},
		{RemoteID: "4", Status: "unavailable"}, {RemoteID: "5", Status: "updated", LocalModified: true}, {RemoteID: "6", Status: "unsynced", Ignored: true},
	}
	selected, err := selections("author", list, []string{"3", "1"})
	if err != nil || len(selected) != 2 || selected[0].RemoteID != "3" || selected[1].AuthorID != "author" || selected[0].Overwrite {
		t.Fatalf("%+v %v", selected, err)
	}
	for _, ids := range [][]string{nil, {"1", "1"}, {"2"}, {"1", "4"}, {"5"}, {"6"}, {"7"}} {
		if got, err := selections("author", list, ids); err == nil || got != nil {
			t.Errorf("accepted %v", ids)
		}
	}
}

func TestXArticleSessionRejectsChangedLogin(t *testing.T) {
	s := testStore(t)
	row := snapshot{Platform: "x", Account: account{ID: "42"}, State: []byte("{}")}
	if err := s.save(row, nil); err != nil {
		t.Fatal(err)
	}
	prev, err := s.load("x")
	if err != nil {
		t.Fatal(err)
	}
	session := articleSession{store: s, previous: prev}
	if err = session.current(t.Context()); err != nil {
		t.Fatal(err)
	}
	row.Account.ID = "43"
	if err = s.save(row, nil); err != nil {
		t.Fatal(err)
	}
	if err = session.current(t.Context()); !errors.Is(err, connect.ErrConflict) {
		t.Fatal("stale session accepted")
	}
	dir := t.TempDir()
	if articleDir(dir, "42") == articleDir(dir, "43") {
		t.Fatal("different accounts sharing library")
	}
	if err = (console{store: s, dir: dir}).articles(t.Context(), "check", []string{"1"}); err == nil || !strings.Contains(err.Error(), "名单为空") {
		t.Fatalf("empty roster: %v", err)
	}
}
