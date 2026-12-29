package exporting

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"postpock/internal/events"
	"postpock/internal/library"
	"postpock/internal/store"
	"postpock/internal/zipstream"
)

func fixture(t *testing.T) *library.Service {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "postpock.db"), 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	err = db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`
            INSERT INTO authors(pk,id,platform_id,name,handle,remote_id) VALUES
                (1,'a',1,'Alice','maple','hidden'),(2,'b',1,'Bob','',NULL),(3,'x',2,'Kate','',NULL);
            INSERT INTO files(id,author_id,post_id,name,extension,role,kind,size,crc32) VALUES
                ('avatar',1,NULL,'avatar','png','avatar','image',1,1);`)
		if err != nil {
			return err
		}
		start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.Local)
		_, err = tx.Exec(`
            INSERT INTO posts(pk,id,author_id,title,remote_id,published_at,archived_at,title_key,body,language) VALUES
                (1,'p1',1,'春/秋','100',?1,?2,'','[
                    {"type":"image","fileId":"f1"},{"type":"image","fileId":"f2"},{"type":"image","fileId":"f3"},
                    {"type":"file","fileId":"f4"},{"type":"image","fileId":"f5"},
                    {"type":"linkCard","link":{"url":"https://example.org"},"fileId":"link"},
                    {"type":"linkCard","link":{"postId":"p5"}}]','zh'),
                (2,'p2',1,'Wind',NULL,?2,?2,'','[{"type":"audio","fileId":"audio"}]','en'),
                (3,'p3',2,'Earth',NULL,?1,?2,'','[{"type":"video","fileId":"video"}]','en'),
                (4,'p4',3,'Water',NULL,?1,?2,'','[{"type":"file","fileId":"attachment"}]','en'),
                (5,'p5',1,'No files',NULL,?1,?2,'','[{"type":"paragraph","runs":[{"text":"Back","link":{"postId":"p1"}}]}]','en');
            UPDATE posts SET cover_id='f6' WHERE id='p1';`, start.UnixMilli(), start.AddDate(0, 0, 1).UnixMilli())
		if err != nil {
			return err
		}
		_, err = tx.Exec(`
            INSERT INTO files(id,author_id,post_id,name,extension,role,kind,size,crc32,position) VALUES
                ('f1',1,1,'A','png','image','image',100,4294967295,1),
                ('f2',1,1,'a','PNG','image','image',100,0,2),
                ('f3',1,1,'B','png','image','image',100,0,3),
                ('f4',1,1,'C','png','attachment','image',100,0,4),
                ('f5',1,1,'D','png','image','image',100,0,5),
                ('f6',1,1,'E','png','cover','image',100,0,6),
                ('link',1,1,'link','png','linkImage','image',99,0,7),
                ('audio',1,2,'music','mp3','audio','audio',20,1,1),
                ('video',2,3,'movie','mp4','video','video',30,2,1),
                ('attachment',3,4,'zip','zip','attachment','attachment',40,3,1);
            INSERT INTO post_keys VALUES
                (1,'aggregate','plan','paid',NULL),
                (2,'aggregate','plan','paid','{"key":{"zh-CN":"方案","en":"Plan"},"value":{"zh-CN":"付费","en":"Paid"}}'),
                (3,'aggregate','plan','free','{"value":{"zh-CN":"公开"}}'),
                (1,'data','tier','monthly',NULL),
                (4,'data','other','ignored',NULL);`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return library.New(db, nil, &events.Bus{}, slog.Default())
}

