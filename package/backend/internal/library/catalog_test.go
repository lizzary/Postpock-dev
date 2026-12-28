package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"postpock/internal/events"
	"postpock/internal/store"
)

func (s *Service) CreateAuthor(ctx context.Context, in AuthorInput) (Author, error) {
	return s.SaveAuthor(ctx, newID("author"), true, in, nil)
}

func (s *Service) UpdateAuthor(ctx context.Context, id string, in AuthorInput) (Author, error) {
	return s.SaveAuthor(ctx, id, false, in, nil)
}

func testLibrary(t *testing.T) *Service {
	t.Helper()
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	db, err := store.Open(t.Context(), filepath.Join(dir, "postpock.db"), 4)
	if err != nil {
		t.Fatal(err)
	}
	s := New(db, root, &events.Bus{}, slog.Default())
	t.Cleanup(func() {
		s.Wait()
		if err := s.db.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func testAuthor(t *testing.T, s *Service) Author {
	t.Helper()
	author, err := s.CreateAuthor(t.Context(), AuthorInput{PlatformID: new("fanbox"), Name: new("Writer")})
	if err != nil {
		t.Fatal(err)
	}
	return author
}

func TestCatalog(t *testing.T) {
	s := testLibrary(t)
	ctx := t.Context()
	platforms, err := s.Platforms(ctx)
	if err != nil || len(platforms) != 4 || platforms[0].ID != "fanbox" || !platforms[3].Builtin {
		t.Fatalf("platforms: %+v %v", platforms, err)
	}
	for _, p := range platforms {
		if p.Connectable != (p.ID == "fanbox" || p.ID == "x") {
			t.Fatalf("wrong connection capability: %+v", p)
		}
	}
	p, err := s.CreatePlatform(ctx, PlatformInput{Name: new(" Custom "), AuthorURL: new("https://host.test/author/{id}")})
	if err != nil || p.Position != 4 || p.Builtin || p.Connectable || p.Name != "Custom" {
		t.Fatalf("custom: %+v %v", p, err)
	}
	if _, err := s.UpdatePlatform(ctx, p.ID, PlatformInput{URL: new("javascript:alert(1)")}); err == nil {
		t.Fatal("unsafe URL")
	}
	if _, err := s.OrderPlatforms(ctx, []string{p.ID, "x", "x", "patreon", "fanbox"}); err == nil {
		t.Fatal("duplicate platform")
	}
	platforms, err = s.OrderPlatforms(ctx, []string{p.ID, "x", "fantia", "patreon", "fanbox"})
	if err != nil || len(platforms) != 5 || platforms[0].Position != 0 {
		t.Fatalf("order: %v %v", platforms, err)
	}
	a, err := s.CreateAuthor(ctx, AuthorInput{PlatformID: &p.ID, Name: new("A"), Handle: new("abc def")})
	if err != nil || a.URL == nil || *a.URL != "https://host.test/author/abc%20def" || a.Header != nil {
		t.Fatalf("author: %+v %v", a, err)
	}
	post, err := s.CreatePost(ctx, a.ID, NewPost{Title: "one"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecordView(ctx, post.ID); err != nil {
		t.Fatal(err)
	}
	a, err = s.UpdateAuthor(ctx, a.ID, AuthorInput{Name: new("B"), Crop: new(0.2)})
	if err != nil || a.Name != "B" || a.Crop != 0.2 || a.PostCount != 1 {
		t.Fatalf("update: %+v %v", a, err)
	}
	if _, err := s.UpdateAuthor(ctx, a.ID, AuthorInput{PlatformID: new("missing")}); err == nil {
		t.Fatal("invalid platform")
	}
	b := testAuthor(t, s)
	if err := s.SaveView(ctx, "home", json.RawMessage(`{"authorOrder":["`+a.ID+`","`+b.ID+`"],"columns":3}`)); err != nil {
		t.Fatal(err)
	}
	home, err := s.Home(ctx)
	if err != nil || home.Overview.AuthorCount != 2 || home.Overview.PostCount != 1 || home.LastPost == nil ||
		home.LastPost.ID != post.ID || home.LastPost.TextRevision != 2 || home.LastPost.Revision != 1 || len(home.View) == 0 {
		t.Fatalf("home: %+v %v", home, err)
	}
	impact, err := s.Deletion(ctx, "platform", p.ID)
	if err != nil || impact.Restorable || impact.Unsaved != 3 || impact.AuthorCount != 1 || impact.PostCount != 1 {
		t.Fatalf("impact: %+v %v", impact, err)
	}
	if err := s.Delete(ctx, "platform", p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Author(ctx, a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing author: %v", err)
	}
	home, err = s.Home(ctx)
	if err != nil || home.LastPost != nil || len(home.Authors) != 1 || home.Overview.PostCount != 0 ||
		string(home.View) != `{"authorOrder":["`+b.ID+`"],"columns":3}` {
		t.Fatalf("home after delete: %+v %v", home, err)
	}
	if _, err := s.UpdatePlatform(ctx, "fanbox", PlatformInput{Name: new("Changed")}); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, "platform", "fanbox"); err != nil {
		t.Fatal(err)
	}
	platforms, err = s.Platforms(ctx)
	if err != nil || len(platforms) != 4 || platforms[0].Name != "Fanbox" {
		t.Fatalf("reset: %+v %v", platforms, err)
	}
	for i, p := range platforms {
		if p.Position != i {
			t.Fatalf("position: %+v", p)
		}
	}
	testAuthor(t, s)
}

func TestCatalogSummaries(t *testing.T) {
	ctx := t.Context()
	s := testLibrary(t)
	a := testAuthor(t, s)
	now := time.Date(2026, 12, 28, 8, 0, 0, 0, time.Local) // Monday
	s.now = func() time.Time { return now }
	p, err := s.CreatePost(ctx, a.ID, NewPost{Title: "Today", PublishedAt: &now, ArchivedAt: &now})
	if err != nil {
		t.Fatal(err)
	}
	before := now.Add(-9 * time.Hour)
	if _, err := s.CreatePost(ctx, a.ID, NewPost{Title: "Sunday", PublishedAt: &before, ArchivedAt: &before}); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO files(id,author_id,post_id,role,kind,size) VALUES
            ('cover',1,1,'cover','image',1),('img',1,1,'image','image',1),('vid',1,1,'video','video',1),
            ('sound',1,1,'audio','audio',1),('mp3',1,1,'attachment','audio',1),('zip',1,1,'attachment','attachment',1)`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordView(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	h, err := s.Home(ctx)
	if err != nil || h.LastViewedAt == nil || !h.LastViewedAt.Equal(now) || h.Overview.WeekPostCount != 1 {
		t.Fatalf("home: %+v, %v", h, err)
	}
	author := h.Authors[0]
	if author.LastPostAt == nil || !author.LastPostAt.Equal(now) || author.MediaCount != 4 {
		t.Fatalf("author: %+v", author)
	}
	page, err := s.Posts(ctx, a.ID, PostQuery{})
	if err != nil || len(page.Posts) != 2 {
		t.Fatalf("posts: %+v, %v", page, err)
	}
	first := page.Posts[0]
	if first.ID != p.ID || first.ImageCount != 1 || first.VideoCount != 1 || first.AudioCount != 1 || first.AttachmentCount != 2 {
		t.Fatalf("summary: %+v", first)
	}
}

func TestHomeAuthorOrders(t *testing.T) {
	ctx := t.Context()
	s := testLibrary(t)
	if err := s.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO authors(id,platform_id,name) VALUES
				('a',1,'雪'),('b',1,'a'),('c',1,'A'),('d',1,'B'),('e',1,'桜'),('f',1,'É'),('g',2,'aa');
			INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language) VALUES
				('p1',1,'A','a',10,1,'[]','en'),('p2',2,'B','b',20,2,'[]','en'),
				('p3',1,'C','c',11,3,'[]','en'),('p4',7,'D','d',30,4,'[]','en');`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	home, err := s.Home(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string][]string
	if err := json.Unmarshal(home.AuthorOrders, &got); err != nil {
		t.Fatal(err)
	}
	for mode, want := range map[string][]string{
		"recent": {"b", "a", "c", "d", "e", "f", "g"},
		"posts":  {"a", "b", "c", "d", "e", "f", "g"},
		"name":   {"b", "c", "d", "f", "e", "a", "g"},
	} {
		if !slices.Equal(got[mode], want) {
			t.Errorf("%s: got %v, want %v", mode, got[mode], want)
		}
	}
}

func TestHomeAndPostsWithTwentyThousandPosts(t *testing.T) {
	s := testLibrary(t)
	ctx := t.Context()
	if err := s.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `WITH RECURSIVE authors_to_add(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM authors_to_add WHERE i<500)
            INSERT INTO authors(id,platform_id,name) SELECT 'author_'||i,(i%4)+1,'Writer '||i FROM authors_to_add`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20000; i += 200 {
		if err := s.db.Write(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, `WITH RECURSIVE batch(i) AS (VALUES(?1) UNION ALL SELECT i+1 FROM batch WHERE i<?1+199)
                INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language)
                SELECT 'post_'||i,(i%500)+1,'Title'||i,'title'||i,i,i,'[]','en' FROM batch`, i); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `WITH attachments(i) AS (VALUES(1),(2),(3),(4),(5))
                INSERT INTO files(id,author_id,post_id,position,size)
                SELECT 'file_'||p.pk||'_'||i,p.author_id,p.pk,i,1024 FROM posts p,attachments WHERE p.pk>?`, i)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	home, err := s.Home(ctx)
	homeTime := time.Since(start)
	if err != nil || home.Overview.PostCount != 20000 || len(home.Authors) != 500 || home.Overview.FileCount != 100000 || home.Overview.Bytes != 102400000 {
		t.Fatalf("incomplete library: %+v %v", home.Overview, err)
	}
	start = time.Now()
	page, err := s.Posts(ctx, "author_1", PostQuery{})
	listTime := time.Since(start)
	if err != nil || page.Total != 40 || len(page.Posts) != 40 {
		t.Fatalf("incomplete page: %d %v", page.Total, err)
	}
	t.Logf("500 authors / 20000 posts / 100000 files: home %s, author page %s", homeTime, listTime)
	if homeTime > 200*time.Millisecond || listTime > 100*time.Millisecond {
		t.Error("query exceeded phase 2 budget")
	}
}
