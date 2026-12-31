package x

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"postpock/internal/connector/internal/site"
)

type postResponse struct {
	fakeResponse
	status  int
	headers map[string]string
}

func (r postResponse) Status() int                { return r.status }
func (r postResponse) Headers() map[string]string { return r.headers }

func postEntry(raw string) string {
	var post struct {
		ID string `json:"rest_id"`
	}
	if err := json.Unmarshal([]byte(raw), &post); err != nil {
		panic(err)
	}
	return `{"entryId":"tweet-` + post.ID + `","content":{"itemContent":{"tweet_results":{"result":` + raw + `}}}}`
}

func timelineFixture(entries, next string) string {
	return `{"data":{"user":{"result":{"rest_id":"42","timeline_v2":{"timeline":{"instructions":[{"type":"TimelineAddEntries","entries":[` + entries +
		`{"content":{"cursorType":"Bottom","value":"` + next + `"}}]}]}}}}}}`
}

func timelineEvent(cursor, next, entries string) response {
	raw := home + "i/api/graphql/example/UserTweets?variables=" + url.QueryEscape(`{"userId":"42","cursor":"`+cursor+`"}`)
	return response{"UserTweets", postResponse{fakeResponse{rawURL: raw, body: timelineFixture(entries, next)}, 200, nil}}
}

func TestTimelineDiagnosticsDoNotExposeRequestData(t *testing.T) {
	for _, tc := range []struct {
		event response
		want  string
	}{
		{timelineEvent("private-cursor", "0|end", ""), "不连续"},
		{timelineEvent("", "private-cursor", `{"entryId":"tweet-123","content":{}},`), "结束标记"},
	} {
		s := stream{events: make(chan response, 1)}
		s.events <- tc.event
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		err := collectPosts(ctx, s, nil, poster, "", &site.Limiter{}, nil, nil)
		cancel()
		if !errors.Is(err, site.ErrIncomplete) || !strings.Contains(err.Error(), tc.want) ||
			strings.Contains(err.Error(), "private-cursor") || strings.Contains(err.Error(), "https://") {
			t.Fatalf("unexpected diagnostic: %v", err)
		}
	}
}

func TestTimelineFiltersAndPagination(t *testing.T) {
	first := timelineEvent("", "more", strings.Join([]string{
		postEntry(rawTweet("101", "first", "")),
		postEntry(rawTweet("102", "reply", `,"in_reply_to_status_id_str":"1","in_reply_to_user_id_str":"321"`)),
		postEntry(rawTweet("107", "reply without a parent", `,"in_reply_to_user_id_str":"321"`)),
		postEntry(rawTweet("103", "repost", `,"retweeted_status_result":{"result":{}}`)),
		postEntry(strings.Replace(rawTweet("104", "stranger", ""), `"42"`, `"321"`, 1)),
		postEntry(`{"__typename":"TweetTombstone","reason":"Deleted"}`),
		`{"entryId":"promoted-tweet-105","content":{"itemContent":{"tweet_results":{"result":` + rawTweet("105", "ad", "") + `}}}}`,
		"",
	}, ","))
	thread := rawTweet("106", "continued", `,"in_reply_to_status_id_str":"101","in_reply_to_user_id_str":"42"`)
	last := timelineEvent("more", "0|done", `{"entryId":"profile-conversation-106","content":{"items":[{"item":{"itemContent":{"tweet_results":{
 "result":{"__typename":"TweetWithVisibilityResults","tweet":`+thread+`}}}}}]}},`)
	wrong := timelineEvent("", "0|done", "")
	res := wrong.res.(postResponse)
	res.body = strings.Replace(res.body, `"42"`, `"41"`, 1)
	wrong.res = res
	for _, tc := range []struct {
		events []response
		want   error
	}{
		{[]response{first, last}, nil},
		{[]response{wrong}, site.ErrIncomplete},
		{[]response{first, first}, site.ErrIncomplete},
		{[]response{last}, site.ErrIncomplete},
		{[]response{first, timelineEvent("more", "more", "")}, site.ErrIncomplete},
		{[]response{timelineEvent("", "0|done", `{"entryId":"tweet-1","content":{"itemContent":{"newUnknownShape":1}}},`)}, site.ErrIncomplete},
		{[]response{timelineEvent("", "0|done", postEntry(`{"__typename":"UnknownTweetType"}`)+",")}, site.ErrIncomplete},
	} {
		s := stream{events: make(chan response, len(tc.events))}
		for _, e := range tc.events {
			s.events <- e
		}
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		var ids []string
		err := collectPosts(ctx, s, nil, poster, "", &site.Limiter{}, func(ts []*tweet) (bool, error) {
			for _, post := range ts {
				ids = append(ids, post.ID)
			}
			return false, nil
		}, func() error { return nil })
		cancel()
		if !errors.Is(err, tc.want) || (tc.want == nil && !slices.Equal(ids, []string{"101", "106"})) {
			t.Fatalf("IDs %v err %v expected %v", ids, err, tc.want)
		}
	}
}

