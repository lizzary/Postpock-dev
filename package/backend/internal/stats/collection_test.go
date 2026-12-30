package stats

import (
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"postpock/internal/library"
)

// Each library uses the same numeric primary keys, author name and platform
// name but different public IDs. Archives and files interleave by size/date.
func pair(t *testing.T) Collection {
	t.Helper()
	services := []*Service{fixture(t), fixture(t)}
	var libraries library.Collection
	for i, s := range services {
		libraries = append(libraries, library.New(s.db, s.root, s.bus, nil))
		seed(t, s, "INSERT INTO platforms(id,name) VALUES(?, 'Source')", fmt.Sprintf("local-%d", i))
		seed(t, s, "INSERT INTO authors(id,name,platform_id) VALUES(?, 'Author',5)", fmt.Sprintf("author_%026d", i))
		for j := range 2 {
			n := j*2 + i
			seed(t, s, "INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language) VALUES(?,1,'Title','title',0,?,'[]','zh')",
				fmt.Sprintf("post_%026d", n), s.now().Add(-time.Duration(n)*time.Minute).UnixMilli())
			seed(t, s, "INSERT INTO files(id,author_id,post_id,role,extension,size) VALUES(?,1,?,'attachment',?,?)",
				fmt.Sprintf("file_%026d", n), j+1, []string{"ZIP", "zip", "jpg", "pdf"}[n], (4-n)*90)
		}
		seed(t, s, "INSERT INTO activity_days(day,seconds,views) VALUES('2024-03-01',?,?)", 10+i, 1+i)
		seed(t, s, "INSERT INTO snapshots(id,name,created_at,source,commit_hash,hidden,authors,posts,changes,previews) VALUES('one','snapshot',?,'created','one',0,0,0,'{}','[]')", s.now().AddDate(0, 0, -2*i).UnixMilli())
	}
	p, err := libraries.VisiblePlatforms(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return Collection{Services: services, Platforms: p}
}

func TestCollectionOverviewAndDay(t *testing.T) {
	c := pair(t)
	ctx := t.Context()
	a, b := c.Services[0], c.Services[1]
	o, err := c.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Days) != 3 || o.Days[1].Day != "2024-02-29" || o.Days[1].PostCount != 0 ||
		o.Days[2] != (Day{Day: "2024-03-01", PostCount: 4, FileCount: 4, Bytes: 900, Seconds: 21, Views: 3}) || o.AverageDailyBytes != 10 {
		t.Fatalf("calendar %+v", o)
	}
	if len(o.Snapshots) != 2 || o.Snapshots[0].DatabaseID != b.db.ID || o.Snapshots[1].DatabaseID != a.db.ID || o.Space.Snapshots != 14 {
		t.Fatalf("snapshots %+v", o)
	}
	var total int64
	for _, s := range c.Services {
		local, err := s.Overview(ctx)
		if err != nil {
			t.Fatal(err)
		}
		total += local.Space.Total
		if volume(a.root.Name()) == volume(b.root.Name()) && o.FreeBytes > local.FreeBytes+local.FreeBytes/2 {
			t.Fatalf("free space counted twice: got %d, one drive %d", o.FreeBytes, local.FreeBytes)
		}
	}
	if o.Space.Total != total || o.Space.Index+o.Space.Posts+o.Space.Other+o.Space.Snapshots+o.Space.Files != total {
		t.Fatalf("disk %+v, want %d", o.Space, total)
	}
	page, err := c.Day(ctx, "2024-03-01", Page{Number: 2, Size: 2})
	if err != nil || page.Total != 4 || len(page.Posts) != 2 || page.Posts[0].DatabaseID != a.db.ID ||
		page.Posts[0].Bytes != 180 || page.Posts[1].DatabaseID != b.db.ID || page.Posts[1].PlatformID != "local-0" || page.Posts[1].Bytes != 90 {
		t.Fatalf("page %+v, %v", page, err)
	}
	if page, err := c.Day(ctx, "2024-03-01", Page{Number: math.MaxInt, Size: 1}); err != nil || page.Total != 4 || len(page.Posts) != 0 {
		t.Fatal(page, err)
	}
}

