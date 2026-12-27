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
	image := Note{Text: strings.Repeat("😀", 200), X: new(0.0), Y: new(1.0)}
	stroke := Stroke{Width: 0.03, Color: "#FF8000", Points: [][2]float64{{0, 0}, {1, 1}}}
	if notes, err := cleanNotes(append(slices.Repeat([]Note{image}, 20), Note{Text: " "}), "image", 0); err != nil || len(notes) != 20 {
		t.Fatal("image limits", len(notes), err)
	}
	if _, err := cleanNotes(slices.Repeat([]Note{image}, 21), "image", 0); err == nil {
		t.Fatal("over 20 notes accepted")
	}
	for _, n := range []Note{
		{Text: image.Text + "字"}, {Text: "x", X: new(0.5)}, {Text: "x", X: new(-1.0), Y: new(0.0)},
		{Text: "x", AtMS: new(int64(10))}, {Title: "x"},
		{Strokes: []Stroke{{Width: 0.01}}}, {Strokes: []Stroke{{Width: 1.1, Points: stroke.Points}}},
		{Strokes: []Stroke{{Width: 1, Color: "red", Points: stroke.Points}}}, {Strokes: []Stroke{{Width: 0.1, Points: [][2]float64{{0.9, 1.1}}}}},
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
            VALUES('v',1,1,'video','video',1000,2000,1),('a',1,1,'attachment','audio',2000,3000,2)`)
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
			var title, notes string
			var textRevision, revision int64
			err := tx.QueryRow(`SELECT f.title,f.notes,p.text_revision,p.revision FROM fts_posts f JOIN posts p ON p.pk=f.rowid
                WHERE fts_posts MATCH 'edited'`).Scan(&title, &notes, &textRevision, &revision)
			if err != nil {
				return err
			}
			if title != "edited" || notes != want || textRevision != rev || revision != 2 {
				t.Errorf("index: %q %q %d %d", title, notes, textRevision, revision)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	check("intro end 完了! ancient voices", 4)
	items, err := s.MediaItems(ctx, []string{"a", "v"})
	if err != nil || len(items) != 2 || items[0].ID != "a" || items[0].ThumbnailURL != nil || len(items[1].Notes) != 2 || items[1].Notes[0].Text != "Intro" {
		t.Fatal(items, err)
	}
	if _, err := s.SaveNotes(ctx, "v", []Note{}); err != nil {
		t.Fatal(err)
	}
	check("ancient voices", 5)
}
