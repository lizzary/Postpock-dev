package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	pw "github.com/mxschmitt/playwright-go"
)

func testStore(t *testing.T) *store {
	t.Helper()
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestIsolatedEncryptedSnapshots(t *testing.T) {
	s := testStore(t)
	for _, site := range platforms {
		next := snapshot{Platform: site.id, Account: account{ID: "991", Name: site.label + " test person"},
			Authors: []author{{ID: "188", Name: "an author"}}, State: json.RawMessage(`{"cookies":[{"name":"fixture","value":"fake-session-marker"}]}`)}
		if err := s.save(next, nil); err != nil {
			t.Fatal(err)
		}
		var payload []byte
		if err := s.QueryRow("SELECT payload FROM connections WHERE platform=?", site.id).Scan(&payload); err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"test person", "an author", "fake-session-marker"} {
			if bytes.Contains(payload, []byte(secret)) {
				t.Fatal("unencrypted data in database")
			}
		}
		got, err := s.load(site.id)
		if err != nil || got == nil || got.Account != next.Account || len(got.Authors) != 1 || !bytes.Equal(got.State, next.State) {
			t.Fatalf("failed to reload %s: %v", site.id, err)
		}
	}
	x, err := s.load("x")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.disconnect("x"); err != nil {
		t.Fatal(err)
	}
	if err := s.save(x.snapshot, x); err == nil {
		t.Fatal("stale refresh overwrote disconnect")
	}
	if row, err := s.load("x"); err != nil || row != nil {
		t.Fatal("disconnected row remains")
	}
	if row, err := s.load("fanbox"); err != nil || row == nil {
		t.Fatal("Fanbox missing after X disconnect")
	}
}

func TestSiteIsolation(t *testing.T) {
	state := &pw.StorageState{
		Cookies: []pw.Cookie{{Domain: ".fanbox.cc", Name: "keep"}, {Domain: "evilfanbox.cc", Name: "other"}, {Domain: ".x.com", Name: "other"}},
		Origins: []pw.Origin{{Origin: "https://www.fanbox.cc"}, {Origin: "https://accounts.example.org"}, {Origin: "http://fanbox.cc"}},
	}
	data, err := scopedState(platforms[0], state)
	if err != nil {
		t.Fatal(err)
	}
	var filtered pw.OptionalStorageState
	if err := json.Unmarshal(data, &filtered); err != nil || len(filtered.Cookies) != 1 || filtered.Cookies[0].Name != "keep" || len(filtered.Origins) != 1 {
		t.Fatal("unrelated origins or cookies retained")
	}
	args := (browser{}).loginArgs("isolated-folder", platforms[0].loginURL)
	if args[0] != "--user-data-dir=isolated-folder" || strings.Contains(strings.Join(args, " "), "remote-debugging") {
		t.Fatal("manual login must use its own ordinary browser")
	}
}

func TestFanboxLists(t *testing.T) {
	calls := 0
	list, err := fanboxAuthors(t.Context(), func(target string) (json.RawMessage, error) {
		calls++
		switch target {
		case "https://api.fanbox.cc/creator.listFollowing":
			return json.RawMessage(`{"creators":[{"creatorId":"both","user":{"name":"A"}}],"nextUrl":"https://api.fanbox.cc/creator.listFollowing?page=2"}`), nil
		case "https://api.fanbox.cc/creator.listFollowing?page=2":
			return json.RawMessage(`[{"creatorId":"follow"}]`), nil
		case "https://api.fanbox.cc/plan.listSupporting":
			return json.RawMessage(`{"plans":[{"creatorId":"both","title":"not an author name"},{"creatorId":"support","user":{"name":"B"}},{"creatorId":"support"}]}`), nil
		default:
			return nil, errors.New("unexpected URL")
		}
	}, t.Logf)
	if err != nil || calls != 3 || len(list) != 3 || list[0].Name != "A" || !list[0].Following || !list[0].Supporting ||
		list[1].Supporting || list[2].Following || list[2].Name != "B" {
		t.Fatalf("unexpected authors: %#v, %v", list, err)
	}
}

