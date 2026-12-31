package x

import (
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"testing"

	"postpock/internal/connector/internal/site"
)

func documentResult(raw string) string {
	encoded, _ := json.Marshal(raw)
	return `<script>($R=>$R[2].next({kind:0,value:` + string(encoded) + `}))($R);document.currentScript.remove()</script>`
}

func originalsByName(entries, cursor string) string {
	return `{"data":{"user_result_by_screen_name":{"id":"node","result":{"__typename":"User","id":"VXNlcjo0Mg==",
 "profile_user_originals_timeline":{"timeline":{"instructions":[{"__typename":"TimelineAddEntries","entries":[` + entries +
		`{"content":{"cursor_type":"Bottom","value":"` + cursor + `"}}]}]}}}}}}`
}

func TestFirstPageInDocument(t *testing.T) {
	const fragment = `{"data":{"user_result_by_screen_name":{"result":{"core":{"screen_name":"artist"},"rest_id":"42"}}}}`
	const profile = `{"data":{"user_result_by_screen_name":{"result":{"rest_id":"42","core":{"screen_name":"artist","name":"Artist"},"banner":{"image_url":"https://pbs.twimg.com/cover"}}}}}`
	entry := postEntry(detailsTweet("some \"quoted\" words", "")) + ","
	doc := documentResult(fragment) + documentResult(profile) + documentResult(fragment) + documentResult(originalsByName(entry, "next"))
	first, err := parseInitial([]byte(doc), "artist", "")
	if err != nil || first.profile == nil || first.posts == nil {
		t.Fatalf("missing initial results: %v", err)
	}
	author, err := first.profile.profile("artist")
	if err != nil || author.Name != "Artist" || author.HeaderURL == "" {
		t.Fatalf("profile mismatch: %v", err)
	}
	ch := make(chan response, 1)
	raw := home + "i/api/graphql/fixture/UserOriginalsTimeline?variables=" + url.QueryEscape(`{"screenName":"artist","cursor":"next"}`)
	// X may repeat the last cursor on a page consisting only of its two cursors.
	ch <- response{"UserOriginalsTimeline", postResponse{fakeResponse{rawURL: raw, body: originalsByName(`{"content":{"cursor_type":"Top","value":"back"}},`, "next")}, 200, nil}}
	var counts []int
	err = collectPosts(t.Context(), stream{events: ch}, first.posts, author.Author, "", new(site.Limiter), func(ts []*tweet) (bool, error) {
		counts = append(counts, len(ts))
		return false, nil
	}, func() error { t.Fatal("unexpected scroll"); return nil })
	if err != nil || !slices.Equal(counts, []int{1, 0}) {
		t.Fatalf("page sizes %v, err %v", counts, err)
	}
	author.ID = "43"
	err = collectPosts(t.Context(), stream{}, first.posts, author.Author, "", new(site.Limiter), nil, nil)
	if !errors.Is(err, site.ErrIncomplete) {
		t.Fatal("accepted a different author's first page")
	}
}

func TestCombinedProfileAndTimelineInDocument(t *testing.T) {
	raw := originalsByName(postEntry(detailsTweet("Selected", ""))+",", "0|done")
	raw = strings.Replace(raw, `"__typename":"User"`, `"__typename":"User","core":{"screen_name":"Artist","name":"Artist Name"}`, 1)
	for _, field := range []string{"profile_user_originals_timeline", "timeline", "timeline_v2", "posts_timeline", "tweets_timeline"} {
		t.Run(field, func(t *testing.T) {
			doc := documentResult(strings.Replace(raw, "profile_user_originals_timeline", field, 1))
			doc += documentResult(strings.Replace(raw, `"Artist"`, `"other"`, 1))
			first, err := parseInitial([]byte(doc), "artist", "")
			if err != nil || first.profile == nil || first.posts == nil {
				t.Fatalf("missing profile or timeline: %v", err)
			}
			profile, err := first.profile.profile("artist")
			if err != nil || profile.ID != "42" || profile.Name != "Artist Name" {
				t.Fatalf("unexpected profile: %+v, %v", profile, err)
			}
			// No further GraphQL request is issued for this layout.
			var matched bool
			err = collectPosts(t.Context(), stream{}, first.posts, profile.Author, "", new(site.Limiter), func(ts []*tweet) (bool, error) {
				matched = len(ts) == 1 && ts[0].ID == "101"
				return false, nil
			}, func() error { t.Fatal("unexpected scroll"); return nil })
			if err != nil || !matched {
				t.Fatalf("unexpected timeline: %v", err)
			}
		})
	}
}

