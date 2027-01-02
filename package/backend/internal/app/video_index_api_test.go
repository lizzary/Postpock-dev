package app

import (
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"testing"

	"postpock/internal/indexing"
	"postpock/internal/models"
	"postpock/internal/search"
	"postpock/internal/store"
	"postpock/internal/tasks"
)

// Keep real media decoding, indexing, vector search and HTTP serving in the
// same test. This stand-in for the model distinguishes red from blue frames.
type colorEncoder struct{}

func (colorEncoder) Current(kind string) models.Spec {
	id := "qwen3_06b"
	if kind == "image" {
		id = "siglip2_224"
	}
	return models.Spec{ID: id, Kind: kind, Dimension: 4}
}

func (colorEncoder) WithCurrent(_ []models.Spec, fn func() error) error { return fn() }

func (colorEncoder) Tokens(_ context.Context, _ models.Spec, text string) ([]int, error) {
	return []int{len(text)}, nil
}

func (colorEncoder) Decode(context.Context, models.Spec, []int) (string, error) {
	return "", fmt.Errorf("unexpected split of a short note")
}

func (colorEncoder) Encode(_ context.Context, _ models.Spec, in models.Input) ([]float32, error) {
	if in.Image == nil {
		return []float32{0, 0, 1, 0}, nil
	}
	im, _, err := image.Decode(in.Image)
	if err != nil {
		return nil, err
	}
	r, _, b, _ := im.At(0, 0).RGBA()
	return []float32{float32(r), float32(b), 0, 0}, nil
}

func TestVideoNoteFrameAPI(t *testing.T) {
	c, clip := videoFixture(t, "color=c=red:size=640x320:d=2,drawbox=c=blue:t=fill:enable='gte(t,1.2)'")
	d := c.dbs.active
	d.index = indexing.New(d.db, d.dir.Root, d.gate, d.tasks, d.bus, colorEncoder{})
	d.index.UseMedia(d.processor.Media)
	d.ingest.Index = d.index
	c.call(t, "PATCH index/settings", `{"onCreate":{"image":true,"files":true}}`, 200)
	author := field(t, c.call(t, "POST authors", `{"name":"Video","platformId":"x"}`, 200), "id")
	upload := c.upload(t, "scene.mp4", string(clip), "video")
	p := decodePost(t, c.saved(t, "POST authors/"+author+"/posts",
		fmt.Sprintf(`{"title":"Colors","body":[{"type":"video","fileId":%q}]}`, upload)))
	id := p.Files[0].ID
	list := "GET index/posts/" + p.ID + "/files"
	c.call(t, list, "", 200, `"status":"indexed"`, `"model":"siglip2_224"`)
	notes := "PUT files/" + id + "/notes"
	c.call(t, notes, `{"notes":[{"atMs":1600,"text":"ocean"}]}`, 200)
	c.call(t, list, "", 200, `"notes":1`, `"status":"stale"`)
	c.call(t, "GET index/posts?parts=true", "", 200, `"files":[{"id":"`+id+`","kind":"video","status":"stale","text":"stale","image":"stale"}]`)
	url := "/media/" + id + "/frames/1600"
	c.fetch(t, url, "", 404)
	job := c.call(t, "POST index/runs", fmt.Sprintf(`{"fileIds":[%q]}`, id), 202, `"accepted":2`)
	waitTask(t, c, field(t, job, "taskId"), tasks.Done)
	c.call(t, list, "", 200, `"text":{"status":"indexed"`, `"image":{"status":"indexed"`)
	c.call(t, "POST media/items", fmt.Sprintf(`{"ids":[%q]}`, id), 200, `"indexStatus":"indexed"`, `"textIndex":{"status":"indexed"}`, `"imageIndex":{"status":"indexed"}`, `"frames":[1600]`)
	hits := c.words(t, search.WordQuery{Text: "ocean"})
	if len(hits.Posts) != 1 || len(hits.Posts[0].Notes) != 1 || hits.Posts[0].Notes[0].ThumbnailURL != url {
		t.Fatalf("lost note preview: %+v", hits)
	}
	q, err := (search.WordQuery{Text: "blue", Fields: []string{"image"}}).Prepare()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		vector []float32
		want   string
		blue   bool
	}{
		{[]float32{1, 0, 0, 0}, "/media/" + id + "/medium", false},
		{[]float32{0, 1, 0, 0}, url, true},
	} {
		results, err := q.Images(t.Context(), d.library, store.Vector{Model: "siglip2_224", Values: tc.vector, Threshold: .95}, false, nil)
		if err != nil || len(results) != 1 || results[0].ThumbnailURL != tc.want {
			t.Fatalf("wanted %s, got %+v, %v", tc.want, results, err)
		}
		w := c.fetch(t, results[0].ThumbnailURL, "", 200)
		im, err := jpeg.Decode(w.Body)
		if err != nil {
			t.Fatal(err)
		}
		r, _, b, _ := im.At(0, 0).RGBA()
		if (b > r) != tc.blue {
			t.Fatalf("%s has wrong color: red %d blue %d", tc.want, r, b)
		}
	}
	c.call(t, notes, `{"notes":[]}`, 200)
	c.fetch(t, url, "", 404)
	c.fetch(t, "/media/"+id+"/medium", "", 200)
	if _, err := c.Access.Setup("", "test-password", false, false); err != nil {
		t.Fatal(err)
	}
	c.fetch(t, url, "", 401)
}
