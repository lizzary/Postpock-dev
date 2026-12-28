package app

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"postpock/internal/library"
	"postpock/internal/search"
)

func TestFavoritesLifecycle(t *testing.T) {
	c := client(t)
	a := field(t, c.call(t, "POST authors", `{"name":"Alice","platformId":"fanbox"}`, 200), "id")
	photo := c.upload(t, "Sunset.png", uploadPNG(t), "image")
	doc := c.upload(t, "Letter.txt", "autumn leaves", "attachment")
	cover := c.upload(t, "Front.png", uploadPNG(t), "image")
	post := decodePost(t, c.saved(t, "POST authors/"+a+"/posts", fmt.Sprintf(`{"title":"Trip","coverId":%q,"body":[{"type":"image","fileId":%q,"description":"red sky"},{"type":"file","fileId":%q}]}`, cover, photo, doc)))
	imageID, docID := post.Files[0].ID, post.Files[1].ID
	c.call(t, "PUT files/"+imageID+"/notes", `{"notes":[{"text":"afterglow"}]}`, 200)
	c.call(t, "PUT views/favorites", `{"titles":true,"size":3}`, 200)
	c.call(t, "PATCH favorites", fmt.Sprintf(`{"add":[%q,%q,%q]}`, *post.CoverID, docID, imageID), 200)
	list := func(query string, want ...string) {
		t.Helper()
		var result library.FavoriteList
		raw := c.call(t, "GET favorites"+query, "", 200, `"titles":true`)
		if err := json.Unmarshal([]byte(raw), &result); err != nil || !slices.Equal(result.IDs, want) {
			t.Fatal(raw, err, want)
		}
	}
	list("", post.ID, docID, imageID)
	list("?kind=post", post.ID)
	list("?kind=image", imageID)
	list("?kind=attachment", docID)
	c.call(t, "PUT favorites/order", fmt.Sprintf(`{"ids":[%q,%q,%q]}`, imageID, post.ID, docID), 200)
	list("?sort=custom", imageID, post.ID, docID)
	items := func() string {
		return c.call(t, "POST favorites/items", fmt.Sprintf(`{"ids":[%q,%q,%q]}`, docID, imageID, post.ID), 200, "afterglow", "Alice", "Letter", `"fileCount":3`)
	}
	initial := items()
	c.call(t, "PATCH favorites", fmt.Sprintf(`{"remove":[%q]}`, imageID), 200)
	list("", post.ID, docID)
	c.call(t, "PATCH favorites", fmt.Sprintf(`{"add":[%q]}`, imageID), 200)
	if items() != initial {
		t.Fatal("quick re-add changed metadata")
	}
	list("?sort=custom", imageID, post.ID, docID)
	checkSearch := func(term string, want ...string) {
		t.Helper()
		r := httptest.NewRequest("POST", testOrigin+"/api/favorites/search", strings.NewReader(fmt.Sprintf(`{"text":%q}`, term)))
		r.Header.Set("Origin", testOrigin)
		w := httptest.NewRecorder()
		c.ServeHTTP(w, r)
		lines := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
		var result struct {
			Favorites []search.FavoriteHit `json:"favorites"`
		}
		if w.Code != 200 || len(lines) != 4 || json.Unmarshal([]byte(lines[2]), &result) != nil || result.Favorites == nil || len(result.Favorites) != len(want) {
			t.Fatal(term, w.Body)
		}
		for _, h := range result.Favorites {
			if !slices.Contains(want, h.ID) || h.Excerpt == nil || len(h.Excerpt.Ranges) == 0 {
				t.Fatal(term, h)
			}
		}
	}
	checkSearch("afterglow", post.ID, imageID)
	checkSearch("sky", post.ID, imageID)
	checkSearch("Alice", post.ID, imageID, docID)
	checkSearch("Letter autumn", post.ID, docID)
	checkSearch("sky leaves", post.ID)
	checkSearch("nowhere")
	token := field(t, c.call(t, "POST posts/delete", fmt.Sprintf(`{"ids":[%q]}`, post.ID), 200), "token")
	list("")
	c.call(t, "POST posts/restore", fmt.Sprintf(`{"token":%q}`, token), 200)
	list("?sort=custom", imageID, post.ID, docID)
	c.snapshotJob(t, "POST snapshots", `{"name":"with favorites"}`)
	id := c.current(t)
	c.call(t, "PATCH favorites", fmt.Sprintf(`{"remove":[%q]}`, imageID), 200)
	if err := c.dbs.active.db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE favorites SET removed_at=? WHERE id=?", time.Now().Add(-11*time.Minute).UnixMilli(), imageID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	c.call(t, "PATCH favorites", fmt.Sprintf(`{"add":[%q]}`, imageID), 200)
	list("?sort=custom", post.ID, docID, imageID)
	c.call(t, "PATCH posts/"+post.ID, `{"revision":1,"body":[]}`, 200)
	list("", post.ID)
	c.snapshotJob(t, "POST snapshots/"+id+"/load", "{}")
	list("?sort=custom", imageID, post.ID, docID)
	if items() != initial {
		t.Fatal("snapshot changed favorites")
	}
	c.call(t, "DELETE authors/"+a, "", 200)
	list("")
}