func TestCollectionSpaceAndFileDistribution(t *testing.T) {
	c := pair(t)
	ctx := t.Context()
	a, b := c.Services[0], c.Services[1]
	seed(t, b, "INSERT INTO files(id,author_id,role,extension,size) VALUES('profile',1,'cover','jpg',20)")
	whole, err := c.Space(ctx, Scope{Details: true})
	if err != nil || len(whole.Children) != 5 || whole.PostCount != 4 || whole.FileCount != 4 || whole.AuthorCount != 2 || whole.Bytes != 920 || whole.AuxiliaryBytes != 20 ||
		whole.PostTypes["archive"] != 2 || whole.Types["archive"].Bytes != 630 {
		t.Fatalf("whole %+v, %v", whole, err)
	}
	platform := whole.Children[0]
	if platform.ID != "local-0" || platform.Bytes != 920 || len(platform.Children) != 2 || platform.Children[0].DatabaseID != a.db.ID ||
		platform.Children[1].DatabaseID != b.db.ID || platform.Children[0].Name != platform.Children[1].Name {
		t.Fatalf("platform %+v", platform)
	}
	drill, err := c.Space(ctx, Scope{PlatformID: "local-1", Details: true})
	if err != nil || drill.ID != "local-0" || len(drill.Children) != 2 || len(drill.Children[1].Children) != 2 ||
		drill.Children[1].Children[0].DatabaseID != b.db.ID {
		t.Fatalf("drill %+v, %v", drill, err)
	}
	sub, err := c.Space(ctx, Scope{AuthorID: platform.Children[1].ID})
	if err != nil || sub.DatabaseID != b.db.ID || sub.PostCount != 2 || sub.Bytes != 380 {
		t.Fatal(sub, err)
	}
	p, err := c.Files(ctx, FileQuery{Scope: Scope{PlatformID: "local-0"}, Page: Page{Number: 2, Size: 2}})
	if err != nil || p.Total != 4 || len(p.Files) != 2 || p.Files[0].Size != 180 || p.Files[1].Size != 90 || p.Files[1].DatabaseID != b.db.ID ||
		p.Files[1].PlatformID != "local-0" || p.Sizes[0].FileCount != 4 || len(p.Extensions) != 3 || p.Extensions[0].Bytes != 630 {
		t.Fatal(p, err)
	}
	p, err = c.Files(ctx, FileQuery{Extension: ".ZIP", Page: Page{Number: 2, Size: 1}})
	if err != nil || p.Total != 2 || len(p.Files) != 1 || p.Files[0].Size != 270 || p.Files[0].DatabaseID != b.db.ID ||
		p.Sizes[0].FileCount != 2 || len(p.Extensions) != 3 {
		t.Fatal(p, err)
	}
	for _, scope := range []Scope{{AuthorID: "bad"}, {PlatformID: "bad"}} {
		if _, err := c.Space(ctx, scope); !errors.Is(err, library.ErrNotFound) {
			t.Fatal(err)
		}
		if _, err := c.Files(ctx, FileQuery{Scope: scope}); !errors.Is(err, library.ErrNotFound) {
			t.Fatal(err)
		}
	}
}

func TestCollectionTiesAndMissing(t *testing.T) {
	c := pair(t)
	ctx := t.Context()
	b := c.Services[1]
	// Both copies have the same public ID. Their owners must remain visible,
	// and an ambiguous author lookup cannot silently pick one copy.
	seed(t, b, "UPDATE authors SET id=?", fmt.Sprintf("author_%026d", 0))
	for _, s := range c.Services {
		seed(t, s, "UPDATE files SET id='tied',size=900 WHERE pk=1")
	}
	page, err := c.Files(ctx, FileQuery{Page: Page{Size: 2}})
	if err != nil || len(page.Files) != 2 || page.Files[0].ID != "tied" || page.Files[1].ID != "tied" || page.Files[0].DatabaseID >= page.Files[1].DatabaseID {
		t.Fatal(page, err)
	}
	if _, err := c.Space(ctx, Scope{AuthorID: fmt.Sprintf("author_%026d", 0)}); !errors.Is(err, library.ErrConflict) {
		t.Fatal(err)
	}
	missing, err := c.Files(ctx, FileQuery{PostID: "missing"})
	if err != nil || missing.Total != 0 || len(missing.Files) != 0 || len(missing.Sizes) != 5 {
		t.Fatal(missing, err)
	}
}
