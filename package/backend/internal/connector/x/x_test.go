package x

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"testing"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connector/internal/site"
)

func TestFollowingOwnership(t *testing.T) {
	me := site.Account{ID: "42", Handle: "Tester"}
	p := new(payload)
	p.Data.User.Result = &user{ID: "42"}
	p.Data.ByName.Result = &user{Node: "VXNlcjo0Mg=="}
	for _, v := range []variables{{UserID: "42"}, {ScreenName: "tester"}} {
		if _, id, err := p.owner(me, v); err != nil || id != "42" {
			t.Fatalf("owner: %q %v", id, err)
		}
	}
	for _, v := range []variables{{}, {ScreenName: "other"}, {UserID: "43"}, {UserID: "43", ScreenName: "tester"}} {
		if _, _, err := p.owner(me, v); err == nil {
			t.Errorf("accepted %+v", v)
		}
	}
	for _, node := range []string{"", "VXNlcjo0Mw==", "UG9zdDo0Mg==", "VXNlcjphYmM="} {
		p.Data.ByName.Result.Node = node
		if _, _, err := p.owner(me, variables{ScreenName: "tester"}); err == nil {
			t.Errorf("accepted node %s", node)
		}
	}
}

func TestFollowingStructure(t *testing.T) {
	for _, ins := range []string{
		`[]`,
		`[{"__typename":"TimelineTerminateTimeline","direction":"Top"},{"entries":[]}]`,
		`[{"entries":[{"entry_id":"user-1","content":{}},{"content":{"cursorType":"Bottom","value":"0|done"}}]}]`,
		`[{"entries":[{"content":{"cursor_type":"Bottom","value":""}}]}]`,
		`[{"entries":[{"content":{"itemContent":{"user_results":{"result":{"rest_id":"1"}}}}}],"type":"TimelineTerminateTimeline","direction":"Bottom"}]`,
	} {
		var u user
		if err := json.Unmarshal([]byte(`{"timeline":{"instructions":`+ins+`}}`), &u); err != nil {
			t.Fatal(err)
		}
		if _, err := u.following(); !errors.Is(err, site.ErrIncomplete) {
			t.Errorf("accepted %s", ins)
		}
	}
	var u user
	if err := json.Unmarshal([]byte(`{"following_timeline":{"timeline":{"instructions":[{"__typename":"TimelineTerminateTimeline","direction":"Bottom"}]}}}`), &u); err != nil {
		t.Fatal(err)
	}
	if b, err := u.following(); err != nil || !b.end || len(b.users) != 0 {
		t.Fatalf("empty: %+v, %v", b, err)
	}
}

type fakeResponse struct {
	pw.Response
	rawURL, body string
}

func (r fakeResponse) URL() string          { return r.rawURL }
func (r fakeResponse) JSON(value any) error { return json.Unmarshal([]byte(r.body), value) }
func (r fakeResponse) Status() int          { return 200 }

func pageEvent(cursor, next string, entries string) response {
	raw := home + "i/api/graphql/fixture/Following?variables=" + url.QueryEscape(fmt.Sprintf(`{"userId":"42","cursor":"%s"}`, cursor))
	body := fmt.Sprintf(`{"data":{"user":{"result":{"rest_id":"42","timeline_v2":{"timeline":{"instructions":[{"entries":[%s
		{"content":{"cursorType":"Bottom","value":"%s"}}]}]}}}}}}`, entries, next)
	return response{op: "Following", res: fakeResponse{rawURL: raw, body: body}}
}

