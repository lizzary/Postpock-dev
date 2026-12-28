package x

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	pw "github.com/mxschmitt/playwright-go"
	"golang.org/x/net/html"

	"postpock/internal/connector/internal/site"
)

// One X layout sends the first results in the document, then removes the
// script elements during hydration. Only decode JSON strings, never execute
// script from a response or store the page containing the signed-in account.
type initialPage struct {
	profile *payload
	posts   *payload
}

func openDocument(ctx context.Context, page pw.Page, name, detail string) (initialPage, error) {
	target := home + name
	if detail != "" {
		target += "/status/" + detail
	}
	response, err := site.NavigateResponse(ctx, page, target, "x.com", "www.x.com")
	if err != nil {
		return initialPage{}, err
	}
	data, err := response.Body()
	if ctx.Err() != nil {
		return initialPage{}, ctx.Err()
	}
	if err != nil {
		return initialPage{}, site.ErrNetwork
	}
	return parseInitial(data, name, detail)
}

func parseInitial(doc []byte, name, detail string) (initialPage, error) {
	var initial initialPage
	field := "user_result_by_screen_name"
	if detail != "" {
		field = "tweet_result_by_rest_id"
	}
	tokens := html.NewTokenizer(bytes.NewReader(doc))
	for {
		switch tokens.Next() {
		case html.ErrorToken:
			return initial, nil
		case html.StartTagToken:
			tag, _ := tokens.TagName()
			if !bytes.Equal(tag, []byte("script")) || tokens.Next() != html.TextToken {
				continue
			}
			script := tokens.Text()
			if !bytes.Contains(script, []byte(field)) {
				continue
			}
			const key = `value:"{\"data\":`
			for {
				i := bytes.Index(script, []byte(key))
				if i < 0 {
					break
				}
				script = script[i+len("value:"):]
				dec := json.NewDecoder(bytes.NewReader(script))
				var raw string
				if dec.Decode(&raw) != nil {
					return initialPage{}, site.ErrIncomplete
				}
				script = script[dec.InputOffset():]
				if !strings.Contains(raw, field) {
					continue
				}
				var p payload
				if json.Unmarshal([]byte(raw), &p) != nil {
					return initialPage{}, site.ErrIncomplete
				}
				if detail != "" {
					// Later fragments can contain only a subset of the same tweet.
					if r := p.Data.ByRestID; r != nil && r.ID == detail {
						initial.posts = &p
						return initial, nil
					}
					continue
				}
				u := p.Data.ByName.Result
				if u == nil {
					continue
				}
				switch {
				case u.Originals != nil:
					initial.posts = &p
				case strings.EqualFold(u.Core.Handle, name) && u.Core.Name != "":
					// Several profile fragments share this result type. A navigation
					// fragment with just a handle does not contain the full profile.
					initial.profile = &p
				}
			}
		}
	}
}
