package library

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"postpock/internal/content"
	"postpock/internal/filestore"
)

func (s *Service) CreatePost(ctx context.Context, author string, in NewPost) (Post, error) {
	e, err := s.PreparePost(ctx, newID("post"), author, in.Patch(), nil)
	if err != nil {
		return Post{}, err
	}
	return s.SavePost(ctx, e, "")
}

func (s *Service) UpdatePost(ctx context.Context, id string, in PostPatch) (Post, error) {
	e, err := s.PreparePost(ctx, id, "", in, nil)
	if err != nil {
		return Post{}, err
	}
	return s.SavePost(ctx, e, "")
}

func paragraph(text string) content.Body {
	return content.Body{{Type: "paragraph", Runs: []content.Run{{Text: text}}}}
}

// 以真实数据库写入本地原版，验证编辑行为不依赖网络。
func archiveOriginal(t *testing.T, s *Service, p Post, remoteID string) string {
	t.Helper()
	files := make(map[string]bool, len(p.Files))
	for _, f := range p.Files {
		files[f.ID] = true
	}
	body, err := p.Body.Encode(files)
	if err != nil {
		t.Fatal(err)
	}
	o := content.Original{Title: p.Title, Subtitle: p.Subtitle, PublishedAt: p.PublishedAt.UnixMilli(), Body: body}
	hash, fingerprint := o.SourceHash(nil, nil, nil), o.Fingerprint()
	if err := s.db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE posts SET remote_id=?,source_hash=?,fingerprint=? WHERE id=?", remoteID, hash, fingerprint, p.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return hash
}

func TestPostEditAndFTS(t *testing.T) {
	ctx := t.Context()
	s := testLibrary(t)
	author := testAuthor(t, s)
	p, err := s.CreatePost(ctx, author.ID, NewPost{Title: "ＨＥＬＬＯ", Subtitle: "世界", Body: paragraph("おはよう　ABC")})
	if err != nil {
		t.Fatal(err)
	}
	if p.Revision != 1 || p.TextRevision != 1 || p.EditedAt != nil || p.LocalModified || p.Language != "ja" {
		t.Fatalf("new: %+v", p)
	}
	hash := archiveOriginal(t, s, p, "123")
	if err := s.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE fts_posts SET notes='note 1' WHERE rowid=(SELECT pk FROM posts WHERE id=?)", p.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	checkIndex := func(query, title, body string) {
		t.Helper()
		var gotTitle, gotBody, gotNotes, gotHash string
		if err := s.db.Read(ctx, func(tx *sql.Tx) error {
			return tx.QueryRow(`SELECT f.title,f.body,f.notes,p.source_hash FROM fts_posts f
                JOIN posts p ON p.pk=f.rowid WHERE p.id=? AND fts_posts MATCH ?`, p.ID, query).
				Scan(&gotTitle, &gotBody, &gotNotes, &gotHash)
		}); err != nil {
			t.Fatal(err)
		}
		if gotTitle != title || gotBody != body || gotNotes != "note 1" || gotHash != hash {
			t.Fatalf("index or original changed: %q %q %q %s", gotTitle, gotBody, gotNotes, gotHash)
		}
	}
	checkIndex("hello", "hello 世界", "おはよう abc")
	title := "Changed"
	edited, err := s.UpdatePost(ctx, p.ID, PostPatch{Revision: 1, Title: &title})
	if err != nil || !edited.LocalModified || edited.Revision != 2 || edited.TextRevision != 2 || edited.EditedAt == nil {
		t.Fatalf("edit: %+v, %v", edited, err)
	}
	checkIndex("changed", "changed 世界", "おはよう abc")
	if _, err := s.UpdatePost(ctx, p.ID, PostPatch{Revision: 1, Title: &title}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale save: %v", err)
	}
	reverted, err := s.UpdatePost(ctx, p.ID, PostPatch{Revision: 2, Title: &p.Title})
	if err != nil || reverted.LocalModified || reverted.Revision != 3 || reverted.TextRevision != 3 {
		t.Fatalf("revert: %+v, %v", reverted, err)
	}
	archived := p.ArchivedAt.Add(-time.Hour)
	current, err := s.UpdatePost(ctx, p.ID, PostPatch{Revision: 3, ArchivedAt: &archived})
	if err != nil || current.LocalModified || current.Revision != 4 || current.TextRevision != 3 || !current.ArchivedAt.Equal(archived) {
		t.Fatalf("archive: %+v, %v", current, err)
	}
	newBody := paragraph("Replaced")
	if changed, err := s.UpdatePost(ctx, p.ID, PostPatch{Revision: 4, Body: &newBody}); err != nil || !changed.LocalModified || changed.TextRevision != 4 {
		t.Fatalf("body: %+v, %v", changed, err)
	}
	checkIndex("replaced", "hello 世界", "replaced")
}

