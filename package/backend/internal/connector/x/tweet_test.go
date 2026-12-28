package x

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"postpock/internal/connector/internal/site"
)

var poster = site.Author{ID: "42", Handle: "artist"}

func rawTweet(id, text, extra string) string {
	return fmt.Sprintf(`{"__typename":"Tweet","rest_id":"%s","legacy":{"created_at":"Tue Nov 11 15:43:21 +0000 2025","user_id_str":"42","full_text":%q%s}}`, id, text, extra)
}

func parseDraft(t *testing.T, raw string) site.Draft {
	t.Helper()
	var p payload
	if err := json.Unmarshal([]byte(`{"data":{"tweetResult":{"result":`+raw+`}}}`), &p); err != nil {
		t.Fatal(err)
	}
	post, err := p.detail("42", "101")
	if err != nil {
		t.Fatal(err)
	}
	d, err := post.draft(poster)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]bool{}
	for _, f := range d.Files {
		if files[f.SourceID] || f.SourceID == "" || f.Name == "" || f.Extension == "" || f.Referer != home || !site.Official(f.URL, (Platform{}).Info().FileDomains...) {
			t.Fatalf("invalid file: %+v", f)
		}
		files[f.SourceID] = true
	}
	if _, err := d.Body.Encode(files); err != nil {
		t.Fatal(err)
	}
	if d.ID != "101" || d.URL != home+"artist/status/101" || d.PublishedAt.Unix() != 1762875801 || !d.UpdatedAt.IsZero() || len(d.Keys) != 1 ||
		d.Keys[0].Kind != "aggregate" || d.Keys[0].Labels["zh-CN"] != "推文类型" || d.Keys[0].ValueLabels["en"] == "" {
		t.Fatalf("metadata: %+v", d)
	}
	return d
}

func TestNoteTweetEntities(t *testing.T) {
	raw := rawTweet("101", "truncated…", "")
	raw = strings.TrimSuffix(raw, "}") + `,"note_tweet":{"note_tweet_results":{"result":{
  "text":"🍃 &amp; #美术 @alice https://t.co/a\n第二段",
  "entity_set":{"urls":[{"url":"https://t.co/a","expanded_url":"https://example.com/abc","indices":[19,33]}],
  "user_mentions":[{"screen_name":"alice","indices":[12,18]}],
  "hashtags":[{"text":"美术","indices":[8,11]}]}}}}}`
	d := parseDraft(t, raw)
	if d.Title != "🍃 & #美术 @alice" || len(d.Body) != 2 || d.Body.Text() != "🍃 & #美术 @alice https://example.com/abc\n第二段" || d.Keys[0].Value != "original" {
		t.Fatalf("draft: %+v", d)
	}
	var links []string
	for _, l := range d.Body.Links() {
		links = append(links, l.URL)
	}
	if !slices.Equal(links, []string{home + "hashtag/%E7%BE%8E%E6%9C%AF", home + "alice", "https://example.com/abc"}) {
		t.Fatal(links)
	}
	long := strings.Repeat("雪", 73)
	if d = parseDraft(t, rawTweet("101", long, "")); d.Title != strings.Repeat("雪", 60) || d.Body.Text() != long {
		t.Fatal(d)
	}
	bad := parseDraft(t, rawTweet("101", "hi https://t.co/a", `,"entities":{"urls":[{"url":"https://t.co/a","expanded_url":"javascript:alert()"}]}`))
	if len(bad.Body.Links()) != 0 {
		t.Fatal(bad)
	}
}

