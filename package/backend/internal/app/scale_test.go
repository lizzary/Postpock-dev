package app

import (
	"database/sql"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"postpock/internal/library"
	"postpock/internal/search"
	"postpock/internal/stats"
	"postpock/internal/store"
)

// The bytes column models a 2 TB catalog. No synthetic media is written.
// Use real FTS and 1024-dimensional vec1 rows to exercise the read paths.
func TestLibraryScale(t *testing.T) {
	if os.Getenv("POSTPOCK_SCALE") != "1" {
		t.Skip("set POSTPOCK_SCALE=1 for the large-library check")
	}
	c := client(t)
	ctx := t.Context()
	d := c.dbs.active
	start := time.Now()
	vector := make([]float32, 1024)
	vector[0] = 1
	other := make([]float32, 1024)
	other[1] = 1
	err := d.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<500)
			INSERT INTO authors(id,platform_id,name) SELECT 'author_'||i,1+i%4,'作者'||i FROM n;
			WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<20000)
			INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language)
			SELECT 'post_'||i,(i-1)%500+1,'文章'||i,i,i,i,'[{"type":"code","text":"作品集"}]','zh' FROM n;
			INSERT INTO fts_posts(rowid,title,body) SELECT pk,title,'作品集' FROM posts;
			WITH n(i) AS (VALUES(1),(2),(3),(4),(5))
			INSERT INTO files(id,author_id,post_id,position,size,role,kind,name,extension)
			SELECT 'file_'||pk||'_'||i,author_id,pk,i,20000000,'image','image','图像'||pk||'_'||i,'png' FROM posts CROSS JOIN n;
			INSERT INTO fts_files(rowid,name,text,notes) SELECT pk,name,' ','' FROM files;
			INSERT INTO favorites(id,post_id,file_id,added_at,batch_order)
			SELECT id,post_id,pk,pk,0 FROM files WHERE position=1;
			WITH n(i) AS (VALUES(1),(2),(3),(4),(5),(6),(7),(8),(9),(10))
			INSERT INTO text_chunks(post_id,field,position,text,hash) SELECT pk,2,i,'作品集','hash'||pk||i FROM posts CROSS JOIN n;
			INSERT INTO vec_qwen3_06b_int8(rowid,vector,author_id,field)
			SELECT c.pk,iif(c.post_id%1000=0,?1,?2),p.author_id,c.field FROM text_chunks c JOIN posts p ON p.pk=c.post_id`,
			store.VectorBytes(vector), store.VectorBytes(other))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("seeded in %s", time.Since(start))
	q, err := (search.WordQuery{Text: "作品集"}).Prepare()
	if err != nil {
		t.Fatal(err)
	}
	file, err := (search.WordQuery{Text: "图像123", Fields: []string{"image"}}).Prepare()
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	measure := func(name string, run func() (int, error), want int) {
		wg.Go(func() {
			begin := time.Now()
			got, err := run()
			if err != nil || got != want {
				t.Errorf("%s: got %d, want %d, error %v", name, got, want, err)
			}
			t.Logf("%s: %s (%d)", name, time.Since(begin), got)
		})
	}
	measure("home", func() (int, error) {
		h, err := d.library.Home(ctx)
		if err == nil && (h.Overview.AuthorCount != 500 || h.Overview.PostCount != 20000 || h.Overview.Bytes != 2000000000000) {
			err = fmt.Errorf("overview %+v", h.Overview)
		}
		return h.Overview.FileCount, err
	}, 100000)
	measure("posts", func() (int, error) {
		p, err := d.library.Posts(ctx, "author_3", library.PostQuery{})
		return len(p.Posts), err
	}, 40)
	measure("FTS", func() (int, error) {
		r, err := q.Run(ctx, d.library)
		return r.Total, err
	}, 20000)
	measure("media", func() (int, error) {
		r, err := (search.MediaQuery{}).Run(ctx, d.library)
		return len(r.IDs), err
	}, 100000)
	wg.Wait()
	measure("favorites", func() (int, error) {
		r, err := file.FavoriteWords(ctx, d.library)
		return len(r), err
	}, 111)
	measure("index", func() (int, error) {
		r, err := d.index.Stats(ctx)
		return r.Files, err
	}, 100000)
	measure("space", func() (int, error) {
		r, err := d.stats.Space(ctx, stats.Scope{})
		return r.PostCount, err
	}, 20000)
	vectors := func() (int, error) {
		r, err := q.Meaning(ctx, d.library, store.Vector{Model: "qwen3_06b_int8", Values: vector, Threshold: .8}, search.WordResult{})
		return r.Total, err
	}
	measure("vec1 first", vectors, 20)
	wg.Wait()
	measure("vec1 repeat", vectors, 20)
	wg.Wait()
}
