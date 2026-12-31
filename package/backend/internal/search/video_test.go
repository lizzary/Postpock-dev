package search

import (
	"slices"
	"testing"

	"postpock/internal/library"
)

// Image source IDs deliberately differ from file IDs. Both videos have a
// representative frame and a timestamp, but only one wins on the timestamp.
const videoSearchFixture = `
	INSERT INTO authors(id,platform_id,name) VALUES('a',1,'Artist'),('b',2,'Other');
	INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language)
		VALUES('p1',1,'Video','video',1,1,'[]','en'),('p2',2,'Art','art',2,2,'[]','en');
	INSERT INTO files(id,author_id,post_id,position,size,role,kind,name,extension)
		VALUES ('clip',1,1,1,101,'video','video','First','mp4'),
			   ('attachment',1,1,2,102,'attachment','video','Second','mkv'),
			   ('photo',2,2,1,103,'image','image','Third','jpg');
	INSERT INTO notes(file_id,position,data)
		VALUES (1,1,'{"atMs":0,"text":"intro"}'), (1,2,'{"atMs":300,"text":"sky"}'), (2,1,'{"atMs":222,"text":"forest"}');
	INSERT INTO index_entries(post_id,file_id,kind,model,text_revision,status,updated_at)
		VALUES (1,1,'image','siglip2_base',1,'indexed',0),(1,1,'text','qwen3_06b',1,'indexed',0),
			   (1,2,'image','siglip2_base',1,'indexed',0),(2,3,'image','siglip2_base',1,'indexed',0);
	INSERT INTO image_sources(pk,file_id,at_ms,thumbnail)
		VALUES (11,1,-1,NULL), (12,1,0,x'01'), (13,1,300,x'02'), (14,2,-1,NULL), (15,2,222,x'03'), (16,3,-1,NULL);
	INSERT INTO vec_siglip2_base(rowid,vector,author_id,field)
		VALUES (11,vec1_from_json('[1,1,0,0]'),1,0), (12,vec1_from_json('[1,0,0,0]'),1,0),
			   (13,vec1_from_json('[3,1,0,0]'),1,0), (14,vec1_from_json('[2,1,0,0]'),1,0),
			   (15,vec1_from_json('[3,2,0,0]'),1,0), (16,vec1_from_json('[4,1,0,0]'),2,0);
	INSERT INTO favorites(id,post_id,file_id,added_at,batch_order)
		VALUES ('p1',1,NULL,1,0), ('clip',1,1,1,1), ('attachment',1,2,1,2);
`

func TestBestVideoFrameInImageSearchAndFavorites(t *testing.T) {
	ctx := t.Context()
	lib := mediaLibrary(t, videoSearchFixture)
	q, err := (WordQuery{Text: "intro", Fields: []string{"image"}, AuthorIDs: []string{"a"}}).Prepare()
	if err != nil {
		t.Fatal(err)
	}
	q = q.ForDatabase("db_a", nil)
	for _, picture := range []bool{false, true} {
		hits, err := q.Images(ctx, lib, imageQuery, picture)
		if err != nil || len(hits) != 2 && picture || len(hits) != 3 && !picture {
			t.Fatalf("picture=%v: %+v, %v", picture, hits, err)
		}
		top, cover := hits[0], hits[len(hits)-1]
		if top.ID != "clip" || top.Kind != "video" || top.Score != 1 || top.AtMS == nil || *top.AtMS != 0 ||
			top.ThumbnailURL != "/media/clip/frames/0?databaseId=db_a" {
			t.Fatalf("missing winning frame: %+v", top)
		}
		if cover.ID != "attachment" || cover.Kind != "video" || cover.AtMS != nil || cover.ThumbnailURL != "/media/attachment/medium?databaseId=db_a" {
			t.Fatalf("missing video cover: %+v", cover)
		}
		if !picture && (hits[1].ID != "photo" || hits[1].AtMS != nil || hits[1].ThumbnailURL != "") {
			t.Fatalf("wrong photo metadata: %+v", hits[1])
		}
	}
	for _, favorites := range []bool{true, false} {
		ok, err := q.HasIndexedPictures(ctx, lib, imageQuery.Model, favorites)
		if err != nil || !ok {
			t.Fatalf("unavailable video with favorites=%v: %v", favorites, err)
		}
	}
	hits, err := q.FavoriteVectors(ctx, lib, imageQuery, false, nil)
	if err != nil || len(hits) != 3 || hits[0].ID != "clip" || hits[1].ID != "p1" || hits[2].ID != "attachment" {
		t.Fatalf("favorites: %+v, %v", hits, err)
	}
	for _, h := range hits[:2] {
		if h.FileID != "clip" || h.AtMS == nil || *h.AtMS != 0 || h.ThumbnailURL != "/media/clip/frames/0?databaseId=db_a" {
			t.Fatalf("favorite lost frame: %+v", h)
		}
	}
	if h := hits[2]; h.FileID != "attachment" || h.AtMS != nil || h.ThumbnailURL != "/media/attachment/medium?databaseId=db_a" {
		t.Fatalf("favorite lost cover: %+v", h)
	}
}