func TestBadFanboxList(t *testing.T) {
	for _, raw := range []string{
		`{}`, `null`, `{"creators":[{}]}`,
		`{"creators":[],"nextUrl":"https://example.org/creator.listFollowing"}`,
		`{"creators":[],"nextUrl":"https://api.fanbox.cc/plan.listSupporting"}`,
		`{"creators":[],"nextUrl":"https://api.fanbox.cc/creator.listFollowing"}`,
	} {
		count := 0
		list, err := fanboxAuthors(t.Context(), func(target string) (json.RawMessage, error) {
			count++
			if count > 1 {
				t.Fatal("unexpected additional request", target)
			}
			return json.RawMessage(raw), nil
		}, t.Logf)
		if err == nil || list != nil || count != 1 {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestXFollowing(t *testing.T) {
	var response xPayload
	raw := `{"data":{"user":{"result":{"timeline_v2":{"timeline":{"instructions":[{"type":"TimelineAddEntries","entries":[
		{"entryId":"user-12","content":{"itemContent":{"user_results":{"result":{"rest_id":"12","legacy":{"screen_name":"abc","name":"A"}}}}}},
		{"content":{"items":[{"item":{"itemContent":{"user_results":{"result":{"rest_id":"13","core":{"screen_name":"def","name":"D"}}}}}}]}},
		{"content":{"itemContent":{"user_results":{"result":{"__typename":"UserUnavailable"}}}}},
		{"content":{"cursorType":"Bottom","value":"next-page"}}
	]}]}}}}}}`
	if err := json.Unmarshal([]byte(raw), &response); err != nil {
		t.Fatal(err)
	}
	batch, err := response.following()
	if err != nil || batch.end || batch.cursor != "next-page" || len(batch.users) != 2 || batch.users[1].Name != "D" || batch.unavailable != 1 {
		t.Fatalf("bad batch %+v, %v", batch, err)
	}
	if _, err := new(xPayload).following(); err == nil {
		t.Fatal("unrecognized response counted as empty list")
	}
}

func TestXFollowingOwner(t *testing.T) {
	me := account{ID: "42", Name: "@Tester"}
	var data xPayload
	data.Data.ByName.Result.NodeID = "VXNlcjo0Mg==" // User:42
	for _, vars := range []xVariables{{ScreenName: "tester"}, {UserID: "42"}} {
		if id, err := data.followingOwner(me, vars); err != nil || id != me.ID {
			t.Fatalf("correct owner not recognized: %q, %v", id, err)
		}
	}
	for _, vars := range []xVariables{{ScreenName: "other"}, {UserID: "123"}, {}} {
		if _, err := data.followingOwner(me, vars); err == nil {
			t.Fatal("accepted mismatching or missing identity")
		}
	}
	for _, node := range []string{"", "VXNlcjo0Mw==", "UG9zdDo0Mg==", "VXNlcjphYmM="} {
		data.Data.ByName.Result.NodeID = node
		if _, err := data.followingOwner(me, xVariables{ScreenName: "tester"}); err == nil {
			t.Fatal("accepted invalid or inconsistent user node")
		}
	}
}

func TestXRequiresPaginationEvidence(t *testing.T) {
	for _, tc := range []struct {
		instructions string
		empty        bool
	}{
		{`[{"__typename":"TimelineTerminateTimeline","direction":"Bottom"}]`, true},
		{`[{"__typename":"TimelineTerminateTimeline","direction":"Top"},{"entries":[]}]`, false},
		{`[{"entries":[{"entry_id":"user-1","content":{}},{"content":{"cursor_type":"Bottom","value":"0|end"}}]}]`, false},
	} {
		var payload xPayload
		raw := `{"data":{"user_result_by_screen_name":{"result":{"following_timeline":{"timeline":{"instructions":` + tc.instructions + `}}}}}}`
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			t.Fatal(err)
		}
		batch, err := payload.following()
		if tc.empty && (err != nil || !batch.end || len(batch.users) != 0) || !tc.empty && err == nil {
			t.Fatalf("unexpected result for %s: %+v, %v", tc.instructions, batch, err)
		}
	}
}

func TestErrorsAndCancellation(t *testing.T) {
	for _, tc := range []struct {
		code int
		want error
	}{{401, errSignedOut}, {403, errChallenge}, {429, errRateLimit}} {
		if !errors.Is(statusError(tc.code), tc.want) {
			t.Fatalf("bad handling for %d", tc.code)
		}
	}
	for _, s := range []string{"q\n", ""} {
		c := console{lines: readInput(strings.NewReader(s))}
		if c.confirm(context.Background()) == nil {
			t.Fatal("cancel interpreted as login")
		}
	}
	if clean("a\x1b\nb") != "a  b" {
		t.Fatal("unsafe output")
	}
}

func TestNavigationErrorsHideURLs(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{nil, "主文档"},
		{pw.ErrTimeout, "超时"},
		{pw.ErrTargetClosed, "已关闭"},
		{errors.New("net::ERR_TUNNEL_CONNECTION_FAILED"), "net::ERR_TUNNEL_CONNECTION_FAILED"},
		{errors.New("unknown"), "页面导航"},
	} {
		err := tc.err
		if err != nil {
			err = fmt.Errorf("Frame.Goto https://x.com/private/following?secret=hidden: %w", err)
		}
		got := navigationError(err).Error()
		if !strings.Contains(got, tc.want) || strings.Contains(got, "private") || strings.Contains(got, "secret") {
			t.Errorf("unexpected navigation error %q", got)
		}
	}
}