func TestOptionsAndDay(t *testing.T) {
	ctx, lib := t.Context(), fixture(t)
	in := OptionsRequest{Mode: ModeFiles, AuthorIDs: []string{"a"}}
	opt, err := Options(ctx, lib, in, "zh-CN")
	if err != nil || len(opt.Authors) != 3 || !opt.CustomAvailable || opt.CustomReason != nil ||
		!slices.Equal(opt.Extensions, []Extension{{"mp3", 1}, {"png", 6}}) ||
		!slices.Equal(opt.Days, []Day{{"2026-01-02", 1}, {"2026-01-01", 2}}) {
		t.Fatalf("%+v: %v", opt, err)
	}
	keys := opt.Keys[len(builtins):]
	if len(keys) != 2 || keys[0].ID != "custom:plan" || keys[0].Kind != "aggregate" ||
		keys[0].Label != "方案" || !slices.Equal(keys[0].Values, []Value{{"free", "公开"}, {"paid", "付费"}}) ||
		keys[1].Kind != "data" || keys[1].Label != "tier" || !slices.Equal(keys[1].Values, []Value{{"monthly", "monthly"}}) {
		t.Fatalf("custom keys: %+v", keys)
	}
	in.Home = true
	opt, err = Options(ctx, lib, in, "en")
	if err != nil || !slices.Equal(opt.Extensions, []Extension{{"mp3", 1}, {"mp4", 1}, {"png", 6}, {"zip", 1}}) ||
		!slices.Equal(opt.Keys[len(builtins)].Values, []Value{{"free", "free"}, {"paid", "Paid"}}) {
		t.Fatalf("home: %+v, %v", opt, err)
	}
	in.AuthorIDs = []string{"a", "x"}
	opt, err = Options(ctx, lib, in, "zh-CN")
	if err != nil || opt.CustomAvailable || opt.CustomReason == nil || *opt.CustomReason != "mixedPlatforms" || len(opt.Keys) != len(builtins) {
		t.Fatalf("mixed: %+v, %v", opt, err)
	}
	posts, err := DayPosts(ctx, lib, DayRequest{AuthorIDs: []string{"a"}, Day: "2026-01-01"})
	if err != nil || len(posts) != 2 || posts[0].ID != "p5" || posts[1].Title != "春/秋" || posts[1].PublishedAt.Day() != 1 {
		t.Fatalf("day scope: %+v, %v", posts, err)
	}
}

func TestPreviewAndPlanAreIdentical(t *testing.T) {
	ctx, lib := t.Context(), fixture(t)
	now := time.Date(2026, 12, 28, 23, 59, 59, 900, time.Local)
	req := Request{Mode: ModeFiles, AuthorIDs: []string{"a", "b"}, From: "2026-01-01", To: "2026-01-01", Template: []Part{
		key("authorName"), literal("/"), key("postTitle"), literal("/"), key("custom:plan"), literal("-"), key("exportTime")}}
	if _, err := check(ctx, lib, req); err != nil {
		t.Fatal(err)
	}
	preview, err := Preview(ctx, lib, req, "en", now)
	if err != nil || preview.Files != 7 || preview.Directories != 4 || preview.Bytes != 630 || len(preview.Root.Directories) != 2 {
		t.Fatalf("%+v %v", preview, err)
	}
	d := preview.Root.Directories[0].Directories[0]
	if len(d.Files) != 5 || d.Remaining != 1 || d.Name != "春／秋" || d.Files[1].Name != "Paid-2026-12-28_23-59-59(1).PNG" {
		t.Fatalf("%+v", d)
	}
	req.Limit = 10
	req.Time = &preview.Time
	preview, err = Preview(ctx, lib, req, "en", now.Add(time.Hour))
	if err != nil || preview.Files != 7 || preview.Root.Directories[0].Directories[0].Remaining != 0 {
		t.Fatalf("%+v %v", preview, err)
	}
	entries, err := Plan(ctx, lib, req, "en", now.Add(2*time.Hour))
	if err != nil || len(entries) != 7 || entries[0].CRC32 != 4294967295 ||
		entries[0].Name != "Alice/春／秋/Paid-2026-12-28_23-59-59.png" || entries[6].Name != "Bob/Earth/free-2026-12-28_23-59-59.mp4" {
		t.Fatalf("%+v %v", entries, err)
	}
	n := 0
	for _, author := range preview.Root.Directories {
		for _, post := range author.Directories {
			for _, file := range post.Files {
				e := entries[n]
				n++
				if e.Name != author.Name+"/"+post.Name+"/"+file.Name || e.FileID != file.FileID || e.Size != file.Size {
					t.Fatalf("preview %+v, entry %+v", file, e)
				}
			}
		}
	}
	if n != len(entries) {
		t.Fatalf("compared %d of %d", n, len(entries))
	}
	if _, err := zipstream.New(entries); err != nil {
		t.Fatal(err)
	}
}