func TestTimelinePublicationRange(t *testing.T) {
	from := time.Date(2025, time.November, 11, 15, 43, 21, 0, time.UTC)
	span := site.PostRange{From: from, Until: from.Add(time.Second)}
	older := func(id string) string {
		return strings.Replace(rawTweet(id, "old", ""), "15:43:21", "15:43:20", 1)
	}
	pin := timelineEvent("", "a", "")
	res := pin.res.(postResponse)
	res.body = strings.Replace(res.body, `"instructions":[`, `"instructions":[{"__typename":"TimelinePinEntry","entry":`+postEntry(older("100"))+`},`, 1)
	pin.res = res
	repost := rawTweet("101", "repost", `,"retweeted_status_id_str":"10"`)
	newer := strings.Replace(rawTweet("102", "new", ""), "15:43:21", "15:43:22", 1)
	child := rawTweet("104", "reply", `,"in_reply_to_status_id_str":"103","in_reply_to_user_id_str":"42"`)
	thread := `{"entryId":"profile-conversation-104","content":{"items":[` + postEntry(older("103")) + "," + postEntry(child) + `]}},`
	duplicate := `{"rest_id":"104","legacy":{"user_id_str":"42"}}`
	events := []response{
		pin,
		timelineEvent("a", "b", postEntry(repost)+","),
		timelineEvent("b", "c", postEntry(newer)+","),
		timelineEvent("c", "d", thread),
		timelineEvent("d", "e", postEntry(duplicate)+","+postEntry(rawTweet("105", "first", ""))+","),
		timelineEvent("e", "f", postEntry(older("106"))+","),
		timelineEvent("f", "0|done", ""),
	}
	s := stream{events: make(chan response, len(events))}
	for _, e := range events {
		s.events <- e
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	var counts []int
	list, err := listPosts(poster, span, func(n int) { counts = append(counts, n) }, func(visit visitPage) error {
		return collectPosts(ctx, s, nil, poster, "", &site.Limiter{}, visit, func() error { return nil })
	})
	if err != nil || len(list) != 2 || list[0].ID != "104" || list[1].ID != "105" ||
		!slices.Equal(counts, []int{0, 0, 0, 1, 2, 2}) || len(s.events) != 1 {
		t.Fatalf("posts=%+v counts=%v remaining=%d err=%v", list, counts, len(s.events), err)
	}
}

func TestRateAndPlatformErrors(t *testing.T) {
	future := time.Now().Add(20 * time.Minute).Truncate(time.Second)
	reset := strconv.FormatInt(future.Unix(), 10)
	for _, tc := range []struct {
		status  int
		body    string
		headers map[string]string
		want    error
		blocked bool
	}{
		{401, "", nil, site.ErrSignedOut, false},
		{403, "", nil, site.ErrChallenge, false},
		{404, "", nil, site.ErrGone, false},
		{429, "", nil, site.ErrRateLimited, false},
		{429, "", map[string]string{"retry-after": "1200"}, reload, true},
		{500, "", nil, site.ErrNetwork, false},
		{200, `{"errors":[{"code":88}]}`, map[string]string{"x-rate-limit-reset": reset}, reload, true},
		{200, `{"errors":[{"code":144}]}`, nil, site.ErrGone, false},
		{200, `{"errors":[{"code":179}]}`, nil, site.ErrNoAccess, false},
		{200, "{}", map[string]string{"x-rate-limit-remaining": "0", "x-rate-limit-reset": reset}, nil, true},
		{200, "{}", map[string]string{"x-rate-limit-remaining": "12", "x-rate-limit-reset": reset}, nil, false},
	} {
		limit := &site.Limiter{}
		e := response{res: postResponse{fakeResponse{body: tc.body}, tc.status, tc.headers}}
		if _, err := e.content(limit); !errors.Is(err, tc.want) {
			t.Fatalf("status %d got %v want %v", tc.status, err, tc.want)
		}
		var limited *site.RateLimitError
		if err := limit.Wait(t.Context()); errors.As(err, &limited) != tc.blocked || limited != nil && limited.ResumeAt.Before(future) {
			t.Fatalf("wrong rate reset %v", err)
		}
	}
}

func TestTimelineWithScreenNameAndCursorOnlyEnd(t *testing.T) {
	var p payload
	const fixture = `{"data":{"user_result_by_screen_name":{"result":{"id":"VXNlcjo0Mg==","posts_timeline":{"timeline":{"instructions":[
	 {"__typename":"TimelineAddEntries","entries":[{"entry_id":"tweet-101","content":{"item_content":{"tweet_results":{"result":`
	raw := fixture + rawTweet("101", "first", "") + `}}}},{"content":{"cursor_type":"Bottom","value":"next"}}]}]}}}}}}`
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	u, _, err := p.owner(site.Account{ID: "42", Handle: "artist"}, variables{ScreenName: "artist"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := u.postsTimeline().posts("42", "")
	if err != nil || len(b.tweets) != 1 || b.cursor != "next" || b.last {
		t.Fatalf("%+v %v", b, err)
	}
	last, err := timelineEvent("next", "opaque", `{"content":{"cursorType":"Top","value":"opaque"}},`).read()
	if err != nil {
		t.Fatal(err)
	}
	b, err = last.Data.User.Result.postsTimeline().posts("42", "")
	if err != nil || !b.last || len(b.tweets) != 0 {
		t.Fatalf("%+v %v", b, err)
	}
}

func TestBatchPageCutoff(t *testing.T) {
	span := site.PostRange{From: time.Date(2025, 11, 11, 15, 43, 21, 0, time.UTC)}
	old := &tweet{Legacy: &tweetFields{Created: span.From.Add(-time.Second).Format(time.RubyDate)}}
	boundary := &tweet{Legacy: &tweetFields{Created: span.From.Format(time.RubyDate)}}
	unknown := &tweet{Legacy: &tweetFields{}}
	if !olderPage(span, []*tweet{old}, nil) || olderPage(site.PostRange{}, []*tweet{old}, nil) ||
		olderPage(span, []*tweet{old, boundary}, nil) || olderPage(span, []*tweet{old, unknown}, nil) {
		t.Fatal("only stop when every ordinary tweet is known to predate the lower bound")
	}
}

func TestBatchCacheAndCancellation(t *testing.T) {
	b := (Platform{}).OpenBatch(poster, []string{"101", "101"}, site.PostRange{}).(*tweetBatch)
	p := timelineEvent("", "0|done", postEntry(rawTweet("101", "cached", ""))+",")
	data, err := p.read()
	if err != nil {
		t.Fatal(err)
	}
	posts, err := data.Data.User.Result.postsTimeline().posts(poster.ID, "")
	if err != nil || len(posts.tweets) != 1 {
		t.Fatalf("posts %+v: %v", posts, err)
	}
	b.selected["101"] = posts.tweets[0]
	delete(b.pending, "101")
	var group sync.WaitGroup
	for i := 0; i < 8; i++ {
		group.Go(func() {
			d, err := b.Read(t.Context(), nil, "101", &site.Limiter{})
			if err != nil || d.Title != "cached" {
				t.Errorf("cached draft %+v %v", d, err)
			}
		})
	}
	group.Wait()
	if _, err := b.Read(t.Context(), nil, "102", &site.Limiter{}); !errors.Is(err, site.ErrIncomplete) {
		t.Fatal("read unselected ID")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := b.Read(ctx, nil, "101", nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := (Platform{}).Posts(ctx, nil, poster, site.PostRange{}, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := (Platform{}).Posts(t.Context(), nil, site.Author{ID: "42", Handle: "../../evil"}, site.PostRange{}, nil, nil); !errors.Is(err, site.ErrIncomplete) {
		t.Fatal(err)
	}
}

func detailFixture(id string) string {
	return fmt.Sprintf(`{"data":{"threaded_conversation_with_injections_v2":{"instructions":[{"entries":[%s,%s]}]}}}`,
		postEntry(rawTweet("101", "unrelated", "")), postEntry(rawTweet(id, "single", "")))
}

func TestConversationIdentifiesFocalPost(t *testing.T) {
	var p payload
	if err := json.Unmarshal([]byte(detailFixture("102")), &p); err != nil {
		t.Fatal(err)
	}
	post, err := p.detail("42", "102")
	if err != nil || post.ID != "102" {
		t.Fatalf("focal tweet %+v %v", post, err)
	}
	if _, err = p.detail("42", "103"); !errors.Is(err, site.ErrIncomplete) {
		t.Fatalf("missing focal tweet: %v", err)
	}
}

func TestBrokenCachedDraftIsEvictedForRetry(t *testing.T) {
	b := (Platform{}).OpenBatch(poster, []string{"101", "102", "103"}, site.PostRange{}).(*tweetBatch)
	bad := postEntry(rawTweet("101", "broken", `,"extended_entities":{"media":[{"type":"video","id_str":"5"}]}`))
	p, err := timelineEvent("", "more", bad+","+postEntry(rawTweet("102", "cached", ""))+",").read()
	if err != nil {
		t.Fatal(err)
	}
	partial, err := p.Data.User.Result.postsTimeline().posts(poster.ID, "")
	if err != nil || len(partial.tweets) != 2 {
		t.Fatalf("partial page %+v %v", partial, err)
	}
	for _, post := range partial.tweets {
		b.selected[post.ID] = post
		delete(b.pending, post.ID)
	}
	if _, err := b.Read(t.Context(), nil, "101", &site.Limiter{}); !errors.Is(err, site.ErrIncomplete) {
		t.Fatal(err)
	}
	if _, found, err := b.cached(t.Context(), nil, "101", &site.Limiter{}); found || err != nil {
		t.Fatalf("retry reused broken entry: %t %v", found, err)
	}
	if d, err := b.Read(t.Context(), nil, "102", &site.Limiter{}); err != nil || d.Title != "cached" || !b.pending["103"] {
		t.Fatalf("lost good entry or pending page: %+v %v", d, err)
	}
}