func TestImagesVideosAndGIF(t *testing.T) {
	raw := rawTweet("101", "https://t.co/a", `,"extended_entities":{"media":[
  {"id_str":"7","type":"photo","media_url_https":"https://pbs.twimg.com/media/art.jpg","url":"https://t.co/a","original_info":{"width":768,"height":1024},"ext_alt_text":"花"},
  {"id_str":"7","type":"photo","media_url_https":"https://pbs.twimg.com/media/art.jpg","url":"https://t.co/a"},
  {"id_str":"8","type":"video","media_url_https":"https://pbs.twimg.com/ext_tw_video_thumb/blue?format=png&name=small","video_info":{"duration_millis":22340,"variants":[
   {"content_type":"application/x-mpegURL","url":"https://video.twimg.com/list.m3u8"},
   {"content_type":"video/mp4","url":"https://video.twimg.com/low.mp4","bitrate":800},
   {"content_type":"video/mp4","url":"https://video.twimg.com/high.mp4?sig=secret","bitrate":2400},
   {"content_type":"video/mp4","url":"https://video.twimg.com.malicious/high.mp4","bitrate":4800}]}},
  {"id_str":"9","type":"animated_gif","video_info":{"variants":[{"content_type":"video/mp4","url":"https://video.twimg.com/gif.mp4"}]}}
 ]}`)
	d := parseDraft(t, raw)
	if len(d.Files) != 4 || len(d.Body) != 3 || d.Title != "2025-11-11T15:43:21Z" {
		t.Fatal(d)
	}
	photo, video, cover, gif := d.Files[0], d.Files[1], d.Files[2], d.Files[3]
	if photo.Width != 768 || photo.Height != 1024 || photo.URL != "https://pbs.twimg.com/media/art?format=jpg&name=orig" || d.Body[0].Description != "花" ||
		video.URL != "https://video.twimg.com/high.mp4?sig=secret" || video.DurationMS != 22340 || strings.Contains(video.SourceID, "secret") ||
		cover.Role != "videoCover" || cover.Extension != "png" || d.Body[1].PosterID != cover.SourceID || gif.Role != "video" || d.Body[2].FileID != gif.SourceID {
		t.Fatal(d)
	}
	if _, err := imageFile("https://pbs.twimg.com.evil.test/image.jpg", "image", "7", 10, 10); err == nil {
		t.Fatal("accepted foreign media host")
	}
}

func TestInlineMediaInLongTweet(t *testing.T) {
	raw := rawTweet("101", "truncated", `,"extended_entities":{"media":[{"id_str":"9","type":"photo","media_url_https":"https://pbs.twimg.com/media/sea.jpg"}]}`)
	raw = strings.TrimSuffix(raw, "}") + `,"note_tweet":{"note_tweet_results":{"result":{
	 "text":"海🌊\n\n山","media":{"inline_media":[{"media_id":"9","index":3}]}}}}}`
	d := parseDraft(t, raw)
	if len(d.Body) != 3 || len(d.Files) != 1 || d.Body[0].Runs[0].Text != "海🌊" || d.Body[1].FileID != d.Files[0].SourceID || d.Body[2].Runs[0].Text != "山" {
		t.Fatal(d)
	}
}

func TestQuoteThreadAndArticle(t *testing.T) {
	raw := rawTweet("101", "my text https://t.co/q", `,"quoted_status_id_str":"202","quoted_status_permalink":{"url":"https://t.co/q"}`)
	d := parseDraft(t, strings.TrimSuffix(raw, "}")+`,"quoted_status_result":{"result":{"rest_id":"202","legacy":{"full_text":"another author's text"}}}}`)
	if len(d.Body) != 2 || d.Body.Text() != "my text" || d.Body[1].Link.RemoteID != "202" || d.Keys[0].Value != "quote" {
		t.Fatal(d)
	}
	d = parseDraft(t, rawTweet("101", "continue", `,"in_reply_to_status_id_str":"100","in_reply_to_user_id_str":"42"`))
	if len(d.Body) != 2 || d.Body[0].Link.RemoteID != "100" || d.Body[1].Runs[0].Text != "continue" || d.Keys[0].Value != "thread" {
		t.Fatal(d)
	}
	raw = rawTweet("101", "https://t.co/a", `,"entities":{"urls":[{"url":"https://t.co/a","expanded_url":"https://x.com/i/article/555"}]}`)
	d = parseDraft(t, strings.TrimSuffix(raw, "}")+`,"article":{"article_results":{"result":{"rest_id":"555","title":"秋日","cover_media":{
  "media_info":{"original_img_url":"https://pbs.twimg.com/media/cover.png","original_img_width":900,"original_img_height":450}}}}}}`)
	if len(d.Body) != 1 || len(d.Files) != 1 || d.Files[0].Role != "linkImage" || d.Body[0].Title != "秋日" || d.Body[0].Link.URL != home+"i/article/555" || d.Body[0].FileID != d.Files[0].SourceID {
		t.Fatal(d)
	}
}

