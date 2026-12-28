package connector

import (
	"context"
	"errors"
	"testing"
)

func TestRegistry(t *testing.T) {
	if len(All()) != 2 {
		t.Fatal("only platforms with connectors should be registered")
	}
	for _, id := range []string{"fanbox", "x"} {
		p, ok := Lookup(id)
		if !ok || p.Info().ID != id || p.Info().HeadedFallback != (id == "x") {
			t.Fatalf("invalid platform: %q", id)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := p.Account(ctx, nil); !errors.Is(err, context.Canceled) {
			t.Fatalf("%s canceled account: %v", id, err)
		}
		if _, err := p.Authors(ctx, nil, nil, nil); !errors.Is(err, context.Canceled) {
			t.Fatalf("%s canceled list: %v", id, err)
		}
		if _, err := p.Profile(ctx, nil, "alice"); !errors.Is(err, context.Canceled) {
			t.Fatalf("%s canceled profile: %v", id, err)
		}
	}
	if _, ok := Lookup("patreon"); ok {
		t.Fatal("unsupported platform")
	}
}

func TestIdentifyPost(t *testing.T) {
	for raw, want := range map[string]string{
		"https://artist.fanbox.cc/posts/42?x=1":       "fanbox",
		"https://www.fanbox.cc/@name-2/posts/42/":     "fanbox",
		"https://fanbox.cc/@name/posts/42#intro":      "fanbox",
		"https://x.com/i/web/status/42":               "x",
		"https://x.com/test_1/status/42/photo/1?s=20": "x",
		"https://mobile.twitter.com/test/status/42":   "x",
		"https://twitter.com/test/statuses/42":        "x",
		"https://other.fanbox.cc.evil.test/posts/42":  "",
		"https://api.fanbox.cc/posts/42":              "",
		"https://www.fanbox.cc/posts/42":              "",
		"https://one.two.fanbox.cc/posts/42":          "",
		"https://www.fanbox.cc/@a%2Fposts/42":         "",
		"https://x.com.evil.test/a/status/42":         "",
		"https://x.com:4567/a/status/42":              "",
		"https://user@x.com/a/status/42":              "",
		"https://x.com/a/status/42suffix":             "",
		"https://x.com/a/status/42/other":             "",
		"https://x.com/a/b/status/42":                 "",
		"mailto:a@x.com":                              "",
		"https://[invalid":                            "",
	} {
		id, remote, ok := IdentifyPost(raw)
		if ok != (want != "") || id != want || ok && remote != "42" {
			t.Errorf("%s: %q %q %v", raw, id, remote, ok)
		}
	}
}
