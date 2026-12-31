package httpapi

import (
	"bytes"
	"database/sql"
	"image"
	"image/png"
	"testing"

	"postpock/internal/search"
)

func TestSearchTwoLibraries(t *testing.T) {
	session, encoder, _ := queryFixture(t)
	other, _, files := queryFixture(t)
	first := session.dbs.(queryDatabase)
	second := other.dbs.(queryDatabase).services
	a, b := first.services.ID, second.ID
	// Same platform name, different local IDs and two authors named Artist.
	// The exact matches have opposite SQLite PKs in the two libraries.
	for _, member := range []Services{first.services, second} {
		if err := member.DB.Write(t.Context(), func(tx *sql.Tx) error {
			if member.ID == b {
				_, err := tx.Exec(`UPDATE platforms SET id='other' WHERE pk=1;
					UPDATE authors SET id='b';
					UPDATE posts SET id='q'||pk,title=CASE pk WHEN 1 THEN 'kitten' ELSE 'cat' END;
					UPDATE fts_posts SET title=CASE rowid WHEN 1 THEN 'kitten' ELSE 'cat' END;
					UPDATE files SET id='g'||pk;`)
				if err != nil {
					return err
				}
			}
			_, err := tx.Exec(`UPDATE files SET sample_hash='duplicate' WHERE pk=1;
				INSERT INTO favorites(id,post_id,added_at,batch_order) SELECT id,pk,pk,0 FROM posts`)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	first.services.Members = []Services{first.services, second}
	session.dbs = first
	results := func(in search.WordQuery) map[string]queryFrame {
		t.Helper()
		all := map[string]queryFrame{}
		for _, f := range runQuery(t, session, in) {
			if f.Status == "failed" {
				t.Fatalf("query failed: %+v", f)
			}
			if f.Type == "result" {
				all[f.Method] = f
			}
		}
		return all
	}
	q := search.WordQuery{Text: "cat", Fields: []string{"title"}, PlatformIDs: []string{"fanbox"}, Fuzzy: true}
	found := results(q)
	if hits := found["words"]; hits.Total != 2 || len(hits.Posts) != 2 || hits.Posts[0].ID != "q2" || hits.Posts[0].DatabaseID != b || hits.Posts[0].PlatformID != "fanbox" || hits.Posts[1].DatabaseID != a {
		t.Fatalf("global exact ranking: %+v", hits)
	}
	if hits := found["meaning"]; hits.Total != 2 || len(hits.Posts) != 2 || hits.Posts[0].ID != "q1" || hits.Posts[1].ID != "p2" || encoder.calls.Load() != 1 {
		t.Fatalf("cross-library row ID interference: %+v", hits)
	}
	if hits := results(search.WordQuery{Text: "Artist", Fields: []string{"title"}})["words"]; len(hits.Authors) != 2 || hits.Authors[0].ID == hits.Authors[1].ID {
		t.Fatalf("merged authors: %+v", hits)
	}
	if hits := results(search.WordQuery{Text: "Fanbox", Fields: []string{"title"}})["words"]; len(hits.Platforms) != 1 || len(hits.Platforms[0].Sources) != 2 {
		t.Fatalf("platform name search: %+v", hits)
	}
	session.favorites = true
	found = results(q)
	if hits := found["words"]; hits.Total != 2 || len(hits.Favorites) != 2 || hits.Favorites[0].ID != "q2" || hits.Favorites[0].DatabaseID != b {
		t.Fatalf("favorite order: %+v", hits)
	}
	if hits := found["meaning"]; hits.Total != 2 || len(hits.Favorites) != 2 || hits.Favorites[0].ID != "q1" || hits.Favorites[1].ID != "p2" {
		t.Fatalf("favorite exclusions: %+v", hits)
	}
	session.favorites = false
	if hits := results(search.WordQuery{Text: "cat", Fields: []string{"image"}})["scenes"]; len(hits.Images) != 3 {
		t.Fatalf("duplicate original: %+v", hits)
	}
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	upload, err := files.Upload(t.Context(), "picture.png", &data)
	if err != nil {
		t.Fatal(err)
	}
	if hits := results(search.WordQuery{PictureID: upload.ID})["picture"]; len(hits.Images) != 2 || !hits.HasIndexedPictures {
		t.Fatalf("attached upload: %+v", hits)
	}
	session.databaseID = b
	if hits := results(search.WordQuery{Text: "cat"})["words"]; hits.Total != 1 || len(hits.Posts) != 1 || hits.Posts[0].ID != "q2" {
		t.Fatalf("explicit source: %+v", hits)
	}
	if encoder.calls.Load() != 3 {
		t.Errorf("expected one encoding per method, got %d", encoder.calls.Load())
	}
}