func TestDetailsRequireOwnVisibleTweet(t *testing.T) {
	for raw, want := range map[string]error{
		`{"__typename":"TweetTombstone","reason":"Deleted"}`:                                         site.ErrGone,
		`{"__typename":"TweetUnavailable","reason":"Protected"}`:                                     site.ErrNoAccess,
		`{"__typename":"Tweet","rest_id":"101"}`:                                                     site.ErrIncomplete,
		rawTweet("102", "other", ""):                                                                 site.ErrIncomplete,
		rawTweet("101", "repost", `,"retweeted_status_result":{"result":{}}`):                        site.ErrNoAccess,
		rawTweet("101", "reply", `,"in_reply_to_status_id_str":"103","in_reply_to_user_id_str":"3"`): site.ErrNoAccess,
	} {
		var p payload
		if err := json.Unmarshal([]byte(`{"data":{"tweet_result_by_rest_id":{"result":`+raw+`}}}`), &p); err != nil {
			t.Fatal(err)
		}
		if _, err := p.detail("42", "101"); !errors.Is(err, want) {
			t.Errorf("%v expected %v, got %v", raw, want, err)
		}
	}
}

func detailsTweet(text, extra string) string {
	return fmt.Sprintf(`{"__typename":"Tweet","rest_id":"101","core":{"user_results":{"result":{"rest_id":"42"}}},
	"details":{"created_at_ms":"1762875801123","full_text":%q},"legacy":{"entities":{}}%s}`, text, extra)
}

func TestDetailsLayout(t *testing.T) {
	raw := detailsTweet("#art @alice https://t.co/a", `,"url_entities":[{"url":"https://t.co/a","expanded_url":"https://example.com/a","indices":[12,26]}],
	"mention_entities":[{"indices":[5,11],"screen_name":"alice"}]`)
	raw = strings.Replace(raw, `"full_text":`, `"hashtag_entities":[{"text":"art","indices":[0,4]}],"full_text":`, 1)
	d := parseDraft(t, raw)
	if d.PublishedAt.UnixMilli() != 1762875801000 || d.Title != "#art @alice" || d.Body.Text() != "#art @alice https://example.com/a" {
		t.Fatalf("details: %+v", d)
	}
	var links []string
	for _, l := range d.Body.Links() {
		links = append(links, l.URL)
	}
	if !slices.Equal(links, []string{home + "hashtag/art", home + "alice", "https://example.com/a"}) {
		t.Fatal(links)
	}

	raw = detailsTweet("short", `,"note_tweet":{"note_tweet_results":{"result":{"text":"Complete note","entity_set":{}}}}`)
	d = parseDraft(t, strings.Replace(raw, `"1762875801123"`, `1762875801123`, 1))
	if d.Title != "Complete note" || d.Body.Text() != "Complete note" {
		t.Fatal(d)
	}
	raw = detailsTweet("quote https://t.co/q", `,"quoted_tweet_results":{"rest_id":"102","result":{"rest_id":"102","details":{"full_text":"cannot include this"}}},
	"url_entities":[{"url":"https://t.co/q","expanded_url":"https://x.com/other/status/102","indices":[6,20]}]`)
	d = parseDraft(t, raw)
	if len(d.Body) != 2 || d.Body[1].Link.RemoteID != "102" || d.Keys[0].Value != "quote" || d.Body.Text() != "quote" {
		t.Fatal(d)
	}
	raw = detailsTweet("continued", `,"reply_to_results":{"rest_id":"100"},"reply_to_user_results":{"rest_id":"42","result":{"rest_id":"42"}}`)
	d = parseDraft(t, raw)
	if len(d.Body) != 2 || d.Body[0].Link.RemoteID != "100" || d.Keys[0].Value != "thread" {
		t.Fatal(d)
	}
}

