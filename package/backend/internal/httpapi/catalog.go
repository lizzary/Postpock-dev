package httpapi

import (
	"strings"

	"postpock/internal/library"
)

func (s Services) Libraries() library.Collection {
	members := s.All()
	c := make(library.Collection, len(members))
	for i, member := range members {
		c[i] = member.Library
	}
	return c
}

func savePlatform(o operation, in library.PlatformInput) (any, error) {
	var p library.Platform
	var err error
	if o.id == "" {
		p, err = o.Library.CreatePlatform(o, in)
	} else {
		p, err = o.Library.UpdatePlatform(o, o.id, in)
	}
	if len(o.Members) > 1 {
		p.DatabaseID = o.ID
	}
	return p, err
}

// The platform presented by the combined page can have a different ID in
// the selected author's library. Keep that library as the only write target.
func (o operation) platformMap() (*library.PlatformMap, error) {
	if len(o.Members) < 2 {
		return nil, nil
	}
	s := o.Services
	s.Selected = false
	return s.Libraries().VisiblePlatforms(o)
}

func saveAuthor(o operation, in library.AuthorInput) (any, error) {
	m, err := o.platformMap()
	if err != nil {
		return nil, err
	}
	if m != nil && in.PlatformID != nil {
		// A platform is shown once for all libraries, but an author needs it in
		// their own one, which has to be complete without the others.
		if p := m.Missing(o.ID, *in.PlatformID); p != nil {
			look := library.PlatformInput{Name: &p.Name, Color: &p.Color, Icon: p.Icon, URL: p.URL, AuthorURL: p.AuthorURL}
			if _, err := o.Library.CreatePlatform(o, look); err != nil {
				return nil, err
			}
			if m, err = o.platformMap(); err != nil {
				return nil, err
			}
		}
		id, err := m.LocalPlatform(o.ID, *in.PlatformID)
		if err != nil {
			return nil, err
		}
		in.PlatformID = &id
	}
	a, err := o.Files.Author(o, o.id, in)
	if err == nil && m != nil {
		m.Present(&a, o.ID)
	}
	return a, err
}

func readAuthor(o operation) (any, error) {
	a, err := o.Library.Author(o, o.id)
	if err != nil {
		return nil, err
	}
	m, err := o.platformMap()
	if m != nil {
		m.Present(&a, o.ID)
	}
	return a, err
}

func randomPost(o operation) (any, error) {
	author := o.q.Get("authorId")
	if len(o.All()) == 1 {
		return o.Library.RandomPost(o, author)
	}
	if author != "" {
		d, err := o.Owner(o, "author", author)
		if err != nil {
			return nil, err
		}
		p, err := d.Library.RandomPost(o, author)
		p.DatabaseID = d.ID
		return p, err
	}
	posts, err := o.Libraries().Sample(o, false, 1)
	if err != nil {
		return nil, err
	}
	if len(posts) == 0 {
		return nil, library.ErrNotFound
	}
	return posts[0], nil
}

func postCovers(o operation, limit int) (any, error) {
	author := o.q.Get("authorId")
	if len(o.All()) == 1 {
		return o.Library.Covers(o, author, limit)
	}
	if author == "" {
		return o.Libraries().Sample(o, true, limit)
	}
	d, err := o.Owner(o, "author", author)
	if err != nil {
		return nil, err
	}
	items, err := d.Library.Covers(o, author, limit)
	for i := range items {
		items[i].DatabaseID = d.ID
	}
	return items, err
}

func viewLibraries(o operation) (library.Collection, error) {
	if len(o.Members) > 1 {
		for _, prefix := range []string{"author:", "media:author:", "export:author:"} {
			if id, ok := strings.CutPrefix(o.id, prefix); ok && id != "" {
				d, err := o.Owner(o, "author", id)
				if err != nil {
					return nil, err
				}
				return library.Collection{d.Library}, nil
			}
		}
	}
	// Global layout always belongs to the primary, even if the caller
	// supplied a database hint for its displayed content.
	o.Selected = false
	return o.Libraries(), nil
}
