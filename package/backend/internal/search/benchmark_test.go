package search

import (
	"database/sql"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"testing"

	"postpock/internal/library"
	"postpock/internal/store"
)

// BenchmarkWords uses the 60 MB corpus size from the architecture notes.
// Setup includes the full FTS index, but is not part of query latency.
func BenchmarkWords(b *testing.B) {
	ctx := b.Context()
	db, err := store.Open(ctx, filepath.Join(b.TempDir(), "search.db"), 4)
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	lib := library.New(db, nil, nil, nil)
	random := rand.New(rand.NewPCG(23, 17))
	err = db.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<500)
            INSERT INTO authors(id,platform_id,name) SELECT 'author_'||i,1,'作者'||i FROM n`); err != nil {
			return err
		}
		stmt, err := tx.Prepare(`INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language)
            VALUES('post_'||?1,?1%500+1,'文章'||?1,?1,?1,?1,json_array(json_object('type','code','text',?2)),'zh')`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		text := make([]rune, 1000)
		for i := 0; i < 20000; i++ {
			for j := range text {
				text[j] = rune(0x4e00 + random.IntN(4000))
			}
			if i%1000 == 0 {
				copy(text, []rune("珍藏品☆"))
			}
			if _, err := stmt.Exec(i, string(text)); err != nil {
				return err
			}
		}
		_, err = tx.Exec(`INSERT INTO fts_posts(rowid,title,body,notes)
          SELECT pk,title,json_extract(body,'$[0].text'),'' FROM posts`)
		return err
	})
	if err != nil {
		b.Fatal(err)
	}
	for _, text := range []string{"珍", "珍藏", "珍藏品", "珍藏品 ☆", "文章"} {
		b.Run(fmt.Sprintf("%d-%s", len([]rune(text)), text), func(b *testing.B) {
			words, err := (WordQuery{Text: text}).Prepare()
			if err != nil {
				b.Fatal(err)
			}
			for b.Loop() {
				result, err := words.Run(ctx, lib)
				if err != nil || result.Total < 20 || len(result.Posts) == 0 {
					b.Fatalf("query %q: %d posts %v", text, result.Total, err)
				}
			}
		})
	}
}