func TestFollowingBoundaries(t *testing.T) {
	first := pageEvent("", "more", `{"entryId":"user-12","content":{"itemContent":{"user_results":{"result":{"rest_id":"12","legacy":{"screen_name":"alice","name":"Alice","profile_image_url_https":"https://pbs.twimg.com/a.jpg"}}}}}},`)
	last := pageEvent("more", "-1|end", `{"content":{"items":[
		{"item":{"itemContent":{"user_results":{"result":{"rest_id":"12","core":{"screen_name":"alice"}}}}}},
		{"item":{"itemContent":{"user_results":{"result":{"rest_id":"13","core":{"screen_name":"bob"}}}}}},
		{"item":{"itemContent":{"user_results":{"result":{"__typename":"UserUnavailable"}}}}}
	]}},`)
	for _, tc := range []struct {
		events []response
		want   error
	}{
		{[]response{first, last}, nil},
		{[]response{last}, site.ErrIncomplete},
		{[]response{first, first}, site.ErrIncomplete},
		{[]response{first, pageEvent("more", "more", "")}, site.ErrIncomplete},
		{[]response{first, {res: fakeResponse{body: `{"errors":[{"code":88}]}`}}}, site.ErrRateLimited},
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		s := stream{events: make(chan response, len(tc.events))}
		for _, e := range tc.events {
			s.events <- e
		}
		me := site.Account{Handle: "tester"}
		var counts []int
		got, err := collect(ctx, s, &me, func(n int) { counts = append(counts, n) }, func() error { return nil })
		cancel()
		if !errors.Is(err, tc.want) {
			t.Fatalf("expected %v, got %v", tc.want, err)
		}
		if err != nil {
			if me.ID != "" || got != nil {
				t.Fatal("partial state returned")
			}
			continue
		}
		if me.ID != "42" || len(got) != 2 || !slices.Equal(counts, []int{1, 2}) || got[0].AvatarURL != "https://pbs.twimg.com/a.jpg" ||
			!got[1].Following || got[1].Handle != "bob" || got[1].StableID() != "13" {
			t.Fatalf("authors %+v, counts %v, me %+v", got, counts, me)
		}
	}
}

func TestProfileAndErrors(t *testing.T) {
	var p payload
	if err := json.Unmarshal([]byte(`{"data":{"user_result_by_screen_name":{"result":{
		"id":"VXNlcjo0Mg==","core":{"name":"Alice","screen_name":"alice"},"avatar":{"image_url":"https://pbs.twimg.com/a.jpg"},
		"profile_bio":{"description":"Bio"},"legacy":{"profile_banner_url":"https://pbs.twimg.com/b.jpg"}}}}}`), &p); err != nil {
		t.Fatal(err)
	}
	if a, err := p.profile("alice"); err != nil || a.ID != "42" || a.Name != "Alice" || a.Handle != "alice" || a.HeaderURL == "" || a.AvatarURL == "" || a.Bio != "Bio" {
		t.Fatalf("%+v %v", a, err)
	}
	if _, err := p.profile("other"); err == nil {
		t.Fatal("accepted profile for a different handle")
	}
	for code, want := range map[int]error{89: site.ErrSignedOut, 88: site.ErrRateLimited, 326: site.ErrChallenge, 999: site.ErrIncomplete} {
		p.Errors = []struct{ Code int }{{Code: code}}
		if !errors.Is(p.check(), want) {
			t.Errorf("unexpected error for %d", code)
		}
	}
}

func TestUserByScreenNameProfile(t *testing.T) {
	var p payload
	if err := json.Unmarshal([]byte(`{"data":{"user":{"result":{
		"rest_id":"42","core":{"name":"Alice","screen_name":"artist"},
		"avatar":{"image_url":"https://pbs.twimg.com/profile_images/example.jpg"},
		"banner":{"image_url":"https://pbs.twimg.com/profile_banners/example?size=normal"},
		"profile_bio":{"description":"Bio"}}}}}`), &p); err != nil {
		t.Fatal(err)
	}
	a, err := p.profile("Artist")
	if err != nil || a.ID != "42" || a.HeaderURL != "https://pbs.twimg.com/profile_banners/example" || a.AvatarURL == "" || a.Bio != "Bio" {
		t.Fatalf("profile: %+v, %v", a, err)
	}
}
