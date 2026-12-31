package library

import (
	"database/sql"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestNoteLimits(t *testing.T) {
	// Both may leave the picture: the box stands beside it, and the stroke crosses its border.
	image := Note{Text: strings.Repeat("😀", 200), X: new(-0.4), Y: new(1.2)}
	stroke := Stroke{Width: 0.03, Color: "#FF8000", Points: [][2]float64{{-0.1, 0}, {1, 1.3}}}
	if notes, err := cleanNotes(append(slices.Repeat([]Note{image}, 20), Note{Text: " "}), "image", 0); err != nil || len(notes) != 20 {
		t.Fatal("image limits", len(notes), err)
	}
	if _, err := cleanNotes(slices.Repeat([]Note{image}, 21), "image", 0); err == nil {
		t.Fatal("over 20 notes accepted")
	}
	for _, n := range []Note{
		{Text: image.Text + "字"}, {Text: "x", X: new(0.5)}, {Text: "x", Y: new(0.5)},
		{Text: "x", AtMS: new(int64(10))}, {Title: "x"},
		{Strokes: []Stroke{{Width: 0.01}}}, {Strokes: []Stroke{{Width: 1.1, Points: stroke.Points}}},
		{Strokes: []Stroke{{Width: 1, Color: "red", Points: stroke.Points}}},
	} {
		if _, err := cleanNotes([]Note{n}, "image", 0); err == nil {
			t.Errorf("bad image note: %+v", n)
		}
	}
	mark := Note{Strokes: []Stroke{stroke}}
	if notes, err := cleanNotes(append(slices.Repeat([]Note{image}, 20), mark), "image", 0); err != nil || len(notes) != 21 {
		t.Fatalf("a drawing should not consume an extra text box: %v", err)
	}
	if notes, err := cleanNotes([]Note{{}, mark}, "image", 0); err != nil || !reflect.DeepEqual(notes, []Note{mark}) {
		t.Fatalf("mark-only note lost: %+v %v", notes, err)
	}
	start := new(int64(0))
	end := new(int64(123))
	last := Note{AtMS: end, Title: strings.Repeat("字", 60), Text: strings.Repeat("😀", 1000)}
	first := Note{AtMS: start, Title: "Introduction"}
	got, err := cleanNotes([]Note{{AtMS: start}, last, first}, "audio", 123)
	if err != nil || !reflect.DeepEqual(got, []Note{first, last}) {
		t.Fatal("audio order", err)
	}
	for _, n := range []Note{
		{Text: "missing time"}, {Title: "x", AtMS: new(int64(-1))}, {Title: "x", AtMS: new(int64(124))},
		{Title: last.Title + "!", AtMS: start}, {Text: last.Text + "!", AtMS: start},
		{Text: "x", AtMS: start, X: new(0.0)}, {AtMS: start, Strokes: []Stroke{stroke}},
	} {
		if _, err := cleanNotes([]Note{n}, "video", 123); err == nil {
			t.Errorf("bad timed note: %+v", n)
		}
	}
}

func TestNotesFTSAndConcurrentUpdates(t *testing.T) {
	ctx := t.Context()
	s := testLibrary(t)
	a := testAuthor(t, s)
	p, err := s.CreatePost(ctx, a.ID, NewPost{Title: "Original"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO files(id,author_id,post_id,role,kind,size,duration_ms,position)
            VALUES('v',1,1,'video','video',1000,2000,1),('a',1,1,'attachment','audio',2000,3000,2);
            INSERT INTO fts_files(rowid,name,text,notes) SELECT pk,name,'','' FROM files`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	video := []Note{{Title: "Ｅｎｄ", Text: "完了！", AtMS: new(int64(2000))}, {Text: "Intro", AtMS: new(int64(80))}}
	audio := []Note{{Title: "Ancient", Text: "  Voices  ", AtMS: new(int64(0))}}
	edit, err := s.PreparePost(ctx, p.ID, "", PostPatch{Revision: 1, Title: new("Edited")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 3)
	go func() { _, err := s.SaveNotes(ctx, "v", video); errs <- err }()
	go func() { _, err := s.SaveNotes(ctx, "a", audio); errs <- err }()
	go func() { _, err := s.SavePost(ctx, edit, ""); errs <- err }()
	for range 3 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.SaveNotes(ctx, "v", video); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveNotes(ctx, "v", []Note{{AtMS: new(int64(2001)), Text: "invalid"}}); !errors.Is(err, InvalidField("notes.atMs")) {
		t.Fatalf("bad time accepted: %v", err)
	}
	check := func(want string, rev int64) {
		t.Helper()
		if err := s.Read(ctx, func(tx *sql.Tx) error {
			var title, videoText, audioText string
			var textRevision, revision, videoRev, audioRev int64
			err := tx.QueryRow(`SELECT s.title,p.text_revision,p.revision,v.note_revision,vs.notes,a.note_revision,asrc.notes
                FROM fts_posts s JOIN posts p ON p.pk=s.rowid
                JOIN files v ON v.post_id=p.pk AND v.id='v' JOIN fts_files vs ON vs.rowid=v.pk
                JOIN files a ON a.post_id=p.pk AND a.id='a' JOIN fts_files asrc ON asrc.rowid=a.pk
                WHERE fts_posts MATCH 'edited'`).Scan(&title, &textRevision, &revision, &videoRev, &videoText, &audioRev, &audioText)
			if err != nil {
				return err
			}
			if title != "edited" || textRevision != 2 || revision != 2 || videoRev != rev || videoText != want || audioRev != 2 || audioText != "ancient voices" {
				t.Errorf("post: %q %d %d, video: %d %q, audio: %d %q", title, textRevision, revision, videoRev, videoText, audioRev, audioText)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	check("intro end 完了!", 2)
	items, err := s.MediaItems(ctx, []string{"a", "v"})
	if err != nil || len(items) != 2 || items[0].ID != "a" || items[0].ThumbnailURL != nil || len(items[1].Notes) != 2 || items[1].Notes[0].Text != "Intro" {
		t.Fatal(items, err)
	}
	if _, err := s.SaveNotes(ctx, "v", []Note{}); err != nil {
		t.Fatal(err)
	}
	check("", 3)
}

func TestNoteEditsPruneVideoFrames(t *testing.T) {
	ctx := t.Context()
	s := testLibrary(t)
	a := testAuthor(t, s)
	if _, err := s.CreatePost(ctx, a.ID, NewPost{Title: "Video"}); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO files(id,author_id,post_id,position,size,role,kind)
				VALUES('v',1,1,1,101,'video','video');
			INSERT INTO fts_files(rowid,name,text,notes) VALUES(1,'movie','','first second last');
			INSERT INTO notes(file_id,position,data) VALUES
				(1,1,'{"text":"first","atMs":0}'),(1,2,'{"text":"second","atMs":0}'),(1,3,'{"text":"last","atMs":100}');
			INSERT INTO index_entries(post_id,file_id,kind,model,text_revision,status,updated_at)
				VALUES (1,1,'image','siglip2_base',1,'indexed',0),(1,1,'text','qwen3_06b',1,'indexed',0);
			INSERT INTO text_chunks(post_id,file_id,field,position,text,hash)
				VALUES(1,1,3,0,'first','n'),(1,1,4,0,'movie','f');
			INSERT INTO image_sources(pk,file_id,at_ms,thumbnail)
				VALUES(11,1,-1,NULL),(12,1,0,x'01'),(13,1,100,x'02');
			INSERT INTO vec_siglip2_base(rowid,vector,author_id,field)
				SELECT pk,vec1_from_json('[1,0,0,0]'),1,0 FROM image_sources;`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	save := func(notes []Note) {
		t.Helper()
		if _, err := s.SaveNotes(ctx, "v", notes); err != nil {
			t.Fatal(err)
		}
	}
	save([]Note{{Text: "second", AtMS: new(int64(0))}})
	assertRecordCount(t, s, 2, "image_sources", "vec_siglip2_base")
	assertRecordCount(t, s, 1, "image_sources WHERE at_ms=0 AND thumbnail=x'01'", "index_entries WHERE kind='image' AND text_revision=2")
	save([]Note{{Text: "second", AtMS: new(int64(20))}})
	assertRecordCount(t, s, 1, "image_sources WHERE at_ms=-1", "vec_siglip2_base", "index_entries WHERE kind='image' AND text_revision=2")
	save([]Note{})
	assertRecordCount(t, s, 1, "image_sources", "vec_siglip2_base", "index_entries WHERE kind='image' AND text_revision=4", "text_chunks WHERE field=4")
	assertRecordCount(t, s, 0, "index_entries WHERE kind='text'", "text_chunks WHERE field=3")
}
