package library

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
)

func (c Collection) Authors(ctx context.Context) ([]Author, error) {
	if len(c) == 1 {
		return c[0].Authors(ctx)
	}
	home, err := c.Home(ctx)
	return home.Authors, err
}

func (c Collection) Home(ctx context.Context) (Home, error) {
	if len(c) == 1 {
		return c[0].Home(ctx)
	}
	out := Home{Authors: []Author{}}
	parts := make([]Home, len(c))
	lists := make([][]Platform, len(c))
	for i, s := range c {
		h, err := s.home(ctx, false)
		if err != nil {
			return Home{}, err
		}
		parts[i] = h
		lists[i] = h.Platforms
		out.Overview.AuthorCount += h.Overview.AuthorCount
		out.Overview.PostCount += h.Overview.PostCount
		out.Overview.FileCount += h.Overview.FileCount
		out.Overview.Bytes += h.Overview.Bytes
		out.Overview.WeekPostCount += h.Overview.WeekPostCount
		if h.LastPost != nil && (out.LastPost == nil || h.LastViewedAt != nil && (out.LastViewedAt == nil || h.LastViewedAt.After(*out.LastViewedAt))) {
			out.LastPost, out.LastViewedAt = h.LastPost, h.LastViewedAt
			out.LastPost.DatabaseID = s.DatabaseID()
		}
	}
	m, err := c.mergePlatforms(ctx, lists)
	if err != nil {
		return Home{}, err
	}
	out.Platforms = m.Platforms
	for i, h := range parts {
		for _, a := range h.Authors {
			m.Present(&a, c[i].DatabaseID())
			out.Authors = append(out.Authors, a)
		}
	}
	if out.View, err = c.View(ctx, "home"); err != nil {
		return Home{}, err
	}
	platforms := out.platformRanks()
	slices.SortStableFunc(out.Authors, func(a, b Author) int { return cmp.Compare(platforms[a.PlatformID], platforms[b.PlatformID]) })
	orders := map[string][]string{}
	for _, sort := range []string{"name", "posts", "recent"} {
		authors := slices.Clone(out.Authors)
		slices.SortStableFunc(authors, func(a, b Author) int {
			if a.PlatformID != b.PlatformID {
				return cmp.Compare(platforms[a.PlatformID], platforms[b.PlatformID])
			}
			switch sort {
			case "name":
				return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
			case "posts":
				return cmp.Compare(b.PostCount, a.PostCount)
			default:
				if a.LastPostAt == nil && b.LastPostAt != nil {
					return 1
				}
				if b.LastPostAt == nil && a.LastPostAt != nil {
					return -1
				}
				if b.LastPostAt == nil {
					return 0
				}
				return b.LastPostAt.Compare(*a.LastPostAt)
			}
		})
		ids := make([]string, len(authors))
		for i, a := range authors {
			ids[i] = a.ID
		}
		orders[sort] = ids
	}
	out.AuthorOrders, err = json.Marshal(orders)
	return out, err
}

func (h Home) platformRanks() map[string]int {
	ranks := make(map[string]int, len(h.Platforms))
	for i, p := range h.Platforms {
		ranks[p.ID] = i
	}
	return ranks
}

// AuthorRanks mirrors the home preference used by the media browser.
// A partial manual order is followed by unlisted authors, newest first.
func (h Home) AuthorRanks() map[string]int {
	var view struct {
		Sort        string   `json:"sort"`
		AuthorOrder []string `json:"authorOrder"`
	}
	var orders map[string][]string
	_ = json.Unmarshal(h.View, &view)
	_ = json.Unmarshal(h.AuthorOrders, &orders)
	ordered := orders[view.Sort]
	if len(ordered) == 0 {
		ordered = orders["recent"]
		if view.Sort == "" || view.Sort == "custom" {
			ordered = slices.Concat(view.AuthorOrder, ordered)
		}
	}
	rank := make(map[string]int, len(h.Authors))
	for i, id := range ordered {
		if _, ok := rank[id]; !ok {
			rank[id] = i
		}
	}
	platforms := h.platformRanks()
	authors := slices.Clone(h.Authors)
	slices.SortStableFunc(authors, func(a, b Author) int {
		return cmp.Or(cmp.Compare(platforms[a.PlatformID], platforms[b.PlatformID]), cmp.Compare(rank[a.ID], rank[b.ID]))
	})
	for i, a := range authors {
		rank[a.ID] = i
	}
	return rank
}