func TestBestVideoFrameInMedia(t *testing.T) {
	ctx := t.Context()
	lib := mediaLibrary(t, videoSearchFixture)
	q := MediaQuery{Picture: imageQuery}
	result, err := q.Run(ctx, lib)
	if err != nil || !result.HasIndexedPictures || !slices.Equal(result.IDs, []string{"clip", "photo", "attachment"}) ||
		result.Counts["image"] != 1 || result.Counts["video"] != 2 || len(result.Frames) != 2 {
		t.Fatalf("mixed media: %+v, %v", result, err)
	}
	if f := result.Frames["clip"]; f.AtMS == nil || *f.AtMS != 0 || f.ThumbnailURL != "/media/clip/frames/0" {
		t.Fatalf("media lost frame: %+v", f)
	}
	if f := result.Frames["attachment"]; f.AtMS != nil || f.ThumbnailURL != "/media/attachment/medium" {
		t.Fatalf("media lost cover: %+v", f)
	}
	q.Kind = "video"
	result, err = q.RunAll(ctx, library.Collection{lib, mediaLibrary(t, "")})
	if err != nil || !slices.Equal(result.IDs, []string{"clip", "attachment"}) ||
		result.Frames["clip"].ThumbnailURL != "/media/clip/frames/0?databaseId="+lib.DatabaseID() {
		t.Fatalf("multi-database media: %+v, %v", result, err)
	}
	q.AuthorIDs = []string{"a"}
	q.Kind = "image"
	result, err = q.Run(ctx, lib)
	if err != nil || result.HasIndexedPictures || len(result.IDs) != 0 || result.Counts["video"] != 2 || len(result.Frames) != 0 {
		t.Fatalf("video in image-only filter: %+v, %v", result, err)
	}
	q.Kind = "video"
	q.Picture.Threshold = 1.1
	result, err = q.Run(ctx, lib)
	if err != nil || !result.HasIndexedPictures || len(result.IDs) != 0 || len(result.Frames) != 0 {
		t.Fatalf("video availability below threshold: %+v, %v", result, err)
	}
}

func TestNoteFrameTextHitsAndMissingModels(t *testing.T) {
	ctx := t.Context()
	lib := mediaLibrary(t, videoSearchFixture+`
		INSERT INTO fts_posts(rowid,title,body) SELECT pk,title,'' FROM posts;
		INSERT INTO fts_files(rowid,name,text,notes) SELECT pk,name,'','intro sky' FROM files WHERE pk=1;
		INSERT INTO text_chunks(post_id,file_id,field,at_ms,position,text,hash) VALUES(1,1,3,0,0,'intro','a');
		INSERT INTO vec_qwen3_06b_int8(rowid,vector,author_id,field) VALUES(1,vec1_from_json('[1,0,0,0]'),1,3);`)
	q, err := (WordQuery{Text: "intro", Fields: []string{"notes"}}).Prepare()
	if err != nil {
		t.Fatal(err)
	}
	q = q.ForDatabase("db_a", nil)
	const url = "/media/clip/frames/0?databaseId=db_a"
	hits, err := q.Run(ctx, lib)
	if err != nil || len(hits.Posts) != 1 || len(hits.Posts[0].Notes) != 1 || hits.Posts[0].Notes[0].ThumbnailURL != url {
		t.Fatal(hits, err)
	}
	semantic, err := q.Meaning(ctx, lib, textQuery, WordResult{})
	if err != nil || len(semantic.Posts) != 1 || semantic.Posts[0].ThumbnailURL != url || semantic.Posts[0].AtMS == nil || *semantic.Posts[0].AtMS != 0 {
		t.Fatal(semantic, err)
	}
	filter := MediaQuery{Unindexed: true, Kind: "video", TextModel: "qwen3_06b"}
	for _, tc := range []struct {
		model string
		ids   []string
	}{{"", []string{"attachment"}}, {"siglip2_base", []string{"attachment"}}, {"siglip2_224", []string{"clip", "attachment"}}} {
		filter.ImageModel = tc.model
		got, err := filter.Run(ctx, lib)
		if err != nil || !slices.Equal(got.IDs, tc.ids) {
			t.Fatalf("%s %+v %v", tc.model, got, err)
		}
	}
}
