package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

func TestCollectionPlatformsAndViews(t *testing.T) {
	ctx := t.Context()
	a, b, d := testLibrary(t), testLibrary(t), testLibrary(t)
	platform := func(s *Service, color string) Platform {
		t.Helper()
		p, err := s.CreatePlatform(ctx, PlatformInput{Name: new("Archive"), Color: &color})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	pa, pb := platform(a, "#111111"), platform(b, "#222222")
	author := func(s *Service, p Platform) Author {
		t.Helper()
		row, err := s.CreateAuthor(ctx, AuthorInput{Name: new("Same"), PlatformID: &p.ID})
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	aa, ab := author(a, pa), author(b, pb)
	c := Collection{a, b, d}
	m, err := c.VisiblePlatforms(ctx)
	if err != nil || len(m.Platforms) != 5 || m.Platforms[4].Color != pa.Color || m.DisplayID(pb.ID) != pa.ID {
		t.Fatalf("platforms %+v %v", m, err)
	}
	if id, err := m.LocalPlatform(b.DatabaseID(), pa.ID); err != nil || id != pb.ID {
		t.Fatalf("local: %q %v", id, err)
	}
	if _, err := m.LocalPlatform(d.DatabaseID(), pa.ID); err == nil {
		t.Fatal("accepted nonexistent target platform")
	}
	ids := []string{pa.ID, "fanbox", "x", "fantia", "patreon"}
	if _, err := c.OrderPlatforms(ctx, ids); err != nil {
		t.Fatal(err)
	}
	if list, err := a.Platforms(ctx); err != nil || list[0].ID != "fanbox" {
		t.Fatal("reordered single library", list, err)
	}
	if err := b.SaveView(ctx, "home", json.RawMessage(`{"columns":1}`)); err != nil {
		t.Fatal(err)
	}
	layout := json.RawMessage(fmt.Sprintf(`{"authorOrder":[%q,%q],"columns":4}`, ab.ID, aa.ID))
	for _, scope := range []string{"home", "media:platform:" + pa.ID, "export:home"} {
		if err := c.SaveView(ctx, scope, layout); err != nil {
			t.Fatal(err)
		}
		if got, err := c.View(ctx, scope); err != nil || string(got) != string(layout) {
			t.Fatal(scope, string(got), err)
		}
	}
	if err := c.SaveView(ctx, "home", json.RawMessage(fmt.Sprintf(`{"authorOrder":[%q,%q]}`, aa.ID, aa.ID))); err == nil {
		t.Fatal("accepted duplicate author references")
	}
	if got, err := b.View(ctx, "home"); err != nil || string(got) != `{"columns":1}` {
		t.Fatal("changed secondary preferences", string(got), err)
	}
	if got, err := a.View(ctx, "home"); err != nil || got != nil {
		t.Fatal("changed primary single-library preferences", string(got), err)
	}
	if got, err := (Collection{a, d}).View(ctx, "home"); err != nil || string(got) != fmt.Sprintf(`{"authorOrder":[%q],"columns":4}`, aa.ID) {
		t.Fatal("detached author remains", string(got), err)
	}
	post, err := b.CreatePost(ctx, ab.ID, NewPost{Title: "Archive B"})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.RecordView(ctx, post.ID); err != nil {
		t.Fatal(err)
	}
	home, err := c.Home(ctx)
	if err != nil || home.Overview.AuthorCount != 2 || home.Overview.PostCount != 1 || len(home.Authors) != 2 || home.Platforms[0].ID != pa.ID ||
		home.Authors[1].PlatformID != pa.ID || home.Authors[1].LocalPlatformID != pb.ID || home.Authors[1].DatabaseID != b.DatabaseID() ||
		home.LastPost == nil || home.LastPost.ID != post.ID || home.AuthorRanks()[ab.ID] != 0 {
		t.Fatalf("home: %+v, %v", home, err)
	}
	if posts, err := c.Sample(ctx, false, 1); err != nil || len(posts) != 1 || posts[0].ID != post.ID {
		t.Fatal(posts, err)
	}
	if posts, err := c.Sample(ctx, true, 6); err != nil || len(posts) != 0 {
		t.Fatal(posts, err)
	}
	export := json.RawMessage(fmt.Sprintf(`{"authorIds":[%q,%q],"postIds":[%q],"template":"Archive"}`, aa.ID, ab.ID, post.ID))
	if err := c.SaveView(ctx, "export:home", export); err != nil {
		t.Fatal(err)
	}
	if got, err := (Collection{a, d}).View(ctx, "export:home"); err != nil || string(got) != fmt.Sprintf(`{"authorIds":[%q],"postIds":[],"template":"Archive"}`, aa.ID) {
		t.Fatal("missing post retained in export", string(got), err)
	}
	if got, err := c.View(ctx, "export:home"); err != nil || string(got) != string(export) {
		t.Fatal("lost export after remount", string(got), err)
	}
	if err := b.Delete(ctx, "author", ab.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := c.View(ctx, "home"); err != nil || string(got) != fmt.Sprintf(`{"authorOrder":[%q],"columns":4}`, aa.ID) {
		t.Fatal("deleted author remains", string(got), err)
	}
}

func TestCollectionRecentVisits(t *testing.T) {
	ctx := t.Context()
	a, b := testLibrary(t), testLibrary(t)
	c := Collection{a, b}
	now := time.Unix(50000, 0)
	a.now = func() time.Time { return now }
	b.now = a.now
	create := func(s *Service) Post {
		t.Helper()
		post, err := s.CreatePost(ctx, testAuthor(t, s).ID, NewPost{Title: "A post"})
		if err != nil {
			t.Fatal(err)
		}
		return post
	}
	first, second := create(a), create(b)
	for _, step := range []struct {
		db   *Service
		post Post
	}{{a, first}, {b, second}, {a, first}} {
		now = now.Add(time.Minute)
		if err := step.db.RecordView(ctx, step.post.ID); err != nil {
			t.Fatal(err)
		}
		h, err := c.Home(ctx)
		if err != nil || h.LastPost == nil || h.LastPost.ID != step.post.ID || h.LastViewedAt == nil || !h.LastViewedAt.Equal(now) {
			t.Fatalf("lost recent view: %+v %v", h, err)
		}
	}
}

func TestCollectionFavorites(t *testing.T) {
	ctx := t.Context()
	a, b := testLibrary(t), testLibrary(t)
	c := Collection{a, b}
	a.now = func() time.Time { return time.Unix(10000, 0) }
	b.now = func() time.Time { return time.Unix(20000, 0) }
	first, err := a.CreatePost(ctx, testAuthor(t, a).ID, NewPost{Title: "First", PublishedAt: new(a.now())})
	if err != nil {
		t.Fatal(err)
	}
	last, err := b.CreatePost(ctx, testAuthor(t, b).ID, NewPost{Title: "Last", PublishedAt: new(b.now())})
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{first.ID, last.ID}
	if err := c.ChangeFavorites(ctx, FavoriteChange{Add: []string{first.ID, "unknown"}}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if got, err := c.Favorites(ctx, "", ""); err != nil || len(got.IDs) != 0 {
		t.Fatal(got, err)
	}
	if err := c.ChangeFavorites(ctx, FavoriteChange{Add: ids}); err != nil {
		t.Fatal(err)
	}
	if got, err := c.Favorites(ctx, "", ""); err != nil || !slices.Equal(got.IDs, ids) {
		t.Fatal("lost cross-library input order", got, err)
	}
	reversed := []string{last.ID, first.ID}
	if err := c.OrderFavorites(ctx, reversed); err != nil {
		t.Fatal(err)
	}
	for _, sort := range []string{"custom", "name", "added-asc", "added-desc", "author", "published-desc"} {
		want := ids
		if sort == "custom" || sort == "author" || sort == "published-desc" {
			want = reversed
		}
		got, err := c.Favorites(ctx, sort, "post")
		if err != nil || !slices.Equal(got.IDs, want) {
			t.Fatalf("sort %s got %+v want %v err %v", sort, got, want, err)
		}
	}
	if items, err := c.FavoriteItems(ctx, ids); err != nil || len(items) != 2 || items[0].ID != first.ID || items[1].DatabaseID != b.DatabaseID() {
		t.Fatal(items, err)
	}
	if err := c.ChangeFavorites(ctx, FavoriteChange{Remove: ids[:1]}); err != nil {
		t.Fatal(err)
	}
	if got, err := b.Favorites(ctx, "custom", ""); err != nil || !slices.Equal(got.IDs, ids[1:]) {
		t.Fatal(got, err)
	}
	if err := c.ChangeFavorites(ctx, FavoriteChange{Add: ids[:1]}); err != nil {
		t.Fatal(err)
	}
	if got, err := c.Favorites(ctx, "custom", ""); err != nil || !slices.Equal(got.IDs, reversed) {
		t.Fatal(got, err)
	}
}
