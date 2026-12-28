package stats

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"postpock/internal/events"
	"postpock/internal/store"
)

func fixture(t *testing.T) *Service {
	t.Helper()
	base := t.TempDir()
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	db, err := store.Open(t.Context(), filepath.Join(base, "postpock.db"), 4)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := root.Mkdir("history", 0700); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("history/HEAD", []byte("history"), 0600); err != nil {
		t.Fatal(err)
	}
	s := New(db, root, new(events.Bus), func(context.Context) (int64, error) {
		fi, err := root.Stat("history/HEAD")
		if err != nil {
			return 0, err
		}
		return fi.Size(), nil
	})
	s.now = func() time.Time { return time.Date(2024, time.March, 1, 12, 0, 0, 0, time.Local) }
	return s
}

func seed(t *testing.T, s *Service, statement string, args ...any) {
	t.Helper()
	if err := s.db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(t.Context(), statement, args...)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCalendarAndDisk(t *testing.T) {
	s := fixture(t)
	ctx := t.Context()
	now := s.now()
	seed(t, s, `INSERT INTO snapshots(id,name,created_at,source,commit_hash,hidden,authors,posts,changes,previews) VALUES
		('one','visible',?,'created','one',0,0,0,'{}','[]'),('two','hidden',?,'created','two',1,0,0,'{}','[]')`,
		now.AddDate(0, 0, -91).UnixMilli(), now.AddDate(0, 0, -120).UnixMilli())
	seed(t, s, `INSERT INTO authors(id,name,platform_id) VALUES ('author_00000000000000000000000001','A',1)`)
	seed(t, s, `INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language) VALUES
		('post_00000000000000000000000001',1,'old','old',0,?,'[]','zh'),
		('post_00000000000000000000000002',1,'inside','inside',0,?,'[]','zh'),
		('post_00000000000000000000000003',1,'leap','leap',0,?,'[]','zh')`,
		now.AddDate(0, 0, -90).UnixMilli(), now.AddDate(0, 0, -89).UnixMilli(), now.AddDate(0, 0, -1).UnixMilli())
	seed(t, s, `INSERT INTO files(id,author_id,post_id,role,extension,size) VALUES
		('file_00000000000000000000000001',1,1,'cover','png',10),
		('file_00000000000000000000000002',1,2,'image','png',90),
		('file_00000000000000000000000003',1,2,'linkImage','png',20)`)
	// Keep one missing original and some unreferenced bytes. The on-disk
	// report uses physical lengths while archive counts use the catalog.
	const dir = "media/author_00000000000000000000000001/post_00000000000000000000000002/"
	if err := s.root.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for filename, size := range map[string]int{"file_00000000000000000000000002.png": 90, "file_00000000000000000000000003.png": 20, "orphan": 12} {
		if err := s.root.WriteFile(dir+filename, make([]byte, size), 0600); err != nil {
			t.Fatal(err)
		}
	}

	sub := s.bus.Subscribe()
	defer sub.Close()
	var g sync.WaitGroup
	for range 10 {
		g.Go(func() {
			if err := s.Usage(ctx, 121); err != nil {
				t.Error(err)
			}
		})
	}
	g.Wait()
	if changes := sub.Drain(); len(changes) != 1 || changes[0].Topic != events.Stats {
		t.Fatal(changes)
	}

	o, err := s.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Days) != 92 || len(o.Snapshots) != 1 || o.Snapshots[0].Name != "visible" || o.AverageDailyBytes != 1 ||
		o.Days[2].PostCount != 1 || o.Days[2].Bytes != 90 || o.Days[2].FileCount != 1 || o.Days[89].PostCount != 0 ||
		o.Days[90].Day != "2024-02-29" || o.Days[90].PostCount != 1 || o.Days[91].Seconds != 1200 {
		t.Fatalf("unexpected calendar %+v", o)
	}
	var total int64
	err = filepath.Walk(s.root.Name(), func(_ string, info fs.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	d := o.Space
	if d.Index <= 0 || d.Posts <= 0 || d.Files != 110 || d.Other != 12 || d.Snapshots != 7 || d.Total != total ||
		d.Index+d.Posts+d.Files+d.Other+d.Snapshots != total {
		t.Fatalf("disk %+v total %d", d, total)
	}
	seed(t, s, `INSERT INTO fts_posts(rowid,title,body,notes) VALUES(1,'old',?,'')`, strings.Repeat("abc", 20000))
	s.now = func() time.Time { return now.Add(9 * time.Minute) }
	cached, err := s.Overview(ctx)
	if err != nil || cached.Space.Index != d.Index {
		t.Fatalf("cached %+v %v", cached.Space, err)
	}
	s.now = func() time.Time { return now.Add(10 * time.Minute) }
	fresh, err := s.Overview(ctx)
	if err != nil || fresh.Space.Index <= d.Index {
		t.Fatalf("fresh %+v %v", fresh.Space, err)
	}
}

func TestFileRangesAndScopedBreakdown(t *testing.T) {
	s := fixture(t)
	ctx := t.Context()
	seed(t, s, `INSERT INTO authors(id,name,platform_id) VALUES ('a','A',1),('b','B',2),('c','C',1);
		INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language) VALUES
		('pa',1,'Article A','a',0,0,'[]','zh'),('pb',2,'Article B','b',0,0,'[]','zh');
		INSERT INTO files(id,author_id,post_id,extension,role,size) VALUES ('profile',1,NULL,'jpg','cover',100),
		('preview',1,1,'png','videoCover',400),('b-archive',2,2,'zip','attachment',100)`)
	for i, ext := range []string{"", "PSD", "psd", "mp4", "JPG", "mp3", "PDF"} {
		sz := []int64{0, 1 << 20, 10 << 20, 100 << 20, 1 << 30, 1 << 30, 1 << 30}[i]
		seed(t, s, `INSERT INTO files(id,author_id,post_id,extension,role,size) VALUES(?,1,1,?,'attachment',?)`, fmt.Sprint(i), ext, sz)
	}
	space, err := s.Space(ctx, Scope{})
	if err != nil || space.FileCount != 8 || len(space.Types) != 7 || len(space.Children) != 4 || space.PostCount != 2 || space.AuthorCount != 3 ||
		space.Children[0].ID != "fanbox" || space.Children[0].Types["project"].FileCount != 2 || space.AuxiliaryBytes != 500 {
		t.Fatalf("whole %+v %v", space, err)
	}
	platform, err := s.Space(ctx, Scope{PlatformID: "fanbox"})
	if err != nil || platform.FileCount != 7 || len(platform.Children) != 2 || platform.Children[0].ID != "a" ||
		platform.Children[1].Bytes != 0 || platform.Children[1].PostCount != 0 {
		t.Fatalf("platform %+v %v", platform, err)
	}
	author, err := s.Space(ctx, Scope{AuthorID: "a"})
	if err != nil || len(author.Children) != 1 || author.Bytes != platform.Bytes || author.Children[0].Bytes != author.Bytes-100 ||
		author.Children[0].AuxiliaryBytes != 400 || author.Children[0].ID != "pa" {
		t.Fatalf("author %+v %v", author, err)
	}
	page, err := s.Files(ctx, FileQuery{Scope: Scope{AuthorID: "a"}, Page: Page{Number: 2, Size: 2}})
	if err != nil || page.Total != 7 || len(page.Files) != 2 || page.Files[0].ID != "6" || page.Files[1].ID != "3" ||
		len(page.Sizes) != 5 || len(page.Extensions) != 6 || page.Bytes != author.Bytes-500 {
		t.Fatalf("files %+v %v", page, err)
	}
	for i, want := range []int{1, 1, 1, 1, 3} {
		if page.Sizes[i].FileCount != want {
			t.Fatal(page.Sizes)
		}
	}
	matched, err := s.Files(ctx, FileQuery{Scope: Scope{PlatformID: "fanbox"}, Type: "project", Extension: ".pSd", Size: "10to100MiB"})
	if err != nil || matched.Total != 1 || len(matched.Files) != 1 || matched.Files[0].ID != "2" || matched.Sizes[1].FileCount != 1 ||
		len(matched.Extensions) != 1 || matched.Extensions[0].Bytes != 10<<20 {
		t.Fatalf("match %+v %v", matched, err)
	}
	bare, err := s.Files(ctx, FileQuery{Extension: "."})
	if err != nil || bare.Total != 1 || len(bare.Files) != 1 || bare.Files[0].ID != "0" {
		t.Fatal(bare, err)
	}
}

func TestSpaceDetails(t *testing.T) {
	s := fixture(t)
	ctx := t.Context()
	seed(t, s, `INSERT INTO authors(id,name,platform_id) VALUES ('a','A',1),('b','B',1),('c','C',2);
		INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language) VALUES
		('pa',1,'Article A','a',0,0,'[]','zh'),('pb',1,'Article B','b',0,0,'[]','zh'),('pc',3,'Text only','c',0,0,'[]','zh');
		INSERT INTO files(id,author_id,post_id,extension,role,size,position) VALUES
		('profile',1,NULL,'jpg','cover',100,NULL),('auxiliary',1,1,'png','videoCover',500,NULL),
		('picture',1,1,'jpg','image',60,1),('more',1,1,'png','image',30,2),('archive',1,1,'zip','attachment',80,3),
		('large',1,2,'zip','attachment',100,1)`)
	whole, err := s.Space(ctx, Scope{Details: true})
	if err != nil || whole.PostTypes["other"] != 1 || whole.PostTypes["image"] != 1 || whole.PostTypes["archive"] != 1 ||
		whole.FileCount != 4 || whole.AuxiliaryBytes != 600 || whole.Bytes != 870 {
		t.Fatalf("whole %+v %v", whole, err)
	}
	group := whole.Children[0]
	if group.ID != "fanbox" || len(group.Children) != 2 || group.Children[0].ID != "a" ||
		group.Children[0].PostTypes["image"] != 1 || group.Children[1].ID != "b" || group.Children[1].PostCount != 0 {
		t.Fatalf("group %+v", group)
	}
	platform, err := s.Space(ctx, Scope{PlatformID: "fanbox", Details: true})
	if err != nil || len(platform.Children[0].Children) != 2 || platform.PostTypes["archive"] != 1 {
		t.Fatalf("platform %+v %v", platform, err)
	}
	post := platform.Children[0].Children[0]
	if post.ID != "pa" || post.Bytes != 670 || post.FileCount != 3 || post.CoverID == nil || *post.CoverID != "picture" ||
		post.PostTypes["image"] != 1 || post.AuxiliaryBytes != 500 {
		t.Fatalf("post %+v", post)
	}
	author, err := s.Space(ctx, Scope{AuthorID: "a", Details: true})
	if err != nil || author.Children[0].Bytes != post.Bytes || author.Children[1].PostTypes["archive"] != 1 || author.Bytes != group.Bytes {
		t.Fatalf("author %+v %v", author, err)
	}
}
