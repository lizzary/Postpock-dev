package search

import (
	"database/sql"
	"log/slog"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"postpock/internal/events"
	"postpock/internal/library"
	"postpock/internal/store"
)

func mediaLibrary(t *testing.T, fixture string) *library.Service {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "postpock.db"), 4)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(t.Context(), fixture)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return library.New(db, nil, &events.Bus{}, slog.Default())
}

func TestMediaQuery100000Files(t *testing.T) {
	lib := mediaLibrary(t, `
        WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<500)
            INSERT INTO authors(id,platform_id,name)
            SELECT 'author_'||i,(i%4)+1,'Writer '||i FROM seq;
        WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<20000)
            INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language)
            SELECT printf('post_%026d',i),(i%500)+1,'Title '||i,'title'||i,i,i,'[]','en' FROM seq;
        WITH media(i) AS (VALUES(1),(2),(3),(4),(5))
            INSERT INTO files(id,author_id,post_id,position,size,role,kind,name,extension)
            SELECT printf('file_%025d%d',p.pk,i),p.author_id,p.pk,i,1024,'image','image','Picture '||i,'jpg'
            FROM posts p CROSS JOIN media;`)
	start := time.Now()
	got, err := (MediaQuery{}).Run(t.Context(), lib)
	elapsed := time.Since(start)
	if err != nil || len(got.IDs) != 100000 || len(got.Authors) != 500 || len(got.Groups) != 500 ||
		len(got.PostStarts) != 20000 || got.Counts["image"] != 100000 || got.Groups[499].Start != 99800 {
		t.Fatalf("incomplete results: %d files, %d groups, %d posts, %v", len(got.IDs), len(got.Groups), len(got.PostStarts), err)
	}
	t.Logf("500 authors, 20000 posts, 100000 media files: %s", elapsed)
	start = time.Now()
	filtered, err := (MediaQuery{Text: "Writer ２.jpg"}).Run(t.Context(), lib)
	if err != nil || len(filtered.IDs) != 20000 || len(filtered.PostStarts) != 20000 {
		t.Fatalf("text query: %d files, %d posts, %v", len(filtered.IDs), len(filtered.PostStarts), err)
	}
	t.Logf("author and filename filter: %s", time.Since(start))
	items, err := lib.MediaItems(t.Context(), got.IDs[:500])
	if err != nil || len(items) != 500 {
		t.Fatalf("full batch: %d files, %v", len(items), err)
	}
	for i, item := range items {
		if item.ID != got.IDs[i] || item.Notes == nil || item.ImageIndex.Status != "none" {
			t.Fatalf("bad detail at %d: %+v", i, item)
		}
	}
}

