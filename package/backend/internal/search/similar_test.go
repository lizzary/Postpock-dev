package search

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	"postpock/internal/store"
)

var textQuery = store.Vector{Model: "qwen3_06b_int8", Values: []float32{1, 0, 0, 0}, Threshold: .43}
var imageQuery = store.Vector{Model: "siglip2_base", Values: []float32{1, 0, 0, 0}, Threshold: .5}

const similarFixture = `
    INSERT INTO authors(id,platform_id,name) VALUES('a',1,'Artist'),('b',1,'Other'),('c',2,'Writer');
    INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language)
        VALUES ('p1',1,'猫の絵','cat',1,1,'[]','ja'),('p2',2,'Moon','moon',2,2,'[]','en'),
               ('p3',3,'夏日','sun',3,3,'[]','zh'), ('p4',3,'川','river',4,4,'[]','ja');
    INSERT INTO files(id,author_id,post_id,position,size,role,kind,name,extension,sample_hash,crc32)
        VALUES ('f1',1,1,1,101,'image','image','夕焼','png','duplicate',987),
               ('f2',1,1,2,102,'attachment','image','朝日','png','different',123),
               ('f3',2,2,1,103,'video','video','動画','mp4','movie',0),
               ('f4',3,3,1,101,'image','image','river','png','duplicate',987);
    INSERT INTO notes(file_id,position,data) VALUES(1,1,'{"text":"beautiful 天空"}');
    INSERT INTO fts_files(rowid,name,text,notes) VALUES(1,'夕焼.png','','beautiful 天空');
    INSERT INTO text_chunks(post_id,file_id,field,position,text,hash)
        VALUES(1,NULL,1,1,'Artist 猫の絵','a'),(1,NULL,2,2,'body','b'),
          (1,1,3,3,'beautiful 天空','c'),(1,2,4,4,'朝日.png','d'),(2,NULL,1,1,'Other Moon','e'),
          (3,NULL,1,1,'Writer 夏日','f'),(4,NULL,1,1,'Writer 川','g');
    INSERT INTO fts_posts(rowid,title,body) SELECT pk,title,'' FROM posts;
    INSERT INTO vec_qwen3_06b_int8(rowid,vector,author_id,field) VALUES
        (1,vec1_from_json('[1,1,0,0]'),1,1), (2,vec1_from_json('[3,1,0,0]'),1,2),
        (3,vec1_from_json('[4,1,0,0]'),1,3), (4,vec1_from_json('[1,0,0,0]'),1,4),
        (5,vec1_from_json('[2,1,0,0]'),2,1), (6,vec1_from_json('[5,1,0,0]'),3,1),
        (7,vec1_from_json('[1,3,0,0]'),3,1);
    INSERT INTO image_sources(pk,file_id) SELECT pk,pk FROM files WHERE kind='image';
    INSERT INTO vec_siglip2_base(rowid,vector,author_id,field) VALUES
        (1,vec1_from_json('[3,1,0,0]'),1,0), (2,vec1_from_json('[1,1,0,0]'),1,0),
        (4,vec1_from_json('[1,0,0,0]'),3,0);
`

func TestSemanticFieldsAndScope(t *testing.T) {
	lib := mediaLibrary(t, similarFixture)
	check := func(q WordQuery, want ...string) MeaningResult {
		t.Helper()
		q.Fuzzy = true
		if q.Text == "" {
			q.Text = "kitten"
		}
		words, err := q.Prepare()
		if err != nil {
			t.Fatal(err)
		}
		exact, err := words.Run(t.Context(), lib)
		if err != nil {
			t.Fatal(err)
		}
		result, err := words.Meaning(t.Context(), lib, textQuery, exact)
		if err != nil || result.Total != len(want) || len(result.Posts) != len(want) {
			t.Fatalf("query %+v got %+v (%v), want %v", q, result, err, want)
		}
		for i, id := range want {
			if result.Posts[i].ID != id {
				t.Fatalf("want %v got %+v", want, result)
			}
		}
		return result
	}
	r := check(WordQuery{Fields: []string{"title", "body", "notes"}}, "p3", "p1", "p2")
	if p := r.Posts[2]; p.CoverID == nil || *p.CoverID != "f3" {
		t.Fatalf("missing video cover: %+v", p)
	}
	if p := r.Posts[1]; p.Field != "notes" || p.FileID == nil || *p.FileID != "f1" || p.Excerpt != "beautiful 天空" || p.Score < .97 || p.Score > .98 {
		t.Fatal(p)
	}
	check(WordQuery{}, "p1", "p3", "p2")
	check(WordQuery{Text: "夏日"}, "p1", "p2")
	check(WordQuery{AuthorIDs: []string{"a"}}, "p1")
	check(WordQuery{AuthorIDs: []string{"missing"}})
	check(WordQuery{PlatformIDs: []string{"fanbox"}}, "p1", "p2")
	check(WordQuery{PlatformIDs: []string{"fanbox"}, AuthorIDs: []string{"c"}}, "p1", "p3", "p2")
	check(WordQuery{Fields: []string{"image"}})
	check(WordQuery{Fields: []string{"title"}}, "p3", "p2", "p1")
	// Fields add up, the chosen authors and platforms limit all of them.
	check(WordQuery{Fields: []string{"body"}, AuthorIDs: []string{"c"}})
	check(WordQuery{Fields: []string{"title", "notes"}, AuthorIDs: []string{"b"}}, "p2")
	check(WordQuery{Fields: []string{"title", "body"}, PlatformIDs: []string{"x"}}, "p3")
	check(WordQuery{Fields: []string{"file"}, AuthorIDs: []string{"b"}})
	r = check(WordQuery{Fields: []string{"file"}}, "p1")
	if r.Posts[0].Field != "file" || r.Posts[0].Score != 1 {
		t.Fatal(r)
	}
	words, _ := (WordQuery{Text: "cat"}).Prepare()
	changed := textQuery
	changed.Model = "qwen3_06b"
	empty, err := words.Meaning(t.Context(), lib, changed, WordResult{})
	if err != nil || empty.Total != 0 || empty.Posts == nil {
		t.Fatal(empty, err)
	}
}

