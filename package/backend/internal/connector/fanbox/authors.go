package fanbox

import (
	"cmp"
	"context"
	"encoding/json"
	"net/url"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connector/internal/site"
)

const (
	following  = "/creator.listFollowing"
	supporting = "/plan.listSupporting"
)

func (Platform) Authors(ctx context.Context, page pw.Page, _ *site.Account, progress func(int)) ([]site.Author, error) {
	return authors(ctx, func(target string) (json.RawMessage, error) {
		return read(ctx, page, target, nil)
	}, progress)
}

func listPage(body json.RawMessage, endpoint string) ([]creator, string, error) {
	var entries []creator
	var next string
	if json.Unmarshal(body, &entries) != nil {
		var part struct {
			Creators, Plans, Items []creator
			NextURL                string
		}
		if json.Unmarshal(body, &part) != nil {
			return nil, "", site.ErrIncomplete
		}
		entries, next = part.Creators, part.NextURL
		if endpoint == supporting {
			entries = part.Plans
		}
		if entries == nil {
			entries = part.Items
		}
	}
	if entries == nil {
		return nil, "", site.ErrIncomplete
	}
	return entries, next, nil
}

func authors(ctx context.Context, fetch func(string) (json.RawMessage, error), progress func(int)) ([]site.Author, error) {
	result := []site.Author{}
	handles := make(map[string]int)
	ids := make(map[string]string)
	for _, endpoint := range []string{following, supporting} {
		seen := make(map[string]bool)
		target := api + endpoint
		for target != "" {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			u, err := url.Parse(target)
			if err != nil || !site.Official(target, "api.fanbox.cc") || u.EscapedPath() != endpoint || u.Fragment != "" {
				return nil, site.ErrIncomplete
			}
			key := u.Query().Encode()
			if seen[key] {
				return nil, site.ErrIncomplete
			}
			if len(seen) > 0 {
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(250 * time.Millisecond):
				}
			}
			seen[key] = true
			body, err := fetch(target)
			if err != nil {
				return nil, err
			}
			entries, next, err := listPage(body, endpoint)
			if err != nil {
				return nil, err
			}
			for _, entry := range entries {
				a := entry.author()
				if !handle.MatchString(a.Handle) {
					return nil, site.ErrIncomplete
				}
				if a.ID != "" {
					if previous, ok := ids[a.ID]; ok && previous != a.Handle {
						return nil, site.ErrIncomplete
					}
					ids[a.ID] = a.Handle
				}
				i, ok := handles[a.Handle]
				if !ok {
					i = len(result)
					handles[a.Handle] = i
					result = append(result, a)
				}
				current := &result[i]
				if current.ID != "" && a.ID != "" && current.ID != a.ID {
					return nil, site.ErrIncomplete
				}
				current.ID = cmp.Or(current.ID, a.ID)
				current.Name = cmp.Or(current.Name, a.Name)
				current.AvatarURL = cmp.Or(current.AvatarURL, a.AvatarURL)
				current.Following = current.Following || endpoint == following
				current.Supporting = current.Supporting || endpoint == supporting
			}
			if progress != nil {
				progress(len(result))
			}
			target = next
		}
	}
	for i, a := range result {
		result[i].ID = cmp.Or(a.ID, "creator:"+a.Handle)
		result[i].Name = cmp.Or(a.Name, a.Handle)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