func TestMediaSortScopeAndPicks(t *testing.T) {
	lib := mediaLibrary(t, `
        INSERT INTO authors(id,platform_id,name) VALUES('a',1,'Artist'),('b',1,'Other'),('c',2,'Writer');
        INSERT INTO view_prefs VALUES('home','{"authorOrder":["c","b","a"]}'),
            ('author:a','{"sort":"title","order":"asc"}');
        INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language)
            VALUES ('p1',1,'第10話','第0010話',1700000000000,3,'[]','ja'),('p2',1,'第2話','第0002話',1600000000000,1,'[]','ja'),
                   ('p3',2,'Three','three',1500000000000,2,'[]','en'),('p4',3,'Four','four',1400000000000,4,'[]','en');
        INSERT INTO files(id,author_id,post_id,position,size,role,kind,name,extension)
            VALUES ('f1',1,1,2,101,'image','image','夕焼','png'),('f2',1,1,1,102,'attachment','image','朝日','png'),
                   ('f3',1,2,1,103,'video','video','動画','mp4'),('f4',2,3,1,104,'audio','audio','Song','mp3'),
                   ('f5',3,4,1,105,'image','image','sample','gif'),('f6',3,4,2,106,'cover','image','cover','png'),
                   ('f7',3,4,3,107,'linkImage','image','card','png'),('f8',3,4,4,108,'attachment','attachment','doc','pdf');
        INSERT INTO notes(file_id,position,data) VALUES(1,1,'{"text":"beautiful 天空"}');
        INSERT INTO fts_files(rowid,name,text,notes) VALUES(1,'夕焼.png','','beautiful 天空');
        INSERT INTO index_entries(post_id,file_id,kind,model,text_revision,status,updated_at) VALUES(1,2,'image','test',1,'indexed',0);`)
	ctx := t.Context()
	check := func(q MediaQuery, want ...string) MediaResult {
		t.Helper()
		got, err := q.Run(ctx, lib)
		if err != nil || !slices.Equal(got.IDs, want) {
			t.Fatalf("%+v: got %v, want %v (%v)", q, got.IDs, want, err)
		}
		return got
	}
	got := check(MediaQuery{}, "f4", "f3", "f2", "f1", "f5")
	if !slices.Equal(got.Groups, []MediaGroup{{AuthorID: "b", Count: 1}, {AuthorID: "a", Start: 1, Count: 3}, {AuthorID: "c", Start: 4, Count: 1}}) ||
		got.PostStarts["p1"] != 2 || len(got.Platforms) != 2 || got.Platforms[0].ID != "fanbox" || len(got.Authors) != 3 {
		t.Fatalf("grouping: %+v", got)
	}
	if got.Platforms[0].Count != 4 || got.Platforms[0].PreviewID != "f3" || got.Authors[0].PreviewID != "" ||
		got.Authors[1].Count != 3 || got.Authors[1].PreviewID != "f3" || len(got.ContinuedAt) != 0 {
		t.Fatalf("media navigation: %+v", got)
	}
	got = check(MediaQuery{Kind: "image", AuthorIDs: []string{"a"}, PlatformIDs: []string{"x"}}, "f2", "f1", "f5")
	if got.Counts["video"] != 1 || got.Counts["image"] != 3 || got.Counts["audio"] != 0 {
		t.Fatalf("kind counts: %+v", got)
	}
	check(MediaQuery{Noted: true}, "f1")
	check(MediaQuery{Unindexed: true, Kind: "image"}, "f1", "f5")
	check(MediaQuery{PostID: "p1"}, "f2", "f1")
	check(MediaQuery{Text: "ＡＲＴＩＳＴ 夕焼.PNG 天空 10話"}, "f1")
	check(MediaQuery{Text: "天空", Fields: []string{"name"}})
	check(MediaQuery{Text: "天空", Fields: []string{"notes"}}, "f1")
	got = check(MediaQuery{Sort: "publishedAt", Order: "asc"}, "f5", "f4", "f3", "f2", "f1")
	if len(got.Groups) != 4 || got.Groups[3].Count != 2 || got.Groups[3].Month != "2023-11" {
		t.Fatalf("month groups: %+v", got.Groups)
	}
	check(MediaQuery{Sort: "archivedAt"}, "f5", "f2", "f1", "f4", "f3")
	check(MediaQuery{Sort: "size"}, "f5", "f4", "f3", "f2", "f1")
	check(MediaQuery{Picture: imageQuery, AuthorIDs: []string{"b"}})
	q := MediaQuery{Sort: "random", Seed: 17}
	random, err := q.Run(ctx, lib)
	if err != nil || len(random.IDs) != 5 {
		t.Fatal(random, err)
	}
	check(q, random.IDs...)
	check(MediaQuery{PostID: "missing"})
	for _, mode := range []string{"recent", "posts", "name"} {
		if err := lib.SaveView(ctx, "home", []byte(`{"sort":"`+mode+`","authorOrder":["b","a"]}`)); err != nil {
			t.Fatal(err)
		}
		check(MediaQuery{}, "f3", "f2", "f1", "f4", "f5")
	}
	picks, err := MediaPicks(ctx, lib, 77, 12)
	if err != nil || len(picks) != 2 || picks[0].PostID == picks[1].PostID {
		t.Fatal(picks, err)
	}
	again, err := MediaPicks(ctx, lib, 77, 1)
	if err != nil || len(again) != 1 || picks[0] != again[0] {
		t.Fatal(again, err)
	}
}

func TestMediaRunsAndNotesStatus(t *testing.T) {
	lib := mediaLibrary(t, `
        INSERT INTO authors(id,platform_id,name) VALUES('a',1,'Artist');
        INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language,text_revision)
            VALUES ('p1',1,'One','one',1,1,'[]','en',2),('p2',1,'Two','two',2,2,'[]','en',1);
        INSERT INTO files(id,author_id,post_id,position,size,role,kind)
            VALUES ('f1',1,1,1,104,'image','image'),('f2',1,1,2,101,'image','image'),
                   ('f3',1,2,1,103,'image','image'),('f4',1,2,2,102,'image','image');
        UPDATE files SET note_revision=2 WHERE pk=1;
        INSERT INTO notes(file_id,position,data) VALUES(1,1,'{"text":"edited"}'),(3,1,'{"text":"unread"}');
        INSERT INTO index_entries(post_id,file_id,kind,model,text_revision,status,updated_at)
            VALUES(1,1,'text','qwen3_06b_int8',1,'indexed',0),(2,3,'image','siglip2_base',1,'indexed',0);`)
	ctx := t.Context()
	got, err := (MediaQuery{Sort: "size"}).Run(ctx, lib)
	if err != nil || !slices.Equal(got.IDs, []string{"f1", "f3", "f4", "f2"}) || !slices.Equal(got.ContinuedAt, []int{3}) {
		t.Fatalf("interleaved files: %+v, %v", got, err)
	}
	items, err := lib.MediaItems(ctx, got.IDs)
	if err != nil || len(items) != 4 || items[0].TextIndex.Revision != 1 || items[0].NoteRevision != 2 || items[1].TextIndex.Status != "none" ||
		items[1].ImageIndex.Status != "indexed" || items[2].TextIndex != nil || items[3].TextIndex != nil {
		t.Fatalf("note indices: %+v, %v", items, err)
	}
	empty, err := (MediaQuery{Picture: imageQuery, AuthorIDs: []string{"a"}}).Run(ctx, lib)
	if err != nil || !empty.HasIndexedPictures || len(empty.IDs) != 0 {
		t.Fatalf("indexed but no similar pictures: %+v, %v", empty, err)
	}
}