func TestScenesDeduplicateAndPictureScope(t *testing.T) {
	lib := mediaLibrary(t, similarFixture)
	check := func(q WordQuery, picture bool, want ...string) {
		t.Helper()
		if picture {
			q.PictureID = "upload_query"
		} else {
			q.Text = "sun"
		}
		words, err := q.Prepare()
		if err != nil {
			t.Fatal(err)
		}
		hits, err := words.Images(t.Context(), lib, imageQuery, picture)
		if err != nil || len(hits) != len(want) {
			t.Fatalf("hits %+v: %v", hits, err)
		}
		for i, id := range want {
			if hits[i].ID != id || hits[i].PostID == "" || hits[i].Name == "" || hits[i].Extension != "png" || hits[i].Role == "" || hits[i].Score < imageQuery.Threshold {
				t.Fatal(hits)
			}
		}
	}
	check(WordQuery{}, false, "f4", "f2")
	check(WordQuery{AuthorIDs: []string{"a"}}, false, "f1", "f2")
	check(WordQuery{Fields: []string{"title", "image"}, PlatformIDs: []string{"x"}}, false, "f4")
	check(WordQuery{AuthorIDs: []string{"missing"}}, false)
	check(WordQuery{}, true, "f4", "f1", "f2")
	check(WordQuery{AuthorIDs: []string{"a"}}, true, "f1", "f2")
	check(WordQuery{PlatformIDs: []string{"x"}, AuthorIDs: []string{"a"}}, true, "f4", "f1", "f2")
	check(WordQuery{AuthorIDs: []string{"missing"}}, true)
}

func TestPictureAvailabilityBeforeThreshold(t *testing.T) {
	lib := mediaLibrary(t, similarFixture+`
		INSERT INTO index_entries(post_id,file_id,kind,model,text_revision,status,updated_at)
		VALUES(1,1,'image','siglip2_base',1,'indexed',0),(3,4,'image','siglip2_base',1,'failed',0);
		INSERT INTO favorites(id,post_id,file_id,added_at,batch_order) VALUES('f2',1,2,1,0);`)
	for _, tc := range []struct {
		author          string
		favorites, want bool
	}{{"a", false, true}, {"c", false, false}, {"a", true, false}, {"missing", false, false}} {
		q, err := (WordQuery{PictureID: "query", AuthorIDs: []string{tc.author}}).Prepare()
		if err != nil {
			t.Fatal(err)
		}
		ok, err := q.HasIndexedPictures(t.Context(), lib, imageQuery.Model, tc.favorites)
		if err != nil || ok != tc.want {
			t.Fatalf("%+v: got %v (%v)", tc, ok, err)
		}
	}
}

