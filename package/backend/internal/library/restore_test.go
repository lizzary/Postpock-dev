package library

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"postpock/internal/content"
	"postpock/internal/store"
)

func seedCatalogFiles(t *testing.T, s *Service) (Author, Post, string) {
	t.Helper()
	a := testAuthor(t, s)
	ctx := t.Context()
	p, err := s.CreatePost(ctx, a.ID, NewPost{Title: "保存原文", Body: content.Body{{Type: "paragraph", Runs: []content.Run{{Text: "Hello <&世界>", Bold: true}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE posts SET remote_id='remote' WHERE pk=1;
            INSERT INTO post_keys VALUES(1,'data','key','value',NULL);
            INSERT INTO files(id,author_id,post_id,size) VALUES('file_1',1,1,10);
            INSERT INTO notes(file_id,position,data) VALUES(1,0,'{"text":"一段备注"}');
            INSERT INTO file_texts(file_id,text,status) VALUES(1,'file text','ready');
            INSERT INTO index_entries(post_id,model,text_revision,status,updated_at) VALUES(1,'qwen',1,'ready',10);
            INSERT INTO text_chunks(post_id,field,position,text,hash) VALUES(1,2,3,'content','hash');
            INSERT INTO vec_qwen3_06b(rowid,vector,author_id,field) VALUES(1,vec1_from_json('[0,1,2,3]'),1,2);
            INSERT INTO image_sources(pk,file_id,at_ms,thumbnail) VALUES(7,1,0,x'FFD81234FFD9');
            INSERT INTO vec_siglip2_224(rowid,vector,author_id,field) VALUES(7,vec1_from_json('[1,0,0,0]'),1,1);
            INSERT INTO fts_files(rowid,name,text,notes) VALUES(1,'file','file text','一段备注');
            INSERT INTO post_lists VALUES(1,1);
            INSERT INTO listed_posts(author_id,remote_id,reason) VALUES(1,'remote','gone');
            INSERT INTO post_updates VALUES(1,'update_1',5,'hash','{"Post":{"title":"“新”"}}','[{"id":"file_2"}]','{}');
            INSERT INTO mcp_keys(id,name,digest,suffix,permissions,created_at) VALUES('key','Key',x'01','001','[]',10);
            INSERT INTO mcp_key_authors VALUES(1,1);
            INSERT INTO connections(platform_id,account) VALUES(1,'{"id":"1","name":"account","handle":"user"}');
            INSERT INTO account_authors(platform_id,remote_id,handle,name) VALUES(1,'r','user','Author');`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	folder := "media/" + a.ID + "/" + p.ID
	if err := s.root.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	path := folder + "/file_1.txt"
	if err := s.root.WriteFile(path, []byte("0123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	return a, p, path
}

func assertRecordCount(t *testing.T, s *Service, want int, tables ...string) {
	t.Helper()
	if err := s.db.Read(t.Context(), func(tx *sql.Tx) error {
		for _, table := range tables {
			var n int
			if err := tx.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
				return err
			}
			if n != want {
				return fmt.Errorf("%s: got %d, want %d", table, n, want)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

var postTables = []string{"files", "notes", "index_entries", "file_texts", "text_chunks", "post_keys", "post_updates", "fts_files", "image_sources", "vec_siglip2_224", "vec_qwen3_06b"}

func TestDeleteAndRestore(t *testing.T) {
	s := testLibrary(t)
	ctx := t.Context()
	a, p, path := seedCatalogFiles(t, s)
	second, err := s.CreatePost(ctx, a.ID, NewPost{Title: "第二篇"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeletePosts(ctx, []string{p.ID, "missing"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing post: %v", err)
	}
	assertRecordCount(t, s, 2, "posts", "fts_posts")
	assertRecordCount(t, s, 0, "deleted_posts")
	undo, err := s.DeletePosts(ctx, []string{p.ID, second.ID})
	if err != nil {
		t.Fatal(err)
	}
	assertRecordCount(t, s, 2, "deleted_posts")
	assertRecordCount(t, s, 0, append(postTables, "posts", "fts_posts")...)
	assertRecordCount(t, s, 1, "listed_posts WHERE reason='gone'")
	if _, err := s.root.Stat(path); err != nil {
		t.Fatal(err)
	}
	ids, err := s.RestorePosts(ctx, undo.Token)
	if err != nil || len(ids) != 2 {
		t.Fatalf("restore: %v %v", ids, err)
	}
	if _, err := s.RestorePosts(ctx, undo.Token); !errors.Is(err, ErrConflict) {
		t.Fatalf("second restore: %v", err)
	}
	assertRecordCount(t, s, 0, "deleted_posts")
	assertRecordCount(t, s, 2, "posts", "fts_posts")
	assertRecordCount(t, s, 1, postTables...)
	assertRecordCount(t, s, 1, "listed_posts WHERE reason='gone'", `post_updates WHERE content->>'$.Post.title'='“新”' AND files->>'$[0].id'='file_2'`, `notes WHERE data='{"text":"一段备注"}'`,
		"fts_files WHERE fts_files MATCH '一段备注'", "fts_files WHERE fts_files MATCH 'text'",
		"image_sources WHERE pk=7 AND file_id=1 AND at_ms=0 AND thumbnail=x'FFD81234FFD9'",
		"vec_qwen3_06b WHERE vector=vec1_from_json('[0,1,2,3]')", "vec_siglip2_224 WHERE vector=vec1_from_json('[1,0,0,0]')")
	restored, err := s.Post(ctx, p.ID)
	if err != nil || !reflect.DeepEqual(restored.Body, p.Body) || restored.RemoteID == nil || *restored.RemoteID != "remote" {
		t.Fatalf("restored post: %+v %v", restored, err)
	}
}

func TestUndoExpiryAndResync(t *testing.T) {
	for _, scenario := range []string{"expired", "purge", "resync"} {
		t.Run(scenario, func(t *testing.T) {
			s := testLibrary(t)
			ctx := t.Context()
			a, p, path := seedCatalogFiles(t, s)
			undo, err := s.DeletePosts(ctx, []string{p.ID})
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "resync" {
				if err := s.db.Write(ctx, func(tx *sql.Tx) error {
					_, err := tx.Exec(`INSERT INTO posts(id,author_id,remote_id,title,title_key,published_at,archived_at,body,language)
                        VALUES('resynced',1,'remote','New title','new title',1,2,'[]','en')`)
					return err
				}); err != nil {
					t.Fatal(err)
				}
			} else {
				s.now = func() time.Time { return undo.ExpiresAt }
				if scenario == "purge" {
					if err := s.db.Close(); err != nil {
						t.Fatal(err)
					}
					reopened, err := store.Open(ctx, s.root.Name()+"/postpock.db", 4)
					if err != nil {
						t.Fatal(err)
					}
					s.db = reopened
					if err := s.PurgeExpired(ctx); err != nil {
						t.Fatal(err)
					}
					assertRecordCount(t, s, 0, "deleted_posts")
				}
			}
			if _, err := s.RestorePosts(ctx, undo.Token); !errors.Is(err, ErrConflict) {
				t.Fatalf("restore: %v", err)
			}
			s.Wait()
			if _, err := s.root.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("expired media: %v", err)
			}
			if scenario == "resync" {
				page, err := s.Posts(ctx, a.ID, PostQuery{})
				if err != nil || len(page.Posts) != 1 || page.Posts[0].ID != "resynced" {
					t.Fatalf("re-synced post: %+v %v", page, err)
				}
			}
		})
	}
}

func TestPartialUndoAfterAuthorChanges(t *testing.T) {
	s := testLibrary(t)
	ctx := t.Context()
	a, p, path := seedCatalogFiles(t, s)
	b := testAuthor(t, s)
	q, err := s.CreatePost(ctx, b.ID, NewPost{Title: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecordView(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	undo, err := s.DeletePosts(ctx, []string{p.ID, q.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateAuthor(ctx, a.ID, AuthorInput{Name: new("New name")}); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, "author", b.ID); err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return undo.ExpiresAt.Add(-time.Millisecond) }
	if err := s.PurgeExpired(ctx); err != nil {
		t.Fatal(err)
	}
	restored, err := s.RestorePosts(ctx, undo.Token)
	if err != nil || len(restored) != 1 || restored[0] != p.ID {
		t.Fatalf("partial undo: %v %v", restored, err)
	}
	home, err := s.Home(ctx)
	if err != nil || home.LastPost == nil || home.LastPost.ID != p.ID ||
		home.LastPost.TextRevision != p.TextRevision+1 || home.LastPost.Revision != p.Revision {
		t.Fatalf("renamed author: %+v %v", home.LastPost, err)
	}
	s.Wait()
	if _, err := s.root.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestPermanentDeletion(t *testing.T) {
	s := testLibrary(t)
	ctx := t.Context()
	a, p, path := seedCatalogFiles(t, s)
	for _, scope := range []string{"author:" + a.ID, "media:author:" + a.ID, "export:author:" + a.ID, "export:home", "media:platform:fanbox"} {
		if err := s.SaveView(ctx, scope, json.RawMessage(`{"authorIds":["`+a.ID+`"]}`)); err != nil {
			t.Fatal(err)
		}
	}
	impact, err := s.Deletion(ctx, "platform", "fanbox")
	if err != nil || impact.Account == nil || *impact.Account != "account" || impact.FileCount != 1 || impact.Bytes != 10 {
		t.Fatalf("impact: %+v %v", impact, err)
	}
	undo, err := s.DeletePosts(ctx, []string{p.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, "author", a.ID); err != nil {
		t.Fatal(err)
	}
	s.Wait()
	if _, err := s.root.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("media: %v", err)
	}
	if _, err := s.RestorePosts(ctx, undo.Token); !errors.Is(err, ErrConflict) {
		t.Fatalf("undo: %v", err)
	}
	assertRecordCount(t, s, 0, "authors", "posts", "listed_posts", "post_lists", "post_updates", "mcp_key_authors", "deleted_posts")
	assertRecordCount(t, s, 1, "mcp_keys", "connections")
	if err := s.Delete(ctx, "platform", "fanbox"); err != nil {
		t.Fatal(err)
	}
	assertRecordCount(t, s, 0, "connections", "account_authors")
	assertRecordCount(t, s, 1, "view_prefs")
	view, err := s.View(ctx, "export:home")
	if err != nil || string(view) != `{"authorIds":[]}` {
		t.Fatalf("remaining preferences: %s %v", view, err)
	}
}
