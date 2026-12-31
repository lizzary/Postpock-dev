package httpapi

import (
	"bytes"
	"database/sql"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"testing"

	"postpock/internal/library"
)

func TestIndexedFrameThumbnailAcrossLibraries(t *testing.T) {
	s, _, _ := queryFixture(t)
	other, _, _ := queryFixture(t)
	main := s.dbs.(queryDatabase)
	db := other.dbs.(queryDatabase).services
	main.services.Members = []Services{main.services, db}
	var thumbnail bytes.Buffer
	if err := jpeg.Encode(&thumbnail, image.NewGray(image.Rect(0, 0, 16, 8)), nil); err != nil {
		t.Fatal(err)
	}
	if err := db.DB.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`
			INSERT INTO files(id,author_id,post_id,position,size,role,kind,name,extension)
				VALUES ('movie',1,1,2,100,'attachment','video','sample','mp4');
			INSERT INTO notes(file_id,position,data) SELECT pk,1,'{"atMs":0,"text":"opening"}' FROM files WHERE id='movie';
			INSERT INTO image_sources(file_id,at_ms,thumbnail) SELECT pk,0,? FROM files WHERE id='movie';`, thumbnail.Bytes())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	a := accessAPI(t, t.TempDir())
	a.Databases = main
	fetch := func(path string, status int) {
		t.Helper()
		w := request(t, a, httptest.NewRequest("GET", origin+"/media/movie/frames/"+path, nil), status)
		if status == 200 && (w.Header().Get("Content-Type") != "image/jpeg" ||
			w.Header().Get("Cache-Control") != "no-store" || !bytes.Equal(w.Body.Bytes(), thumbnail.Bytes())) {
			t.Fatalf("wrong frame response: headers=%v bytes=%d", w.Header(), w.Body.Len())
		}
	}
	fetch("0", 200)
	fetch("0?databaseId="+db.ID, 200)
	fetch("0?databaseId="+main.services.ID, 404)
	fetch("1", 404)
	fetch("-1", 400)
	fetch("bad", 400)
	if _, err := db.Library.SaveNotes(t.Context(), "movie", []library.Note{}); err != nil {
		t.Fatal(err)
	}
	fetch("0", 404)
}