func TestDetailsMissingAndConflictingFields(t *testing.T) {
	for raw, want := range map[string]error{
		detailsTweet("quote", `,"quoted_tweet_results":{"rest_id":"102","result":{"rest_id":"103"}}`):          site.ErrIncomplete,
		detailsTweet("thread", `,"reply_to_results":{"rest_id":"100"}`):                                        site.ErrIncomplete,
		detailsTweet("reply without parent", `,"reply_to_user_results":{"rest_id":"9"}`):                       site.ErrNoAccess,
		detailsTweet("reply", `,"reply_to_results":{"rest_id":"100"},"reply_to_user_results":{"rest_id":"9"}`): site.ErrNoAccess,
		detailsTweet("image", `,"media_entities2":[{"id_str":"5"}]`):                                           site.ErrIncomplete,
		strings.Replace(detailsTweet("test", ""), `"full_text"`, `"unsupported_text"`, 1):                      site.ErrIncomplete,
		strings.Replace(detailsTweet("test", ""), `"created_at_ms"`, `"unsupported_date"`, 1):                  site.ErrIncomplete,
		strings.Replace(detailsTweet("test", ""), `"core"`, `"unsupported_author"`, 1):                         site.ErrIncomplete,
	} {
		var p payload
		if err := json.Unmarshal([]byte(`{"data":{"tweetResult":{"result":`+raw+`}}}`), &p); err != nil {
			t.Fatal(err)
		}
		tw, err := p.detail(poster.ID, "101")
		if err == nil {
			_, err = tw.draft(poster)
		}
		if !errors.Is(err, want) {
			t.Errorf("data %s: got %v, want %v", raw, err, want)
		}
	}
}

func TestDetailsLayoutMediaMatchesLegacy(t *testing.T) {
	const photo = `"id_str":"7","type":"photo","media_url_https":"https://pbs.twimg.com/media/art.jpg","original_info":{"width":780,"height":900}`
	const video = `"id_str":"8","type":"video","media_url_https":"https://pbs.twimg.com/video/cover.jpg",
		"video_info":{"duration_millis":11435,"variants":[{"content_type":"video/mp4","url":"https://video.twimg.com/v.mp4","bitrate":1300}]}`
	const text = "海🌊 https://t.co/p"
	legacy := parseDraft(t, rawTweet("101", text, `,"extended_entities":{"media":[{`+photo+`,"url":"https://t.co/p"},{`+video+`,"url":"https://t.co/p"}]}`))
	if len(legacy.Files) != 3 || len(legacy.Body) != 3 || legacy.Body[0].Runs[0].Text != "海🌊" {
		t.Fatalf("unexpected legacy sample: %+v", legacy)
	}
	for _, interval := range []string{"[3,17]", "[4,18]"} {
		raw := detailsTweet(text, `,"media_entities2":[{`+photo+`,"indices":`+interval+`},{`+video+`,"indices":`+interval+`}],
		"url_entities":[{"url":"https://t.co/p","expanded_url":"https://x.com/artist/status/101/photo/1","indices":`+interval+`}]`)
		d := parseDraft(t, raw)
		if !d.PublishedAt.Equal(legacy.PublishedAt) || !reflect.DeepEqual(legacy.Body, d.Body) || !reflect.DeepEqual(legacy.Files, d.Files) || d.Title != legacy.Title {
			t.Fatalf("source differs for %s: %+v", interval, d)
		}
	}
	for _, interval := range []string{"[0,14]", "[0,90]", "[6,1]"} {
		d := parseDraft(t, detailsTweet("unrelated text", `,"media_entities2":[{`+photo+`,"indices":`+interval+`}]`))
		if d.Body[0].Runs[0].Text != "unrelated text" {
			t.Fatal(d)
		}
	}
}