func TestDocumentProfileFormats(t *testing.T) {
	const raw = `{"extensions":{},"data":{"user":{"result":{"rest_id":"42","legacy":{"screen_name":"artist","name":"Artist"},"timeline_v2":{"instructions":[{"type":"TimelineTerminateTimeline","direction":"Bottom"}]}}}}}`
	encoded, _ := json.Marshal(raw)
	for _, doc := range []string{
		documentResult(raw),
		`<script>consume({ "value" : ` + string(encoded) + ` });</script>`,
		`<script>consume({kind:0, value : ` + raw + `});</script>`,
		`<script>const unused={value:{user:42}};consume({"value":` + raw + `});</script>`,
		`<script type="application/json">` + raw + `</script>`,
	} {
		first, err := parseInitial([]byte(doc), "artist", "")
		if err != nil || first.profile == nil || first.posts == nil {
			t.Fatalf("missing profile or first page: %v", err)
		}
		profile, err := first.profile.profile("artist")
		if err != nil || profile.ID != "42" || profile.Name != "Artist" {
			t.Fatalf("unexpected profile: %+v, %v", profile, err)
		}
		err = collectPosts(t.Context(), stream{}, first.posts, profile.Author, "", new(site.Limiter), func(ts []*tweet) (bool, error) {
			return false, nil
		}, nil)
		if err != nil {
			t.Fatalf("first page rejected: %v", err)
		}
		other, err := parseInitial([]byte(doc), "other", "")
		if err != nil || other.profile != nil || other.posts != nil {
			t.Fatal("accepted a different author")
		}
	}
}

func TestInitialNamedValueWithWhitespace(t *testing.T) {
	const raw = `{"data":{"user_result_by_screen_name":{"result":{"rest_id":"42","core":{"screen_name":"artist","name":"Artist"}}}}}`
	encoded, _ := json.Marshal(raw)
	doc := `<script>($R=>$R[2].next({ kind:0, "value" : ` + string(encoded) + ` }))($R)</script>`
	first, err := parseInitial([]byte(doc), "artist", "")
	if err != nil || first.profile == nil {
		t.Fatalf("quoted value field not recognized: %v", err)
	}
}

func TestDocumentDoesNotExecuteOrTrustUnrelatedData(t *testing.T) {
	doc := documentResult(`{"data":{"user_result_by_screen_name":{"result":{"rest_id":"7","core":{"screen_name":"other","name":"Other"}}}}}`)
	first, err := parseInitial([]byte(doc), "artist", "")
	if err != nil || first.profile != nil || first.posts != nil {
		t.Fatal("accepted unrelated profile")
	}
	if _, err := parseInitial([]byte(documentResult(`{"data":{"user_result_by_screen_name":`)), "artist", ""); !errors.Is(err, site.ErrIncomplete) {
		t.Fatalf("broken response: %v", err)
	}
}

func TestDetailInDocument(t *testing.T) {
	fragment := func(id, body string) string {
		return documentResult(`{"data":{"tweet_result_by_rest_id":{"rest_id":"` + id + `","result":` + body + `}}}`)
	}
	doc := fragment("102", "{}") + fragment("101", detailsTweet("Selected", "")) + fragment("101", "{}")
	first, err := parseInitial([]byte(doc), "artist", "101")
	if err != nil || first.posts == nil {
		t.Fatalf("missing detail: %v", err)
	}
	var matched bool
	err = collectPosts(t.Context(), stream{}, first.posts, poster, "101", new(site.Limiter), func(ts []*tweet) (bool, error) {
		matched = len(ts) == 1 && ts[0].ID == "101" && *ts[0].Legacy.Text == "Selected"
		return true, nil
	}, nil)
	if err != nil || !matched {
		t.Fatalf("detail: %v", err)
	}
}
