package fanbox

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"postpock/internal/connector/internal/site"
)

func TestBothLists(t *testing.T) {
	responses := map[string]string{
		api + following:             `{"creators":[{"creatorId":"a","user":{"userId":"81","name":"Alice","iconUrl":"https://i.pximg.net/a.jpg?private"}}],"nextUrl":"https://api.fanbox.cc/creator.listFollowing?page=2"}`,
		api + following + "?page=2": `[{"creatorId":"b"},{"creatorId":"a"}]`,
		api + supporting:            `{"plans":[{"creatorId":"a","title":"Plan title"},{"creatorId":"b","user":{"userId":92,"name":"Bob"}},{"creatorId":"c"},{"creatorId":"c"}]}`,
	}
	var counts []int
	got, err := authors(t.Context(), func(target string) (json.RawMessage, error) {
		return json.RawMessage(responses[target]), nil
	}, func(n int) { counts = append(counts, n) })
	if err != nil || len(got) != 3 || !slices.Equal(counts, []int{1, 2, 3}) {
		t.Fatalf("got %+v counts %v error %v", got, counts, err)
	}
	if !got[0].Following || !got[0].Supporting || got[0].Name != "Alice" || got[0].StableID() != "81" ||
		got[0].AvatarURL != "https://i.pximg.net/a.jpg" || got[1].StableID() != "92" || got[1].Name != "Bob" ||
		got[2].Following || !got[2].Supporting || got[2].StableID() != "" || got[2].ID != "creator:c" {
		t.Fatalf("wrong relations or IDs: %+v", got)
	}
}

func TestListCompletion(t *testing.T) {
	for _, raw := range []string{
		`null`, `{}`, `{"plans":[]}`, `{"creators":null}`, `{"creators":[{}]}`,
		`{"creators":[{"creatorId":"a","user":{"userId":"1"}},{"creatorId":"a","user":{"userId":2}}]}`,
		`{"creators":[],"nextUrl":"https://api.fanbox.cc/creator.listFollowing"}`,
		`{"creators":[],"nextUrl":"https://api.fanbox.cc/plan.listSupporting"}`,
		`{"creators":[],"nextUrl":"https://evil.test/creator.listFollowing"}`,
		`{"creators":[],"nextUrl":"https://api.fanbox.cc@evil.test/creator.listFollowing"}`,
		`{"creators":[],"nextUrl":"https://api.fanbox.cc/creator.listFollowing#x"}`,
	} {
		calls := 0
		got, err := authors(t.Context(), func(string) (json.RawMessage, error) { calls++; return json.RawMessage(raw), nil }, nil)
		if got != nil || !errors.Is(err, site.ErrIncomplete) || calls != 1 {
			t.Errorf("accepted %s: got=%v err=%v calls=%d", raw, got, err, calls)
		}
	}
	got, err := authors(t.Context(), func(string) (json.RawMessage, error) { return json.RawMessage(`{"items":[]}`), nil }, nil)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("complete empty list: %+v, %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	got, err = authors(ctx, func(string) (json.RawMessage, error) { return json.RawMessage(`[{"creatorId":"abc"}]`), nil }, func(int) { cancel() })
	if got != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("partial result after cancellation")
	}
}

func TestProfile(t *testing.T) {
	for _, raw := range []string{
		`{"creator":null,"creatorId":"a","user":{"userId":"18"}}`,
		`{"creator":{"creatorId":"a","user":{"userId":-1}}}`,
		`{"creatorId":"a","user":{"userId":"1e3"}}`,
	} {
		if _, err := parseProfile([]byte(raw), "a"); !errors.Is(err, site.ErrIncomplete) {
			t.Fatal("invalid profile accepted")
		}
	}
	data := `{"creatorId":"a","description":"bio","user":{"userId":"10","name":"Alice","iconUrl":"javascript:evil"},"coverImageUrl":"https://downloads.fanbox.cc/cover.jpg"}`
	for _, body := range []string{data, `{"creator":` + data + `}`} {
		p, err := parseProfile([]byte(body), "a")
		if err != nil || p.ID != "10" || p.Name != "Alice" || p.Bio != "bio" || p.AvatarURL != "" || p.HeaderURL == "" || p.URL != home+"@a" {
			t.Fatalf("profile: %+v, %v", p, err)
		}
		if _, err := parseProfile([]byte(body), "other"); err == nil {
			t.Fatal("returned wrong author")
		}
	}
}
