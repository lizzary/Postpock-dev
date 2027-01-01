package content

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestDocument(t *testing.T) {
	remote := Link{URL: "https://example.org/123", PlatformID: "fanbox", RemoteID: "123"}
	internal := Link{PostID: "post_123"}
	body := Body{
		{Type: "heading", Level: 3, Runs: []Run{{Text: "Ｃｈａｐｔｅｒ　10"}}},
		{Type: "quote", Children: Body{{Type: "orderedList", Children: Body{{Type: "unorderedList", Children: Body{
			{Type: "paragraph", Runs: []Run{{Text: "Sta", Bold: true}, {Text: "rt", Link: &remote, Size: 12}}},
		}}}}}},
		{Type: "divider"},
		{Type: "code", Text: "println(1)"},
		{Type: "image", FileID: "f1", Description: "Hello"},
		{Type: "video", FileID: "f2"},
		{Type: "audio", FileID: "f3", Title: "Music"},
		{Type: "file", FileID: "f4"},
		{Type: "linkCard", Link: &internal},
		{Type: "linkCard", Link: &Link{URL: "mailto:test@example.org"}, Title: "Contact us", Description: "Email"},
	}
	s, err := body.Encode(map[string]bool{"f1": true, "f2": true, "f3": true, "f4": true})
	if err != nil {
		t.Fatal(err)
	}
	var decoded Body
	if err := json.Unmarshal([]byte(s), &decoded); err != nil {
		t.Fatal(err)
	}
	if got := Normalize(decoded.Text()); got != "chapter 10 start println(1) hello music contact us email" {
		t.Fatalf("text %q", got)
	}
	if links := decoded.Links(); len(links) != 3 || links[0] != remote || links[1] != internal {
		t.Fatalf("links: %+v", links)
	}
	if TitleKey("第 ２ 话") >= TitleKey("第 10 话") || TitleKey("01") != TitleKey("1") || TitleKey(strings.Repeat("9", 60)) >= TitleKey("1"+strings.Repeat("0", 60)) {
		t.Fatal("numeric order")
	}
	for text, want := range map[string]string{"お早う": "ja", "写真集です": "ja", "English": "en", "第 2 话": "zh"} {
		if got := Language(text); got != want {
			t.Errorf("language %q=%q", text, got)
		}
	}
}

func TestIllegalBody(t *testing.T) {
	for _, bad := range []Block{
		{Type: "html", Text: "<script>"},
		{Type: "heading", Level: 0},
		{Type: "heading", Level: 4},
		{Type: "paragraph", Runs: []Run{{Link: &Link{URL: "JaVaScRiPt:alert(1)"}}}},
		{Type: "paragraph", Link: &Link{URL: "https://example.org"}},
		{Type: "paragraph", Runs: []Run{{Link: &Link{URL: "//no-scheme"}}}},
		{Type: "linkCard", Link: &Link{URL: "https://"}},
		{Type: "linkCard", Link: &Link{URL: "https://example.org", RemoteID: "a"}},
		{Type: "linkCard", Link: &Link{URL: "https://example.org", PostID: "a"}},
		{Type: "linkCard", Title: "stale", Link: &Link{PostID: "post_123"}},
		{Type: "image", FileID: "foreign"},
		{Type: "quote", Children: Body{{Type: "image", FileID: "owned"}}},
		{Type: "orderedList", Children: Body{{Type: "linkCard", Link: &Link{URL: "https://example.org"}}}},
	} {
		if _, err := (Body{bad}).Encode(map[string]bool{"owned": true}); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	body := Body{{Type: "paragraph"}}
	for i := range 5 {
		body = Body{{Type: "quote", Children: body}}
		if _, err := body.Encode(nil); (err == nil) != (i < 4) {
			t.Fatalf("nesting %d: %v", i+1, err)
		}
	}
	body = Body{{Type: "code", Text: strings.Repeat("A", 2<<20)}}
	if _, err := body.Encode(nil); !errors.Is(err, ErrTooLarge) {
		t.Errorf("size: %v", err)
	}
}

func TestOriginal(t *testing.T) {
	base := Original{Title: "Original", Subtitle: "Subtitle", PublishedAt: 123, CoverID: "cover", Body: "[]"}
	hash := base.SourceHash(nil, nil, nil)
	if hash != base.SourceHash(map[string]string{}, nil, []SourceFile{}) {
		t.Fatal("empty key and file lists are equivalent")
	}
	for _, modify := range []func(*Original){
		func(o *Original) { o.Title = "Edited" },
		func(o *Original) { o.Subtitle = "" },
		func(o *Original) { o.PublishedAt++ },
		func(o *Original) { o.CoverID = "other" },
		func(o *Original) { o.Body = `[{"type":"divider"}]` },
	} {
		changed := base
		modify(&changed)
		if base.Fingerprint() == changed.Fingerprint() || hash == changed.SourceHash(nil, nil, nil) {
			t.Errorf("unchanged hash %+v", changed)
		}
	}
	if hash == base.SourceHash(map[string]string{"plan": "A"}, nil, nil) || hash == base.SourceHash(nil, map[string]string{"plan": "A"}, nil) {
		t.Fatal("keys omitted")
	}
	file := SourceFile{SourceID: "A", Name: "sample.png", Size: 42}
	hash = base.SourceHash(nil, nil, []SourceFile{file})
	for _, other := range []SourceFile{{"B", file.Name, file.Size}, {file.SourceID, "other.png", file.Size}, {file.SourceID, file.Name, 43}} {
		if hash == base.SourceHash(nil, nil, []SourceFile{other}) {
			t.Fatal("file attribute omitted", other)
		}
	}
}

func TestSampleHash(t *testing.T) {
	sum := func(data []byte) string {
		t.Helper()
		hash, err := SampleHash(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		return hash
	}
	small := make([]byte, 1<<20)
	before := sum(small)
	small[len(small)/4]++
	if sum(small) == before {
		t.Fatal("1 MiB must be hashed in full")
	}
	big := make([]byte, (1<<20)+1)
	before = sum(big)
	big[len(big)/4]++
	if sum(big) != before {
		t.Fatal("unexpected read outside samples")
	}
	if sum(append(big, 0)) == before {
		t.Fatal("size missing")
	}
	for _, i := range []int{0, (64 << 10) - 1, len(big) / 2, len(big) - 1} {
		big[i]++
		if sum(big) == before {
			t.Fatalf("sample omitted byte %d", i)
		}
		big[i]--
	}
}

func TestVisible(t *testing.T) {
	if got := string(Visible("A \u3000b\n\nc…\u200b\ufe0f\u2800 ﬁ\x00")); got != "Abc...fi" {
		t.Fatalf("got %q", got)
	}
	if Visible(" \n\t\u00ad\u2800") != nil {
		t.Fatal("blank text has visible characters")
	}
}