func TestSelectionAndDownloads(t *testing.T) {
	ctx, lib := t.Context(), fixture(t)
	req := Request{
		Mode:      ModeFiles,
		AuthorIDs: []string{"a", "b"}, From: "2026-01-01", To: "2026-01-01", PostIDs: []string{"p1", "p3"},
		Extensions: []string{"PNG"}, Template: []Part{key("authorId"), literal("/"), key("postId"), literal("/"), key("role"), key("exportPosition")},
	}
	entries, err := Plan(ctx, lib, req, "zh-CN", time.Now())
	if err != nil || len(entries) != 6 || entries[3].Name != "maple/100/附件004.png" || entries[5].Name != "maple/100/封面006.png" {
		t.Fatalf("%+v %v", entries, err)
	}
	req.PostIDs = []string{}
	entries, err = Plan(ctx, lib, req, "en", time.Now())
	if err != nil || len(entries) != 0 {
		t.Fatalf("empty selection: %+v %v", entries, err)
	}
	req.PostIDs = nil
	req.Extensions = []string{"mp4"}
	entries, err = Plan(ctx, lib, req, "en", time.Now())
	if err != nil || len(entries) != 1 || entries[0].Name != "b/p3/Video001.mp4" {
		t.Fatalf("%+v %v", entries, err)
	}
	entries, err = Download(ctx, lib, []string{"attachment", "f1", "f2"})
	if err != nil || len(entries) != 3 || entries[0].Name != "Kate/Water/zip.zip" || entries[1].Name != "Alice/春／秋/A.png" || entries[2].Name != "Alice/春／秋/a(1).PNG" {
		t.Fatalf("downloads: %+v %v", entries, err)
	}
	for _, bad := range []string{"link", "avatar", "missing"} {
		if partial, err := Download(ctx, lib, []string{"f1", bad}); !errors.Is(err, library.ErrNotFound) || len(partial) != 0 {
			t.Fatalf("unexpected partial: %+v %v", partial, err)
		}
	}
	for _, ids := range [][]string{nil, {"f1", "f1"}, {""}} {
		if _, err := Download(ctx, lib, ids); !errors.Is(err, library.InvalidField("fileIds")) {
			t.Errorf("expected invalid ids %v, got %v", ids, err)
		}
	}
}

func TestBadSelectionAndCancellation(t *testing.T) {
	ctx, lib := t.Context(), fixture(t)
	req := Request{AuthorIDs: []string{"a", "x"}, Template: []Part{key("custom:plan")}}
	var issues Problems
	if _, err := check(ctx, lib, req); !errors.As(err, &issues) || !slices.Equal(issues, Problems{{0, "mixedPlatforms"}}) {
		t.Fatalf("mixed: %#v", err)
	}
	for _, tc := range []struct {
		req   Request
		field string
	}{
		{Request{}, "authorIds"},
		{Request{AuthorIDs: []string{"a", "a"}}, "authorIds"},
		{Request{AuthorIDs: []string{"missing"}}, "authorIds"},
		{Request{AuthorIDs: []string{"a"}, Limit: -1}, "limit"},
		{Request{AuthorIDs: []string{"a"}, From: "2026-02-30"}, "from"},
		{Request{AuthorIDs: []string{"a"}, From: "2026-01-02", To: "2026-01-01"}, "to"},
		{Request{AuthorIDs: []string{"a"}, PostIDs: []string{"p1"}}, "postIds"},
		{Request{AuthorIDs: []string{"a"}, From: "2026-01-01", To: "2026-01-01", PostIDs: []string{"p3"}}, "postIds"},
	} {
		if _, err := check(ctx, lib, tc.req); !errors.Is(err, library.InvalidField(tc.field)) {
			t.Errorf("%+v: got %#v", tc.req, err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := Plan(canceled, lib, Request{AuthorIDs: []string{"a"}, Template: []Part{key("name")}}, "en", time.Now()); !errors.Is(err, context.Canceled) {
		t.Fatalf("plan not canceled: %v", err)
	}
}
