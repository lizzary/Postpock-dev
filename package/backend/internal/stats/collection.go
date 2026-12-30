package stats

import (
	"cmp"
	"context"
	"slices"
	"time"

	"postpock/internal/library"
)

// Collection lives for one request. Only reads span services, and each
// service owns its directory, index size cache and SQLite transactions.
type Collection struct {
	Services  []*Service
	Platforms *library.PlatformMap
}

func (c Collection) Overview(ctx context.Context) (Overview, error) {
	main := c.Services[0]
	if len(c.Services) == 1 {
		return main.Overview(ctx)
	}
	today := main.now().Local().Format(time.DateOnly)
	out := Overview{Snapshots: []Snapshot{}}
	seen := map[string]bool{}
	for _, s := range c.Services {
		part, err := s.overview(ctx, today)
		if err != nil {
			return Overview{}, err
		}
		if id := volume(s.root.Name()); !seen[id] {
			out.FreeBytes += part.FreeBytes
			seen[id] = true
		}
		out.Space.Files += part.Space.Files
		out.Space.Snapshots += part.Space.Snapshots
		out.Space.Index += part.Space.Index
		out.Space.Posts += part.Space.Posts
		out.Space.Other += part.Space.Other
		out.Space.Total += part.Space.Total
		for _, snap := range part.Snapshots {
			snap.DatabaseID = s.db.ID
			out.Snapshots = append(out.Snapshots, snap)
		}
		// Calendars are contiguous and all end on the same local date.
		if len(part.Days) > len(out.Days) {
			out.Days, part.Days = part.Days, out.Days
		}
		start := len(out.Days) - len(part.Days)
		for i, day := range part.Days {
			total := &out.Days[start+i]
			total.PostCount += day.PostCount
			total.FileCount += day.FileCount
			total.Bytes += day.Bytes
			total.Seconds += day.Seconds
			total.Views += day.Views
		}
	}
	out.growth()
	slices.SortFunc(out.Snapshots, func(a, b Snapshot) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID), cmp.Compare(a.DatabaseID, b.DatabaseID))
	})
	return out, nil
}

func (c Collection) mergedDay(ctx context.Context, day string, offset, limit int) (PostPage, error) {
	out := PostPage{Posts: []Archive{}}
	for _, s := range c.Services {
		// Any later row has at least offset+limit predecessors in this
		// library alone and cannot belong to the requested global page.
		part, err := s.day(ctx, day, 0, offset+limit)
		if err != nil {
			return PostPage{}, err
		}
		out.Total += part.Total
		for _, post := range part.Posts {
			post.DatabaseID = s.db.ID
			post.PlatformID = c.Platforms.DisplayID(post.PlatformID)
			out.Posts = append(out.Posts, post)
		}
	}
	slices.SortFunc(out.Posts, func(a, b Archive) int {
		return cmp.Or(b.ArchivedAt.Compare(a.ArchivedAt), cmp.Compare(b.ID, a.ID), cmp.Compare(a.DatabaseID, b.DatabaseID))
	})
	n := len(out.Posts)
	out.Posts = out.Posts[min(offset, n):min(offset+limit, n)]
	return out, nil
}

// A merged platform may have several local IDs, even within one library.
func (c Collection) each(scope Scope, visit func(*Service, Scope) error) error {
	if scope.PlatformID != "" && scope.AuthorID != "" {
		return library.InvalidField("authorId")
	}
	found := false
	for _, s := range c.Services {
		if scope.PlatformID != "" && len(c.Services) > 1 {
			for _, id := range c.Platforms.LocalIDs(s.db.ID, []string{scope.PlatformID}) {
				local := scope
				local.PlatformID = id
				if err := visit(s, local); err != nil {
					return err
				}
				found = true
			}
			continue
		}
		err := visit(s, scope)
		if scope.AuthorID != "" && err == library.ErrNotFound {
			continue
		}
		if err != nil {
			return err
		}
		if found && scope.AuthorID != "" {
			return library.ErrConflict
		}
		found = true
	}
	if !found {
		return library.ErrNotFound
	}
	return nil
}

func (c Collection) Space(ctx context.Context, scope Scope) (Space, error) {
	if len(c.Services) == 1 {
		return c.Services[0].Space(ctx, scope)
	}
	var out Space
	out.Children = []Node{}
	groups := map[string]int{}
	err := c.each(scope, func(s *Service, local Scope) error {
		part, err := s.Space(ctx, local)
		if err != nil {
			return err
		}
		if scope.AuthorID != "" {
			part.setOwner(s.db.ID)
			out = part
			return nil
		}
		out.ChildType = part.ChildType
		out.combine(part.Node)
		for _, node := range part.Children {
			node.setOwner(s.db.ID)
			if out.ChildType == "platform" {
				node.ID = c.Platforms.DisplayID(node.ID)
				node.DatabaseID = ""
				if i, ok := groups[node.ID]; ok {
					p := &out.Children[i]
					p.combine(node)
					p.Children = append(p.Children, node.Children...)
					continue
				}
				groups[node.ID] = len(out.Children)
			}
			out.Children = append(out.Children, node)
		}
		return nil
	})
	if err != nil {
		return Space{}, err
	}
	for _, pl := range c.Platforms.Platforms {
		if scope.PlatformID != "" && pl.ID == c.Platforms.DisplayID(scope.PlatformID) {
			out.ID, out.Name = pl.ID, pl.Name
		}
		if i, ok := groups[pl.ID]; ok {
			out.Children[i].Name = pl.Name
		}
	}
	out.arrange(false)
	return out, nil
}

func (n *Node) setOwner(id string) {
	n.DatabaseID = id
	for i := range n.Children {
		n.Children[i].setOwner(id)
	}
}

func (n *Node) combine(other Node) {
	n.AuthorCount += other.AuthorCount
	n.PostCount += other.PostCount
	if n.Types == nil {
		n.Types = map[string]Counts{}
	}
	n.add("", 0, other.AuxiliaryBytes)
	for category, counts := range other.Types {
		n.add(category, counts.FileCount, counts.Bytes)
	}
	for category, count := range other.PostTypes {
		if n.PostTypes == nil {
			n.PostTypes = map[string]int{}
		}
		n.PostTypes[category] += count
	}
}
