package search

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"postpock/internal/library"
)

// searchMedia answers like the HTTP stream, with textQuery for the meaning.
func searchMedia(t *testing.T, lib *library.Service, in MediaSearch) (exact, similar MediaFound) {
	t.Helper()
	q, err := in.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	words, found, err := q.MediaWords(t.Context(), lib, in.MediaFilter)
	if err != nil {
		t.Fatal(err)
	}
	var close []MediaMatch
	if in.Fuzzy {
		if close, err = q.MediaMeaning(t.Context(), lib, textQuery, in.MediaFilter, found); err != nil {
			t.Fatal(err)
		}
	}
	return MergeMedia([][]MediaMatch{words}, false), MergeMedia([][]MediaMatch{close}, true)
}

func TestMediaWords(t *testing.T) {
	lib := mediaLibrary(t, `
		INSERT INTO authors(id,platform_id,name) VALUES('a',1,'Moon Artist'),('b',2,'Other');
		INSERT INTO posts(id,author_id,title,subtitle,title_key,published_at,archived_at,body,language)
			VALUES ('p1',1,'Ｍoon over 海','','',1,1,'[]','en'),('p2',1,'Sketches','','',2,2,'[]','en'),
			       ('p3',2,'Moon','','',3,3,'[]','en'),('p4',2,'Garden','with a moon','',4,4,'[]','en');
		INSERT INTO fts_posts(rowid,title,body) VALUES(1,'moon over 海',''),(2,'sketches','moon in the text'),(3,'moon',''),(4,'garden with a moon','');
		INSERT INTO files(id,author_id,post_id,position,size,role,kind,name,extension,alt,width,height)
			VALUES ('f2',1,1,2,1,'image','image','two','png','',1000,750),('f1',1,1,1,1,'video','video','one','mp4','',1920,1080),
			       ('cover',1,1,3,1,'cover','image','moon cover','png','',10,10),
			       ('f3',1,2,1,1,'image','image','Moon','png','',NULL,NULL),('f4',1,2,2,1,'image','image','four','png','half ＭＯＯＮ',500,1000),
			       ('f5',1,2,3,1,'attachment','audio','five','mp3','',NULL,NULL),('f6',1,2,4,1,'attachment','document','moon','pdf','',NULL,NULL),
			       ('f7',2,3,1,1,'image','image','seven','png','',10,10),('f8',2,4,1,1,'image','image','eight','png','',10,10);
		INSERT INTO fts_files(rowid,name,text,notes) SELECT pk,CASE id WHEN 'f3' THEN 'moon.png' WHEN 'f4' THEN 'four.png half moon' WHEN 'cover' THEN 'moon cover.png' WHEN 'f6' THEN 'moon.pdf' ELSE name END,'',
			CASE id WHEN 'f5' THEN 'the moon song' WHEN 'f2' THEN 'bright sea' WHEN 'f8' THEN 'moon' ELSE '' END FROM files;
		INSERT INTO notes(file_id,position,data) SELECT pk,1,'{"atMs":1500,"title":"The ＭＯＯＮ","text":"song"}' FROM files WHERE id='f5';
		INSERT INTO notes(file_id,position,data) SELECT pk,1,'{"text":"Bright sea"}' FROM files WHERE id='f2';
		INSERT INTO notes(file_id,position,data) SELECT pk,1,'{"text":"moon"}' FROM files WHERE id='f8';`)
	check := func(in MediaSearch, ids ...string) MediaFound {
		t.Helper()
		got, _ := searchMedia(t, lib, in)
		if !slices.Equal(got.IDs, ids) && len(got.IDs)+len(ids) > 0 {
			t.Fatalf("%+v: %v, want %v", in, got.IDs, ids)
		}
		return got
	}
	words := func(text string, fields ...string) MediaSearch {
		return MediaSearch{WordQuery: WordQuery{Text: text, Fields: fields}}
	}
	// Articles are ranked as in the library: title and notes, then only the
	// title from the latest on, then notes and names.
	got := check(words("moon"), "f8", "f7", "f1", "f2", "f3", "f4", "f5")
	if !slices.Equal(got.Ratios, []float64{1, 1, 1.778, 1.333, 0, .5, 0}) || !reflect.DeepEqual(got.PostStarts, map[string]int{"p4": 0, "p3": 1, "p1": 2, "p2": 4}) || got.ContinuedAt != nil {
		t.Fatalf("list: %+v", got.MediaFiles)
	}
	// What the title doesn't explain comes with its note or name.
	if !reflect.DeepEqual(got.Titles, map[string][]Range{"p1": {{0, 4}}, "p3": {{0, 4}}}) || len(got.Hits) != 4 {
		t.Fatalf("reasons: %+v %+v", got.Titles, got.Hits)
	}
	for id, want := range map[string]MediaHit{
		"f3": {Field: "image", Excerpt: &Highlight{"Moon.png", 0, []Range{{0, 4}}}},
		"f4": {Field: "image", Excerpt: &Highlight{"four.png half ＭＯＯＮ", 0, []Range{{14, 18}}}},
		"f5": {VideoFrame{AtMS: new(int64(1500))}, "notes", &Highlight{"The ＭＯＯＮ song", 0, []Range{{4, 8}}}},
		"f8": {Field: "notes", Excerpt: &Highlight{"moon", 0, []Range{{0, 4}}}},
	} {
		if !reflect.DeepEqual(got.Hits[id], want) {
			t.Errorf("%s: %+v, want %+v", id, got.Hits[id], want)
		}
	}
	check(words("moon", "title"), "f8", "f7", "f1", "f2")
	check(words("moon", "image"), "f3", "f4")
	check(words("moon", "notes"), "f8", "f5")
	check(words("ＭＯＯＮ 海"), "f1", "f2")
	// The words can be in the title and in the notes of the same file, but
	// not in those of another one.
	check(words("moon sea"), "f2")
	check(words("song bright"))
	check(words("artist"))
	check(words("text"))
	check(MediaSearch{WordQuery{Text: "moon"}, MediaFilter{Kind: "audio"}}, "f5")
	check(MediaSearch{WordQuery{Text: "moon"}, MediaFilter{Noted: true}}, "f8", "f2", "f5")
	check(MediaSearch{WordQuery{Text: "moon"}, MediaFilter{Unindexed: true, Kind: "video", ImageModel: "siglip2_base"}}, "f1")
	check(MediaSearch{WordQuery: WordQuery{Text: "moon", AuthorIDs: []string{"b"}}}, "f8", "f7")
	check(MediaSearch{WordQuery: WordQuery{Text: "moon", PlatformIDs: []string{"fanbox"}}}, "f1", "f2", "f3", "f4", "f5")
	check(MediaSearch{WordQuery: WordQuery{Text: "moon", AuthorIDs: []string{"missing"}}})
	for _, in := range []MediaSearch{words("moon", "body"), words("moon", "file"), words(""), {WordQuery{Text: "moon"}, MediaFilter{Kind: "cover"}}} {
		if _, err := in.Prepare(); err == nil {
			t.Errorf("accepted %+v", in)
		}
	}
}