func TestMediaExactBeforeMeaningAndSimilarImages(t *testing.T) {
	lib := mediaLibrary(t, similarFixture)
	check := func(q MediaQuery, want ...string) {
		t.Helper()
		got, err := q.Run(t.Context(), lib)
		if err != nil || !slices.Equal(got.IDs, want) {
			t.Fatalf("%+v %v, want %v", got, err, want)
		}
		if q.Text == "Moon" && got.SimilarCount != 3 || q.Picture.Model != "" && !got.HasIndexedPictures {
			t.Fatalf("search metadata: %+v", got)
		}
	}
	check(MediaQuery{Text: "Moon", Fuzzy: true, Meaning: textQuery}, "f3", "f2", "f4", "f1")
	check(MediaQuery{Text: "天空", Fields: []string{"notes"}, Meaning: textQuery}, "f1")
	check(MediaQuery{Text: "sky", Fields: []string{"notes"}, Meaning: textQuery}, "f1")
	check(MediaQuery{Text: "fast", Fields: []string{"name"}, Meaning: textQuery}, "f2")
	check(MediaQuery{Picture: imageQuery}, "f4", "f1", "f2")
	check(MediaQuery{Picture: imageQuery, Noted: true}, "f1")
	check(MediaQuery{Picture: imageQuery, AuthorIDs: []string{"a"}}, "f1", "f2")
	check(MediaQuery{Picture: imageQuery, Text: "朝日"}, "f2")
}

// All of the first 300 neighbors are outside the selected scope. An
// overfetch-and-filter approach also fails when the first 300 are exact.
func TestVectorStreamingAndPageLimits(t *testing.T) {
	lib := mediaLibrary(t, `
        INSERT INTO authors(id,platform_id,name) VALUES('a',1,'Artist'),('b',2,'Other'),('c',2,'Writer');
        WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i<600)
          INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language)
          SELECT 'p'||i,CASE WHEN i<=300 THEN 1 ELSE 2+i%2 END, CASE WHEN i<=300 THEN 'word' ELSE 'miss' END,i,i,i,'[]','en' FROM n;
        INSERT INTO fts_posts(rowid,title,body) SELECT pk,title,'' FROM posts;
        INSERT INTO files(id,author_id,post_id,position,size,role,kind,name)
          SELECT 'f'||pk,author_id,pk,1,pk,'image','image','photo'||pk FROM posts ORDER BY pk;
        INSERT INTO text_chunks(post_id,field,position,text,hash) SELECT pk,1,1,title,'hash' FROM posts ORDER BY pk;
        INSERT INTO vec_qwen3_06b_int8(rowid,vector,author_id,field)
          SELECT pk,vec1_from_json(json_array(1000,pk,0,0)),author_id,1 FROM posts;
        INSERT INTO image_sources(pk,file_id) SELECT pk,pk FROM files WHERE kind='image';
        INSERT INTO vec_siglip2_base(rowid,vector,author_id,field)
          SELECT pk,vec1_from_json(json_array(1000,pk,0,0)),author_id,0 FROM posts;`)
	ctx := t.Context()
	words, _ := (WordQuery{Text: "word", Fuzzy: true}).Prepare()
	hits, err := words.Run(ctx, lib)
	if err != nil || hits.Total != 300 || len(hits.Posts) != 60 {
		t.Fatal(hits.Total, err)
	}
	semantic, err := words.Meaning(ctx, lib, textQuery, hits)
	if err != nil || semantic.Total != 300 || len(semantic.Posts) != 40 || semantic.Posts[0].ID != "p301" || semantic.Posts[39].ID != "p340" {
		t.Fatalf("meaning %+v %v", semantic, err)
	}
	words, _ = (WordQuery{Text: "word", PlatformIDs: []string{"x"}}).Prepare()
	images, err := words.Images(ctx, lib, imageQuery, true)
	if err != nil || len(images) != 40 || images[0].ID != "f301" || images[39].ID != "f340" {
		t.Fatal(images, err)
	}
	media, err := (MediaQuery{Picture: imageQuery, PlatformIDs: []string{"x"}}).Run(ctx, lib)
	if err != nil || len(media.IDs) != 240 || media.IDs[0] != "f301" || media.IDs[239] != "f540" || media.Counts["image"] != 240 {
		t.Fatal(media, err)
	}
}

func TestQueryCacheScopeAndEviction(t *testing.T) {
	var cache Cache
	calls := 0
	encode := func() ([]float32, error) { calls++; return []float32{float32(calls)}, nil }
	for i := range 64 {
		cache.Encode("a", "meaning", fmt.Sprint(i), encode)
	}
	cache.Encode("a", "meaning", "0", encode)
	cache.Encode("a", "scenes", "0", encode)
	cache.Encode("b", "meaning", "0", encode)
	v, err := cache.Encode("a", "meaning", "0", encode)
	if err != nil || calls != 66 || v[0] != 1 || len(cache.recent) != 64 {
		t.Fatal(calls, v, err)
	}
	cache.Encode("a", "meaning", "1", encode)
	if calls != 67 {
		t.Fatal("oldest entry not evicted")
	}
	var wg sync.WaitGroup
	for i := range 100 {
		wg.Go(func() {
			_, err := cache.Encode("a", "meaning", fmt.Sprint(i%20), func() ([]float32, error) { return []float32{1}, nil })
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if len(cache.recent) != 64 {
		t.Fatal(len(cache.recent))
	}
}
