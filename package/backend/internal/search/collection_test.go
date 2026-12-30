package search

import (
	"fmt"
	"slices"
	"testing"

	"postpock/internal/library"
)

func TestCollectionMedia(t *testing.T) {
	ctx := t.Context()
	source := func(id string, delta int) *library.Service {
		return mediaLibrary(t, fmt.Sprintf(`
			INSERT INTO platforms(id,name,position) VALUES('platform_%[1]s','Art',4);
			INSERT INTO authors(id,name,platform_id) VALUES('%[1]s','Artist',5);
			INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language)
			    VALUES ('p%[1]s',1,'One','one',%[2]d,1,'[]','en');
			INSERT INTO files(id,author_id,post_id,position,size,role,kind)
			    VALUES ('%[1]s1',1,1,1,104+%[2]d,'image','image'),('%[1]s2',1,1,2,100+%[2]d,'image','image');
			INSERT INTO view_prefs(scope,value) VALUES('author:%[1]s','{"sort":"title"}');
		`, id, delta))
	}
	a, b := source("a", 1), source("b", 2)
	libs := library.Collection{a, b}
	if err := libs.SaveView(ctx, "home", []byte(`{"sort":"custom","authorOrder":["a","b"]}`)); err != nil {
		t.Fatal(err)
	}
	result, err := (MediaQuery{PlatformIDs: []string{"platform_a"}}).RunAll(ctx, libs)
	if err != nil || !slices.Equal(result.IDs, []string{"a1", "a2", "b1", "b2"}) || len(result.Platforms) != 1 || result.Platforms[0].Count != 4 || len(result.Authors) != 2 || result.Authors[1].DatabaseID != b.DatabaseID() {
		t.Fatalf("home order and merged platforms: %+v %v", result, err)
	}
	result, err = (MediaQuery{Sort: "size"}).RunAll(ctx, libs)
	if err != nil || !slices.Equal(result.IDs, []string{"b1", "a1", "b2", "a2"}) || !slices.Equal(result.ContinuedAt, []int{2, 3}) || result.PostStarts["pa"] != 1 || result.Counts["image"] != 4 {
		t.Fatalf("global media order: %+v %v", result, err)
	}
	items, err := libs.MediaItems(ctx, []string{"b2", "missing", "a1", "b1"})
	if err != nil || len(items) != 3 || items[0].ID != "b2" || items[0].DatabaseID != b.DatabaseID() || items[1].ID != "a1" || items[2].Platform.ID != "platform_a" {
		t.Fatalf("mixed detail request: %+v %v", items, err)
	}
	picks, err := MediaPicksAll(ctx, libs, 17, 30)
	if err != nil || len(picks) != 2 || picks[0].DatabaseID == picks[1].DatabaseID {
		t.Fatalf("global samples: %+v %v", picks, err)
	}
	missing, err := (MediaQuery{PlatformIDs: []string{"missing"}}).RunAll(ctx, libs)
	if err != nil || len(missing.IDs) != 0 {
		t.Fatalf("unknown platform expanded to all authors: %+v %v", missing, err)
	}
	if _, err := (library.Collection{a, source("a", 3)}).MediaItems(ctx, []string{"a1"}); err != library.ErrConflict {
		t.Fatalf("ambiguous item: %v", err)
	}
}

func TestCollectionRankingLimits(t *testing.T) {
	parts := []WordResult{{Total: 75}, {Total: 2}}
	for range 60 {
		parts[0].Posts = append(parts[0].Posts, PostHit{ID: "body", rank: bodyField})
	}
	parts[1].Posts = []PostHit{{ID: "title", rank: titleField}, {ID: "note", rank: notesField}}
	words := MergeWords(parts)
	if words.Total != 77 || len(words.Posts) != 60 || words.Posts[0].ID != "title" || words.Posts[59].ID != "body" {
		t.Fatalf("global word cap: %d %+v", words.Total, words.Posts)
	}
	similar := MergeMeaning([]MeaningResult{{Total: 45, Posts: make([]MeaningHit, 40)}, {Total: 1, Posts: []MeaningHit{{ID: "best", Score: 1}}}})
	if similar.Total != 46 || len(similar.Posts) != 40 || similar.Posts[0].ID != "best" {
		t.Fatalf("global meaning cap: %+v", similar)
	}
}