func TestMediaMeaning(t *testing.T) {
	lib := mediaLibrary(t, similarFixture+`
		INSERT INTO fts_files(rowid,name,text,notes) SELECT pk,name,'','' FROM files WHERE pk>1;
		UPDATE fts_posts SET title=lower(title);`)
	check := func(in MediaSearch, exact string, ids ...string) MediaFound {
		t.Helper()
		in.Fuzzy = true
		words, got := searchMedia(t, lib, in)
		if fmt.Sprint(words.IDs) != exact || !slices.Equal(got.IDs, ids) && len(got.IDs)+len(ids) > 0 {
			t.Fatalf("%+v: %v and %v, want %v and %v", in, words.IDs, got.IDs, exact, ids)
		}
		return got
	}
	words := func(text string, fields ...string) MediaSearch {
		return MediaSearch{WordQuery: WordQuery{Text: text, Fields: fields}}
	}
	// 夏日 is the closest title, then comes the note of f1, and f2 only through the title they share.
	got := check(words("kitten"), "[]", "f4", "f1", "f3", "f2")
	if !slices.Equal(got.ContinuedAt, []int{3}) || !reflect.DeepEqual(got.Hits, map[string]MediaHit{"f1": {Field: "notes", Excerpt: &Highlight{"beautiful 天空", 0, []Range{}}}}) {
		t.Fatalf("%+v", got)
	}
	// Files with the words are not repeated. Others from their article can be.
	check(words("Moon"), "[f3]", "f4", "f1", "f2")
	check(words("天空"), "[f1]", "f4", "f3", "f2")
	check(words("kitten", "title"), "[]", "f4", "f3", "f1", "f2")
	check(words("kitten", "notes"), "[]", "f1")
	check(words("kitten", "image"), "[]")
	check(MediaSearch{WordQuery{Text: "kitten"}, MediaFilter{Kind: "video"}}, "[]", "f3")
	check(MediaSearch{WordQuery{Text: "kitten"}, MediaFilter{Noted: true}}, "[]", "f1")
	check(MediaSearch{WordQuery: WordQuery{Text: "kitten", AuthorIDs: []string{"a"}}}, "[]", "f1", "f2")
	check(MediaSearch{WordQuery: WordQuery{Text: "kitten", PlatformIDs: []string{"x"}}}, "[]", "f4")
}

