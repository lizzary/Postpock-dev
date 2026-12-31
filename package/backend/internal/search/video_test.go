package search

import (
	"reflect"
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
		if err != nil || len(hits) != 2 {
			t.Fatalf("picture=%v: %+v, %v", picture, hits, err)
		}
		top, cover := hits[0], hits[1]
		if top.ID != "clip" || top.Kind != "video" || top.Score != 1 || top.AtMS == nil || *top.AtMS != 0 ||
			top.ThumbnailURL != "/media/clip/frames/0?databaseId=db_a" {
			t.Fatalf("missing winning frame: %+v", top)
		}
		if cover.ID != "attachment" || cover.Kind != "video" || cover.AtMS != nil || cover.ThumbnailURL != "/media/attachment/medium?databaseId=db_a" {
			t.Fatalf("missing video cover: %+v", cover)
		}
	}
	everywhere, err := (WordQuery{Text: "intro"}).Prepare()
	if err != nil {
		t.Fatal(err)
	}
	all, err := everywhere.Images(ctx, lib, imageQuery, false)
	if err != nil || len(all) != 3 || all[1].ID != "photo" || all[1].AtMS != nil || all[1].ThumbnailURL != "" {
		t.Fatalf("wrong photo metadata: %+v, %v", all, err)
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

// A note can be found by its words, by its meaning or by its frame. Each way
// leads to the moment of that note, with its picture once it is indexed.
func TestNoteMomentsInMediaAndFavorites(t *testing.T) {
	ctx := t.Context()
	lib := mediaLibrary(t, videoSearchFixture+`
		INSERT INTO files(id,author_id,post_id,position,size,role,kind,name,extension) VALUES('song',2,2,2,104,'audio','audio','Fourth','mp3');
		INSERT INTO notes(file_id,position,data) VALUES(4,1,'{"atMs":70,"title":"Verse","text":"ＳＫＹ and sea"}'),(3,1,'{"text":"sky, painted"}'),(2,2,'{"atMs":500,"text":"clear sky"}');
		INSERT INTO fts_posts(rowid,title,body) SELECT pk,title_key,'' FROM posts;
		INSERT INTO fts_files(rowid,name,text,notes) VALUES (1,'first.mp4','','intro sky'),(2,'second.mkv','','forest clear sky'),(3,'third.jpg','','sky, painted'),(4,'fourth.mp3','','verse sky and sea');
		INSERT INTO text_chunks(post_id,file_id,field,at_ms,position,text,hash) VALUES(1,2,3,222,0,'forest','a'),(2,4,3,70,0,'Verse sea','b');
		INSERT INTO vec_qwen3_06b_int8(rowid,vector,author_id,field) VALUES(1,vec1_from_json('[1,0,0,0]'),1,3),(2,vec1_from_json('[2,1,0,0]'),2,3);
		INSERT INTO favorites(id,post_id,file_id,added_at,batch_order) VALUES('p2',2,NULL,1,3),('song',2,4,1,4);`)
	frames := func(q MediaQuery, want map[string]VideoFrame) {
		t.Helper()
		got, err := q.Run(ctx, lib)
		if err != nil || !reflect.DeepEqual(got.Frames, want) {
			t.Fatalf("%q in %v: %+v, %v", q.Text, q.Fields, got, err)
		}
	}
	clip := VideoFrame{new(int64(300)), "/media/clip/frames/300"}
	unsaved := VideoFrame{AtMS: new(int64(500))}
	song := VideoFrame{AtMS: new(int64(70))}
	frames(MediaQuery{Text: "sky"}, map[string]VideoFrame{"clip": clip, "attachment": unsaved, "song": song})
	frames(MediaQuery{Text: "sky SEA"}, map[string]VideoFrame{"song": song})
	frames(MediaQuery{Text: "sky", Kind: "video"}, map[string]VideoFrame{"clip": clip, "attachment": unsaved})
	frames(MediaQuery{Text: "sky", Fields: []string{"title", "name"}}, nil)
	frames(MediaQuery{Text: "first"}, nil)
	// Of several notes the one with the most words counts, then the earliest.
	forest := VideoFrame{new(int64(222)), "/media/attachment/frames/222"}
	frames(MediaQuery{Text: "forest clear sky"}, map[string]VideoFrame{"attachment": unsaved})
	frames(MediaQuery{Text: "forest sky"}, map[string]VideoFrame{"attachment": forest})
	// With a picture to compare, its closest frame is shown and not the note.
	frames(MediaQuery{Text: "sky", Picture: imageQuery}, map[string]VideoFrame{
		"clip": {new(int64(0)), "/media/clip/frames/0"}, "attachment": {nil, "/media/attachment/medium"},
	})
	frames(MediaQuery{Text: "woods", Meaning: textQuery}, map[string]VideoFrame{"attachment": forest, "song": song})

	find := func(text string) Words {
		t.Helper()
		q, err := (WordQuery{Text: text, Fields: []string{"notes"}}).Prepare()
		if err != nil {
			t.Fatal(err)
		}
		return q
	}
	check := func(hits []FavoriteHit, err error, want map[string]FavoriteHit) {
		t.Helper()
		if err != nil || len(hits) != len(want) {
			t.Fatal(hits, err)
		}
		for _, h := range hits {
			w := want[h.ID]
			if h.FileID != w.FileID || h.FileKind != w.FileKind || h.Excerpt == nil || h.Excerpt.Text != w.Excerpt.Text || !reflect.DeepEqual(h.VideoFrame, w.VideoFrame) {
				t.Fatalf("%s: %+v, want %+v", h.ID, h, w)
			}
		}
	}
	words := func(text string) *Highlight { return &Highlight{Text: text} }
	hits, err := find("sky").FavoriteWords(ctx, lib)
	check(hits, err, map[string]FavoriteHit{
		"p1":         {FileID: "clip", FileKind: "video", VideoFrame: clip, Excerpt: words("sky")},
		"clip":       {FileID: "clip", FileKind: "video", VideoFrame: clip, Excerpt: words("sky")},
		"attachment": {FileID: "attachment", FileKind: "video", VideoFrame: unsaved, Excerpt: words("clear sky")},
		"p2":         {FileID: "photo", FileKind: "image", Excerpt: words("sky, painted")},
		"song":       {FileID: "song", FileKind: "audio", VideoFrame: song, Excerpt: words("Verse ＳＫＹ and sea")},
	})
	hits, err = find("woods").FavoriteVectors(ctx, lib, textQuery, true, nil)
	check(hits, err, map[string]FavoriteHit{
		"p1":         {FileID: "attachment", FileKind: "video", VideoFrame: forest, Excerpt: words("forest")},
		"attachment": {FileID: "attachment", FileKind: "video", VideoFrame: forest, Excerpt: words("forest")},
		"p2":         {FileID: "song", FileKind: "audio", VideoFrame: song, Excerpt: words("Verse sea")},
		"song":       {FileID: "song", FileKind: "audio", VideoFrame: song, Excerpt: words("Verse sea")},
	})
	semantic, err := find("woods").Meaning(ctx, lib, textQuery, WordResult{})
	if err != nil || len(semantic.Posts) != 2 || semantic.Posts[0].FileKind != "video" || semantic.Posts[1].FileKind != "audio" ||
		semantic.Posts[1].ThumbnailURL != "" || *semantic.Posts[1].AtMS != 70 {
		t.Fatal(semantic, err)
	}
}
