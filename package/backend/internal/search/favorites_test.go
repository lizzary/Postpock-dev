package search

import (
	"slices"
	"testing"

	"postpock/internal/store"
)

func TestFavoriteVectorsByTarget(t *testing.T) {
	lib := mediaLibrary(t, similarFixture+`
		INSERT INTO favorites(id,post_id,file_id,added_at,batch_order)
		VALUES('p1',1,NULL,1,0),('f1',1,1,1,1),('f2',1,2,1,2);
	`)
	check := func(field string, vector store.Vector, exclude []FavoriteHit, want ...string) {
		t.Helper()
		q, err := (WordQuery{Text: "query", Fields: []string{field}}).Prepare()
		if err != nil {
			t.Fatal(err)
		}
		hits, err := q.FavoriteVectors(t.Context(), lib, vector, field != "image", exclude)
		if err != nil {
			t.Fatal(err)
		}
		ids := []string{}
		for _, h := range hits {
			ids = append(ids, h.ID)
		}
		if !slices.Equal(ids, want) {
			t.Fatalf("%s: %+v, want %v", field, hits, want)
		}
	}
	check("notes", textQuery, nil, "p1", "f1")
	check("file", textQuery, nil, "p1", "f2")
	check("body", textQuery, nil, "p1")
	check("title", textQuery, []FavoriteHit{{ID: "p1"}}, "f1", "f2")
	check("image", imageQuery, nil, "f1", "p1", "f2")
}