func TestSimultaneousEdits(t *testing.T) {
	ctx := t.Context()
	s := testLibrary(t)
	author := testAuthor(t, s)
	p, err := s.CreatePost(ctx, author.ID, NewPost{Title: "Manual"})
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, title := range []string{"A", "B"} {
		go func() {
			<-start
			_, err := s.UpdatePost(ctx, p.ID, PostPatch{Revision: p.Revision, Title: &title})
			results <- err
		}()
	}
	close(start)
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, ErrConflict) {
		t.Fatalf("two writers: %v, %v", first, second)
	}
	after, err := s.Post(ctx, p.ID)
	if err != nil || after.Revision != 2 || after.LocalModified || !slices.Contains([]string{"A", "B"}, after.Title) {
		t.Fatalf("manual edit: %+v %v", after, err)
	}
}

func TestLinkResolution(t *testing.T) {
	ctx := t.Context()
	s := testLibrary(t)
	author := testAuthor(t, s)
	remote := content.Link{URL: "https://example.org/posts/555", PlatformID: "fanbox", RemoteID: "555"}
	body := content.Body{
		{Type: "paragraph", Runs: []content.Run{{Text: "pre", Link: &content.Link{URL: "https://example.org"}}}},
		{Type: "linkCard", Link: &remote},
	}
	a, err := s.CreatePost(ctx, author.ID, NewPost{Title: "A", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Links) != 2 || a.Links[1].Kind != "external" || *a.Links[1].URL != remote.URL {
		t.Fatalf("initial: %+v", a.Links)
	}
	other, err := s.CreateAuthor(ctx, AuthorInput{PlatformID: new("fanbox"), Name: new("Other")})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreatePost(ctx, other.ID, NewPost{Title: "B", Subtitle: "Original"})
	if err != nil {
		t.Fatal(err)
	}
	archiveOriginal(t, s, b, remote.RemoteID)
	reread := func(kind string) {
		t.Helper()
		current, err := s.Post(ctx, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if current.Revision != a.Revision || len(current.Links) != 2 || current.Links[0].Kind != "external" || current.Links[1].Kind != kind || *current.Body[1].Link != remote {
			t.Fatalf("want %s, got %+v", kind, current)
		}
		r := current.Links[1]
		if kind == "internal" && (*r.PostID != b.ID || *r.Title != b.Title || *r.Description != b.Subtitle) {
			t.Fatalf("stale target: %+v", r)
		}
	}
	reread("internal")
	nextTitle := "New title"
	b, err = s.UpdatePost(ctx, b.ID, PostPatch{Revision: b.Revision, Title: &nextTitle})
	if err != nil {
		t.Fatal(err)
	}
	reread("internal")
	direct, err := s.CreatePost(ctx, author.ID, NewPost{Title: "C", Body: content.Body{{Type: "linkCard", Link: &content.Link{PostID: b.ID}}}})
	if err != nil || len(direct.Links) != 1 || direct.Links[0].Kind != "internal" {
		t.Fatalf("direct: %+v %v", direct, err)
	}
	undo, err := s.DeletePosts(ctx, []string{b.ID})
	if err != nil {
		t.Fatal(err)
	}
	reread("missing")
	direct, err = s.Post(ctx, direct.ID)
	if err != nil || direct.Links[0].Kind != "missing" {
		t.Fatalf("direct: %+v %v", direct, err)
	}
	if _, err := s.RestorePosts(ctx, undo.Token); err != nil {
		t.Fatal(err)
	}
	reread("internal")
	preview := paragraph("ＮＡＳＡ   Hello  WORLD！")
	if _, err := s.UpdatePost(ctx, b.ID, PostPatch{Revision: b.Revision, Subtitle: new(""), Body: &preview}); err != nil {
		t.Fatal(err)
	}
	current, err := s.Post(ctx, a.ID)
	if err != nil || *current.Links[1].Description != "ＮＡＳＡ Hello WORLD！" {
		t.Fatalf("link excerpt: %+v %v", current.Links, err)
	}
	self := append(paragraph("Current"), content.Block{Type: "linkCard", Link: &content.Link{PostID: a.ID}})
	current, err = s.UpdatePost(ctx, a.ID, PostPatch{Revision: a.Revision, Title: new("A2"), Body: &self})
	if err != nil || len(current.Links) != 1 || *current.Links[0].Title != "A2" || *current.Links[0].Description != "Current" {
		t.Fatalf("self reference: %+v %v", current.Links, err)
	}
}

func TestPlatformURLsAreIdentifiedBeforeSaving(t *testing.T) {
	ctx := t.Context()
	s := testLibrary(t)
	a := testAuthor(t, s)
	fanbox := content.Link{URL: "https://artist.fanbox.cc/posts/123"}
	x := content.Link{URL: "https://x.com/artist/status/456?s=20"}
	body := content.Body{
		{Type: "quote", Children: content.Body{{Type: "paragraph", Runs: []content.Run{{Text: "post", Link: &fanbox}}}}},
		{Type: "linkCard", Link: &x},
	}
	p, err := s.CreatePost(ctx, a.ID, NewPost{Title: "Links", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	if fanbox.RemoteID != "" || x.RemoteID != "" {
		t.Fatal("modified caller's links")
	}
	archiveOriginal(t, s, p, "999")
	p, err = s.UpdatePost(ctx, p.ID, PostPatch{Revision: p.Revision, Body: &body})
	if err != nil || p.LocalModified || p.TextRevision != 1 {
		t.Fatalf("identical URLs changed the article: %+v, %v", p, err)
	}
	b, err := s.CreatePost(ctx, a.ID, NewPost{Title: "Destination"})
	if err != nil {
		t.Fatal(err)
	}
	archiveOriginal(t, s, b, "123")
	p, err = s.Post(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []content.Link{
		{URL: fanbox.URL, PlatformID: "fanbox", RemoteID: "123"},
		{URL: x.URL, PlatformID: "x", RemoteID: "456"},
	}
	if !slices.Equal(p.Body.Links(), want) || len(p.Links) != 2 || p.Links[0].Kind != "internal" ||
		p.Links[0].PostID == nil || *p.Links[0].PostID != b.ID || p.Links[1].Kind != "external" {
		t.Fatalf("body links %+v, resolved %+v", p.Body.Links(), p.Links)
	}
}

func TestAutomaticPostCover(t *testing.T) {
	ctx := t.Context()
	s := testLibrary(t)
	a := testAuthor(t, s)
	file := func(kind string) filestore.File {
		f, err := filestore.New(kind)
		if err != nil {
			t.Fatal(err)
		}
		f.Kind = kind
		if kind == "video" || kind == "image" {
			f.Width, f.Height = 320, 180
		}
		return f
	}
	clip, poster, other := file("video"), file("image"), file("video")
	other.Width, other.Height = 0, 0
	first, second, zip := file("image"), file("image"), file("attachment")
	body := content.Body{
		{Type: "file", FileID: zip.ID},
		{Type: "video", FileID: clip.ID, PosterID: poster.ID},
		{Type: "file", FileID: other.ID},
		{Type: "image", FileID: first.ID},
		{Type: "file", FileID: second.ID},
	}
	id := newID("post")
	in := NewPost{Title: "Media", Body: body, CoverID: second.ID}
	// The upload order differs from the order in the article.
	edit, err := s.PreparePost(ctx, id, a.ID, in.Patch(), []filestore.File{second, other, first, poster, zip, clip})
	if err != nil {
		t.Fatal(err)
	}
	save := func(edit *Edit, want string) int64 {
		t.Helper()
		prepared := edit.IndexPost()
		p, err := s.SavePost(ctx, edit, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, post := range []Post{prepared, p} {
			if want == "" && post.CoverID != nil || want != "" && (post.CoverID == nil || *post.CoverID != want) {
				t.Fatalf("want cover %q, got %+v", want, post)
			}
		}
		return p.Revision
	}
	rev := save(edit, second.ID)
	for _, tc := range []struct {
		body content.Body
		want string
	}{
		{body, first.ID},
		{append(slices.Clone(body[:3]), body[4]), second.ID},
		{body[:3], clip.ID},
		{content.Body{body[0], body[2]}, other.ID},
		{body[:1], ""},
	} {
		edit, err = s.PreparePost(ctx, id, "", PostPatch{Revision: rev, Body: &tc.body, CoverID: new("")}, nil)
		if err != nil {
			t.Fatal(err)
		}
		rev = save(edit, tc.want)
	}
}

func TestPostListAndViews(t *testing.T) {
	ctx := t.Context()
	s := testLibrary(t)
	a := testAuthor(t, s)
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.Local)
	s.now = func() time.Time { return now }
	if _, err := s.RandomPost(ctx, a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	var ids []string
	for _, title := range []string{"第 10 话", "第 2 话", "第 11 话"} {
		now = now.Add(time.Second)
		p, err := s.CreatePost(ctx, a.ID, NewPost{Title: title})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, p.ID)
	}
	byTitle, err := s.Posts(ctx, a.ID, PostQuery{Sort: "title", Order: "asc", IDsOnly: true, PageSize: 1})
	if err != nil || !slices.Equal(byTitle.IDs, []string{ids[1], ids[0], ids[2]}) || byTitle.Total != 3 {
		t.Fatalf("ids: %+v %v", byTitle, err)
	}
	page, err := s.Posts(ctx, a.ID, PostQuery{PageSize: 1, Page: 2})
	if err != nil || len(page.Posts) != 1 || page.Posts[0].ID != ids[1] || page.Total != 3 {
		t.Fatalf("page: %+v %v", page, err)
	}
	p, err := s.Post(ctx, ids[1])
	if err != nil || *p.PreviousID != ids[2] || *p.NextID != ids[0] ||
		p.Previous == nil || p.Previous.ID != ids[2] || p.Previous.Title != "第 11 话" ||
		p.Next == nil || p.Next.ID != ids[0] || p.Next.Title != "第 10 话" {
		t.Fatalf("neighbors: %+v %v", p, err)
	}
	random, err := s.RandomPost(ctx, "")
	if err != nil || !slices.Contains(ids, random.ID) {
		t.Fatal(random, err)
	}
	covers, err := s.Covers(ctx, a.ID, 0)
	if err != nil || covers == nil || len(covers) != 0 {
		t.Fatal(covers, err)
	}
	if err := s.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO files(id,author_id,post_id,role,size,position)
            SELECT 'first',author_id,pk,'image',42,1 FROM posts WHERE id=?`, ids[0])
		return err
	}); err != nil {
		t.Fatal(err)
	}
	covers, err = s.Covers(ctx, a.ID, 0)
	if err != nil || len(covers) != 1 || *covers[0].CoverID != "first" {
		t.Fatal(covers, err)
	}
	for _, id := range []string{ids[0], ids[1], ids[0]} {
		if err := s.RecordView(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	home, err := s.Home(ctx)
	if err != nil || home.LastPost == nil || home.LastPost.ID != ids[0] {
		t.Fatal(home.LastPost, err)
	}
	now = now.Add(30 * time.Minute)
	if err := s.RecordView(ctx, ids[1]); err != nil {
		t.Fatal(err)
	}
	var count int
	err = s.db.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRow("SELECT views FROM activity_days WHERE day=?", now.Format(time.DateOnly)).Scan(&count)
	})
	if err != nil || count != 3 {
		t.Fatalf("open count %d: %v", count, err)
	}
}

func TestPostErrors(t *testing.T) {
	ctx := t.Context()
	s := testLibrary(t)
	a := testAuthor(t, s)
	if _, err := s.CreatePost(ctx, a.ID, NewPost{Title: "  "}); !errors.Is(err, invalid("title")) {
		t.Fatal(err)
	}
	if _, err := s.CreatePost(ctx, a.ID, NewPost{Title: "Big", Body: paragraph(strings.Repeat("x", 2<<20))}); !errors.Is(err, ErrTooLarge) {
		t.Fatal(err)
	}
	if _, err := s.CreatePost(ctx, a.ID, NewPost{Title: "Foreign", Body: content.Body{{Type: "image", FileID: "foreign"}}}); !errors.Is(err, invalid("body")) {
		t.Fatal(err)
	}
	if _, err := s.CreatePost(ctx, "missing", NewPost{Title: "test"}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	for _, q := range []PostQuery{{Sort: "forbidden"}, {Order: "x"}, {Page: -1}, {PageSize: 201}} {
		if _, err := s.Posts(ctx, a.ID, q); err == nil {
			t.Fatalf("accepted %+v", q)
		}
	}
}