func TestMediaByLook(t *testing.T) {
	lib := mediaLibrary(t, similarFixture+`
		INSERT INTO files(id,author_id,post_id,position,size,role,kind,name,extension) VALUES('cover',1,1,3,105,'cover','image','cover','png');
		INSERT INTO image_sources(pk,file_id) VALUES(9,5),(10,3);
		INSERT INTO vec_siglip2_base(rowid,vector,author_id,field) VALUES(9,vec1_from_json('[1,0,0,0]'),1,0),(10,vec1_from_json('[2,1,0,0]'),2,0);`)
	check := func(only *MediaFilter, picture bool, ids ...string) MediaFound {
		t.Helper()
		q, err := (WordQuery{Text: "sun"}).Prepare()
		if err != nil {
			t.Fatal(err)
		}
		hits, err := q.Images(t.Context(), lib, imageQuery, picture, only)
		got := MediaOf(MergeImages(hits, picture))
		if err != nil || !slices.Equal(got.IDs, ids) {
			t.Fatalf("%+v picture=%v: %v, %v", only, picture, got.IDs, err)
		}
		return got
	}
	// The library also finds standalone covers, which are no media files.
	check(nil, false, "f4", "cover", "f3", "f2")
	got := check(&MediaFilter{}, false, "f4", "f3", "f2")
	if !reflect.DeepEqual(got.Hits, map[string]MediaHit{"f3": {VideoFrame: VideoFrame{ThumbnailURL: "/media/f3/medium"}}}) || got.PostStarts["p2"] != 1 {
		t.Fatalf("%+v", got)
	}
	check(&MediaFilter{}, true, "f4", "f1", "f3", "f2")
	check(&MediaFilter{Kind: "video"}, false, "f3")
	check(&MediaFilter{Noted: true}, true, "f1")
}

func TestMediaFromTwoDatabases(t *testing.T) {
	source := func(id string) [][]MediaMatch {
		lib := mediaLibrary(t, fmt.Sprintf(`
			INSERT INTO authors(id,platform_id,name) VALUES('author',1,'Artist');
			INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language)
				VALUES('%[1]s-old',1,'Sky','',1,1,'[]','en'),('%[1]s-new',1,'Sky','',%[2]d,1,'[]','en'),('%[1]s-note',1,'Sea','',9,1,'[]','en');
			INSERT INTO fts_posts(rowid,title,body) SELECT pk,lower(title),'' FROM posts;
			INSERT INTO files(id,author_id,post_id,position,size,role,kind) SELECT id||'-1',1,pk,1,1,'image','image' FROM posts ORDER BY pk;
			INSERT INTO fts_files(rowid,name,text,notes) SELECT pk,'','',iif(pk=3,'sky','') FROM files;
			INSERT INTO notes(file_id,position,data) VALUES(3,1,'{"text":"sky"}');`, id, 5+len(id)))
		q, err := (&MediaSearch{WordQuery: WordQuery{Text: "sky"}}).Prepare()
		if err != nil {
			t.Fatal(err)
		}
		hits, _, err := q.MediaWords(t.Context(), lib, MediaFilter{})
		if err != nil {
			t.Fatal(err)
		}
		return [][]MediaMatch{hits}
	}
	got := MergeMedia(slices.Concat(source("a"), source("bb")), false)
	if !slices.Equal(got.IDs, []string{"bb-new-1", "a-new-1", "a-old-1", "bb-old-1", "a-note-1", "bb-note-1"}) || got.Hits["a-note-1"].Excerpt == nil || len(got.Titles) != 4 {
		t.Fatalf("%+v", got)
	}
	// The closest articles of both together, not of each.
	var parts [][]MediaMatch
	for db := range 2 {
		var matches []MediaMatch
		for i := range 30 {
			matches = append(matches, MediaMatch{post: fmt.Sprint(db, i), score: 1 - float32(2*i+db)/100, files: []mediaFile{{id: fmt.Sprint(db, i, "x")}, {id: fmt.Sprint(db, i, "y")}}, hits: make([]MediaHit, 2)})
		}
		parts = append(parts, matches)
	}
	if got := MergeMedia(parts, true); len(got.PostStarts) != 40 || len(got.IDs) != 80 || got.IDs[0] != "0 0x" || got.IDs[2] != "1 0x" || got.IDs[79] != "1 19y" {
		t.Fatalf("%d files of %d articles: %v", len(got.IDs), len(got.PostStarts), got.IDs)
	}
}