func TestFavoriteRoleChange(t *testing.T) {
	c := client(t)
	a := field(t, c.call(t, "POST authors", `{"name":"Alice","platformId":"x"}`, 200), "id")
	pic := uploadPNG(t)
	image, card := c.upload(t, "cover.png", pic, "image"), c.upload(t, "card.png", pic, "image")
	post := decodePost(t, c.saved(t, "POST authors/"+a+"/posts", fmt.Sprintf(`{"title":"Photos","body":[{"type":"image","fileId":%q},{"type":"image","fileId":%q}]}`, image, card)))
	image, card = post.Files[0].ID, post.Files[1].ID
	c.call(t, "PATCH favorites", fmt.Sprintf(`{"add":[%q,%q]}`, image, card), 200)
	c.call(t, "PATCH posts/"+post.ID, fmt.Sprintf(`{"revision":1,"coverId":%q,"body":[{"type":"linkCard","fileId":%q,"link":{"url":"https://example.org"}}]}`, image, card), 200)
	c.call(t, "GET favorites", "", 200, `"ids":["`+post.ID+`"]`)
	c.call(t, "POST favorites/items", fmt.Sprintf(`{"ids":[%q]}`, post.ID), 200, `"fileCount":1`)
	c.call(t, "PATCH favorites", fmt.Sprintf(`{"remove":[%q]}`, image), 200)
	c.call(t, "GET favorites", "", 200, `"ids":[]`)
}

func TestFavoritesRejectInvalidBatches(t *testing.T) {
	c := client(t)
	a := field(t, c.call(t, "POST authors", `{"name":"Ann","platformId":"x"}`, 200), "id")
	p := field(t, c.saved(t, "POST authors/"+a+"/posts", `{"title":"one"}`), "id")
	c.call(t, "PATCH favorites", fmt.Sprintf(`{"add":[%q,"missing"]}`, p), 404)
	c.call(t, "PATCH favorites", fmt.Sprintf(`{"add":[%q],"remove":[%q]}`, p, p), 400)
	c.call(t, "GET favorites", "", 200, `"ids":[]`)
	c.call(t, "GET favorites?kind=nope", "", 400)
	c.call(t, "GET favorites?sort=nope", "", 400)
	c.call(t, "PATCH favorites", "{}", 400)
	c.call(t, "PUT favorites/order", `{"ids":["missing"]}`, 409)
	c.call(t, "POST favorites/items", `{"ids":[]}`, 400)
	c.call(t, "POST favorites/search", `{"text":"test","fields":["bad"]}`, 400)
}
