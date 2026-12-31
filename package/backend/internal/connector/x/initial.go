package x

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"regexp"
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

// Decode just the JSON value of a stream entry. Quoting, whitespace and the
// order of data and extensions can change independently of the response type.
var (
	initialValue  = regexp.MustCompile(`(?:^|[,{])\s*(?:value|"value")\s*:\s*("\s*\{\s*\\"|\{\s*")`)
	initialObject = regexp.MustCompile(`^\{\s*"(?:data|extensions|errors)"\s*:`)
)

func nextInitialValue(script []byte) (raw, rest []byte, err error) {
	if !initialObject.Match(script) {
		loc := initialValue.FindSubmatchIndex(script)
		if loc == nil {
			return nil, nil, nil
		}
		script = script[loc[2]:]
	}
	dec := json.NewDecoder(bytes.NewReader(script))
	if script[0] == '"' {
		var value string
		err = dec.Decode(&value)
		raw = []byte(value)
	} else {
		var value json.RawMessage
		err = dec.Decode(&value)
		raw = value
	}
	if err != nil {
		return nil, nil, incomplete("首屏数据片段无法解码")
	}
	return raw, script[dec.InputOffset():], nil
}

func parseInitial(doc []byte, name, detail string) (initialPage, error) {
	var initial initialPage
	field := "user"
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
			script = bytes.TrimSpace(script)
			for len(script) > 0 {
				raw, rest, err := nextInitialValue(script)
				if err != nil {
					return initialPage{}, err
				}
				script = rest
				if !bytes.Contains(raw, []byte(field)) || !bytes.Contains(raw, []byte(`"data"`)) {
					continue
				}
				var p payload
				if json.Unmarshal(raw, &p) != nil {
					return initialPage{}, incomplete("首屏数据结构无法识别")
				}
				if detail != "" {
					// Later fragments can contain only a subset of the same tweet.
					if r := p.Data.ByRestID; r != nil && r.ID == detail {
						initial.posts = &p
						return initial, nil
					}
					continue
				}
				// The document has no request variables. Normalize both known
				// layouts to the by-name shape for the same owner checks.
				u := cmp.Or(p.Data.ByName.Result, p.Data.User.Result)
				if u == nil {
					continue
				}
				p.Data.ByName.Result, p.Data.User.Result = u, nil
				actual := cmp.Or(u.Core.Handle, u.Legacy.Handle)
				if actual != "" && !strings.EqualFold(actual, name) {
					continue
				}
				// 同一段首屏数据可能同时包含资料和时间线，后续没有单独的请求。
				// 时间线有时只给出节点 ID，交给 collectPosts 核对作者。
				hasTimeline := u.postsTimeline() != nil
				if hasTimeline {
					initial.posts = &p
				}
				// 优先使用独立的完整资料，忽略只包含用户名的导航片段。
				if actual != "" && number.MatchString(u.id()) && cmp.Or(u.Core.Name, u.Legacy.Name) != "" &&
					(!hasTimeline || initial.profile == nil) {
					initial.profile = &p
				}
			}
		}
	}
}
