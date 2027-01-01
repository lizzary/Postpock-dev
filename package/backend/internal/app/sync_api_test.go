package app

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"postpock/internal/content"
	"postpock/internal/syncing"
	"postpock/internal/tasks"
)

// What was fetched of post 42. It has another title, a first paragraph and a
// higher plan than the post that is saved.
const waitingPost = `{"Post":{"title":"Second edition","subtitle":"","publishedAt":"1970-01-01T00:00:01Z","coverId":"",
  "body":[{"type":"paragraph","runs":[{"text":"New text"}]}]},
 "Source":{"Platform":"fanbox","Hash":"newer","Files":{},
  "Post":{"ID":"42","URL":"https://example.test/posts/42","Title":"Second edition","Plan":"500","PublishedAt":"1970-01-01T00:00:01Z"},
  "Keys":[{"Kind":"aggregate","ID":"plan","Value":"500","Labels":{"en":"Plan"},"ValueLabels":{"en":"500 JPY"}}]}}`

// Seed fetched lists and an update without a browser. Two platforms use the
// same remote ID so that a join or a selection by remote ID alone would fail.
func syncClient(t *testing.T) *libraryClient {
	t.Helper()
	c := client(t)
	original := content.Original{Title: "Archived", PublishedAt: 1000, Body: "[]"}
	err := c.dbs.active.db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO authors(id,platform_id,handle,name)
            SELECT 'author_'||id,pk,'user_'||id,name FROM platforms WHERE builtin=1;
            INSERT INTO authors(id,platform_id,name)
            SELECT 'author_local',pk,'Local only' FROM platforms WHERE id='x';
            INSERT INTO post_lists(author_id,fetched_at)
            SELECT pk,5000 FROM authors WHERE id IN ('author_fanbox','author_x');
            WITH entries(author,remote,reason,stamp) AS (VALUES
                ('fanbox','42',NULL,4000), ('fanbox','43','gone',3000),
                ('fanbox','44',NULL,2000), ('fanbox','45','noAccess',1000), ('x','42',NULL,1000))
            INSERT INTO listed_posts(author_id,remote_id,reason,title,published_at,source_url,plan,source_updated_at)
            SELECT a.pk,remote,reason,'Remote '||remote,stamp,'https://example.test/posts/'||remote,'300',4500
            FROM entries JOIN authors a ON a.id='author_'||author;
            INSERT INTO posts(id,author_id,remote_id,title,title_key,published_at,archived_at,body,language,fingerprint,source_hash)
            SELECT 'post_'||a.id||'_'||i.remote_id,a.pk,i.remote_id,'Archived','archived',1000,2000,'[]','en',?,?
            FROM listed_posts i JOIN authors a ON a.pk=i.author_id WHERE i.remote_id IN ('42','43');
            INSERT INTO post_updates SELECT pk,'update_1',6000,'newer',?,'[]','{}' FROM posts WHERE id='post_author_fanbox_42'`,
			original.Fingerprint(), original.SourceHash(nil, nil, nil), waitingPost)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

const bothLists = "GET sync/lists?authorIds=author_fanbox,author_x"

func TestSyncAPILists(t *testing.T) {
	c := syncClient(t)
	var scope []syncing.Platform
	raw := c.call(t, "GET sync/scope", "", 200)
	if err := json.Unmarshal([]byte(raw), &scope); err != nil || len(scope) != 2 ||
		scope[0].ID != "fanbox" || scope[1].ID != "x" || len(scope[0].Authors) != 1 || len(scope[1].Authors) != 1 {
		t.Fatalf("scope: %v %s", err, raw)
	}
	f := scope[0].Authors[0]
	if f.ID != "author_fanbox" || f.Handle != "user_fanbox" || f.FetchedAt == nil || f.FetchedAt.UnixMilli() != 5000 ||
		f.Counts != (syncing.Counts{Synced: 1, Unsynced: 1, Updated: 1, Unavailable: 1}) || scope[1].Authors[0].Counts.Synced != 1 {
		t.Fatalf("bad counts: %s", raw)
	}
	var lists []syncing.PostList
	raw = c.call(t, bothLists, "", 200)
	if err := json.Unmarshal([]byte(raw), &lists); err != nil || len(lists) != 2 || lists[0].AuthorID != f.ID || len(lists[0].Items) != 4 ||
		lists[1].AuthorID != "author_x" || len(lists[1].Items) != 1 {
		t.Fatalf("lists: %v %s", err, raw)
	}
	items := lists[0].Items
	first := items[0]
	if first.RemoteID != "42" || first.Status != "updated" || first.Hidden || first.Title != "Remote 42" ||
		first.Plan == nil || *first.Plan != "300" || first.UpdatedAt == nil || first.UpdatedAt.UnixMilli() != 4500 ||
		first.SourceURL == nil || *first.SourceURL != "https://example.test/posts/42" ||
		first.LocalTitle == nil || *first.LocalTitle != "Archived" || first.LocalModified || first.EditedAt != nil ||
		first.ModifiedFields == nil || len(first.ModifiedFields) != 0 {
		t.Fatalf("metadata: %+v", first)
	}
	if items[1].Status != "synced" || !items[1].Hidden || items[1].Reason == nil || *items[1].Reason != "gone" ||
		items[2].Status != "unsynced" || items[2].PostID != nil ||
		items[3].Status != "unavailable" || items[3].Hidden || items[3].Reason == nil || *items[3].Reason != "noAccess" {
		t.Fatalf("status: %+v", items)
	}
	data := c.call(t, "POST authors", `{"platformId":"x","name":"Unchecked","handle":"other"}`, 200)
	c.call(t, "GET sync/lists?authorIds="+field(t, data, "id"), "", 200, `"fetchedAt":null`, `"items":[]`)
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, filepath.Join(c.ProgramDir, "other")), 200)
	c.call(t, bothLists, "", 400)
	if raw := c.call(t, "GET sync/scope", "", 200); strings.Contains(raw, "author_fanbox") {
		t.Fatal("scope survived database switch")
	}
}

func TestSyncAPIIgnored(t *testing.T) {
	c := syncClient(t)
	event := connectionStream(t, c)
	event("tasks", "[]")

	// No platform session is needed. The response must identify precisely
	// what this client can undo, in request order, even for a stale selection.
	const targets = `{"authorId":"author_fanbox","remoteId":"45"},{"authorId":"author_fanbox","remoteId":"44"}`
	const mixed = `{"ignored":true,"items":[{"authorId":"author_fanbox","remoteId":"42"},` + targets + `,
        {"authorId":"author_fanbox","remoteId":"43"},{"authorId":"author_fanbox","remoteId":"missing"}]}`
	c.call(t, "PUT sync/ignored", mixed, 200, `"changed":[`+targets+`]`)
	event("postLists", `"authorIds":["author_fanbox"]`)
	c.call(t, "PUT sync/ignored", mixed, 200, `"changed":[]`)
	c.call(t, "POST sync/runs", `{"items":[`+targets+`]}`, 202, `"taskIds":[]`)
	if n := len(c.Tasks.List()); n != 0 {
		t.Fatalf("ignored posts scheduled %d tasks", n)
	}

	check := func(ignored bool) {
		t.Helper()
		var lists []syncing.PostList
		raw := c.call(t, bothLists, "", 200, `"ignored":false`)
		if err := json.Unmarshal([]byte(raw), &lists); err != nil || len(lists) != 2 || len(lists[0].Items) != 4 {
			t.Fatalf("lists: %v %s", err, raw)
		}
		items := lists[0].Items
		if items[0].Ignored || items[1].Ignored || items[2].Ignored != ignored || items[3].Ignored != ignored ||
			items[2].Status != "unsynced" || items[3].Status != "unavailable" || items[3].Reason == nil || *items[3].Reason != "noAccess" {
			t.Fatalf("ignore changed platform state: %s", raw)
		}
		want := syncing.Counts{Synced: 1, Updated: 1, Unsynced: 1, Unavailable: 1}
		if ignored {
			want.Unsynced, want.Unavailable, want.Ignored = 0, 0, 2
		}
		var scope []syncing.Platform
		raw = c.call(t, "GET sync/scope", "", 200)
		if err := json.Unmarshal([]byte(raw), &scope); err != nil || len(scope) != 2 || len(scope[0].Authors) != 1 || scope[0].Authors[0].Counts != want {
			t.Fatalf("scope: %v %s", err, raw)
		}
	}
	check(true)
	original := c.dbs.active.dir.Path
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, filepath.Join(c.ProgramDir, "other")), 200)
	c.call(t, bothLists, "", 400)
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, original), 200)
	check(true)
	const undo = `{"ignored":false,"items":[` + targets + `]}`
	c.call(t, "PUT sync/ignored", undo, 200, `"changed":[`+targets+`]`)
	event("postLists", `"authorIds":["author_fanbox"]`)
	c.call(t, "PUT sync/ignored", undo, 200, `"changed":[]`)
	check(false)
}

func TestSyncAPIRestoreClearsIgnore(t *testing.T) {
	c := syncClient(t)
	const deletePost = `{"ids":["post_author_x_42"]}`
	const ignore = `{"ignored":true,"items":[{"authorId":"author_x","remoteId":"42"}]}`
	const list = "GET sync/lists?authorIds=author_x"
	token := field(t, c.call(t, "POST posts/delete", deletePost, 200), "token")
	c.call(t, "PUT sync/ignored", ignore, 200, `"changed":[{"authorId":"author_x","remoteId":"42"}]`)
	c.call(t, list, "", 200, `"ignored":true`, `"status":"unsynced"`)
	c.call(t, "POST posts/restore", `{"token":"`+token+`"}`, 200, "post_author_x_42")
	c.call(t, list, "", 200, `"ignored":false`, `"status":"synced"`)
	// A second deletion distinguishes clearing the flag from merely hiding it.
	c.call(t, "POST posts/delete", deletePost, 200)
	c.call(t, list, "", 200, `"ignored":false`, `"status":"unsynced"`)
}

func TestSyncAPILocalChanges(t *testing.T) {
	c := syncClient(t)
	event := connectionStream(t, c)
	event("tasks", "[]")
	for _, tc := range []struct{ author, status string }{{"author_fanbox", "updated"}, {"author_x", "synced"}} {
		id := "post_" + tc.author + "_42"
		item := func() syncing.Item {
			t.Helper()
			raw := c.call(t, "GET sync/lists?authorIds="+tc.author, "", 200)
			var lists []syncing.PostList
			if err := json.Unmarshal([]byte(raw), &lists); err != nil || len(lists) != 1 || len(lists[0].Items) == 0 {
				t.Fatalf("list: %v %s", err, raw)
			}
			return lists[0].Items[0]
		}
		c.call(t, "PATCH posts/"+id, `{"revision":1,"title":"Edited","subtitle":"Mine"}`, 200, `"localModified":true`)
		event("postLists", id)
		edited := item()
		if !edited.LocalModified || edited.EditedAt == nil || !slices.Equal(edited.ModifiedFields, []string{"title", "subtitle"}) ||
			edited.Status != tc.status || edited.LocalTitle == nil || *edited.LocalTitle != "Edited" || edited.Title != "Remote 42" {
			t.Fatalf("local changes: %+v", edited)
		}
		c.call(t, "PATCH posts/"+id, `{"revision":2,"title":"Archived","subtitle":"","archivedAt":"2026-01-01T00:00:00Z"}`, 200, `"localModified":false`)
		event("postLists", id)
		if reset := item(); reset.Status != tc.status || reset.LocalModified || reset.EditedAt != nil || len(reset.ModifiedFields) != 0 {
			t.Fatalf("reverted fields: %+v", reset)
		}
		undo := field(t, c.call(t, "POST posts/delete", `{"ids":["`+id+`"]}`, 200), "token")
		event("postLists", id)
		if deleted := item(); deleted.Status != "unsynced" || deleted.PostID != nil || deleted.LocalTitle != nil {
			t.Fatalf("deleted item: %+v", deleted)
		}
		c.call(t, "POST posts/restore", `{"token":"`+undo+`"}`, 200, id)
		event("postLists", id)
		if restored := item(); restored.Status != tc.status || restored.PostID == nil || *restored.PostID != id {
			t.Fatalf("restored item: %+v", restored)
		}
	}
}

func TestSyncAPIUpdates(t *testing.T) {
	c := syncClient(t)
	event := connectionStream(t, c)
	event("tasks", "[]")
	const post, one = "post_author_fanbox_42", "GET sync/updates/post_author_fanbox_42"
	c.call(t, "GET sync/updates", "", 200, `"id":"update_1"`, `"remoteId":"42"`, `"changed":true`, `"id":"`+post+`"`, `"title":"Archived"`,
		`"fields":["title","body","keys"],"characters":7,"links":0,"added":{},"removed":{},"replaced":{},"notes":0,"favorites":0,"less":false`)
	c.call(t, one, "", 200, `"current":{"id":"`+post+`"`, `"proposed":{"id":"`+post+`"`, `"text":"New text"`,
		`"keys":[{"labels":{"en":"Plan"},"before":null,"after":{"value":"500","labels":{"en":"500 JPY"}}}]`)
	c.call(t, "GET sync/updates/post_author_x_42", "", 404)

	decide := func(action, id string, revision int) string {
		t.Helper()
		return c.call(t, "POST sync/updates/"+action, fmt.Sprintf(`{"items":[{"postId":%q,"id":%q,"revision":%d}]}`, post, id, revision), 200)
	}
	c.call(t, "PATCH posts/"+post, `{"revision":1,"title":"Mine","body":[{"type":"paragraph","runs":[{"text":"New text and more"}]}]}`, 200)
	event("postLists", post)
	c.call(t, one, "", 200, `"modifiedFields":["title","body"]`, `"characters":-7`, `"less":true`, `"title":"Mine"`)
	for _, old := range []struct {
		id       string
		revision int
	}{{"update_1", 1}, {"update_0", 2}} {
		if raw := decide("apply", old.id, old.revision); raw != `{"applied":[],"conflicts":["`+post+`"]}` {
			t.Fatalf("applied what was not shown: %s", raw)
		}
	}
	c.call(t, "GET posts/"+post, "", 200, `"title":"Mine"`)
	if raw := decide("apply", "update_1", 2); raw != `{"applied":["`+post+`"],"conflicts":[]}` {
		t.Fatalf("apply: %s", raw)
	}
	event("postLists", post)
	c.call(t, "GET posts/"+post, "", 200, `"title":"Second edition"`, `"localModified":false`, `"revision":3`)
	c.call(t, "GET sync/updates", "", 200, "[]")
	c.call(t, bothLists, "", 200, `"remoteId":"42","status":"synced"`)

	// A second one is discarded. That leaves the post alone, and may be asked twice.
	if err := c.dbs.active.db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO post_updates SELECT pk,'update_2',7000,'newest',?,'[]','{}' FROM posts WHERE id=?", waitingPost, post)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	c.call(t, "GET sync/scope", "", 200, `"updated":1`)
	for range 2 {
		decide("discard", "update_2", 3)
	}
	event("postLists", post)
	c.call(t, one, "", 404)
	c.call(t, "GET posts/"+post, "", 200, `"revision":3`)
}

func TestSyncAPIDisconnectedTasks(t *testing.T) {
	c := syncClient(t)
	event := connectionStream(t, c)
	event("tasks", "[]")
	before := c.call(t, bothLists, "", 200)
	for _, tc := range []struct{ route, body, kind, unit string }{
		{"lists", `{"platformIds":["fanbox","x"],"authorIds":["author_fanbox"]}`, "post-list", "authors"},
		{"lists", `{"authorIds":["author_fanbox","author_x"],"sinceLastSync":true}`, "post-list", "authors"},
		{"lists", `{"platformIds":["fanbox","x"],"sinceLastSync":true}`, "post-list", "authors"},
		{"lists", `{"authorIds":["author_fanbox","author_x"],"from":"2026-12-22"}`, "post-list", "authors"},
		{"lists", `{"platformIds":["fanbox","x"],"from":"2026-11-29"}`, "post-list", "authors"},
		{"lists", `{"authorIds":["author_fanbox","author_x"],"from":"2025-03-03","to":"2025-03-12"}`, "post-list", "authors"},
		{"lists", `{"platformIds":["fanbox","x"],"from":"2024-02-29","to":"2024-02-29"}`, "post-list", "authors"},
		{"runs", `{"items":[{"authorId":"author_fanbox","remoteId":"42"},{"authorId":"author_x","remoteId":"42"}]}`, "sync", "posts"},
		{"updates", `{"items":[{"authorId":"author_x","remoteId":"42","restore":true},{"authorId":"author_fanbox","remoteId":"42"}]}`, "update-fetch", "posts"},
	} {
		data := c.call(t, "POST sync/"+tc.route, tc.body, 202)
		var result syncing.Accepted
		if err := json.Unmarshal([]byte(data), &result); err != nil || len(result.TaskIDs) != 2 {
			t.Fatalf("split tasks: %v %s", err, data)
		}
		seen := map[string]bool{}
		for _, id := range result.TaskIDs {
			v := waitTask(t, c, id, tasks.Failed)
			if seen[v.Platform] || v.Platform != "fanbox" && v.Platform != "x" || v.Type != tc.kind || v.Unit != tc.unit || v.Total != 1 ||
				len(v.Authors) != 1 || v.Authors[0].ID != "author_"+v.Platform || v.Error != "notConnected" {
				t.Fatalf("wrong task: %+v", v)
			}
			seen[v.Platform] = true
		}
		event("tasks", result.TaskIDs[1])
	}
	c.call(t, "GET tasks", "", 200, `"error":"notConnected"`, `"type":"update-fetch"`)
	if after := c.call(t, bothLists, "", 200); after != before {
		t.Fatal("failed tasks changed the last complete list")
	}
}

func TestSyncAPIValidationAndAccess(t *testing.T) {
	c := syncClient(t)
	invalid := []struct{ route, body string }{
		{"GET sync/scope?limit=1", ""},
		{"GET sync/lists", ""},
		{"GET sync/lists?authorIds=author_fanbox,author_fanbox", ""},
		{"GET sync/lists?authorIds=author_x,author_local", ""},
		{"GET sync/lists?authorIds=author_patreon", ""},
		{"PUT sync/ignored", `{"ignored":true,"items":[]}`},
		{"PUT sync/ignored", `{"items":[{"authorId":"author_fanbox","remoteId":"44"}]}`},
		{"PUT sync/ignored", `{"ignored":null,"items":[{"authorId":"author_fanbox","remoteId":"44"}]}`},
		{"PUT sync/ignored", `{"ignored":true,"items":[{"authorId":"","remoteId":"44"}]}`},
		{"PUT sync/ignored", `{"ignored":true,"items":[{"authorId":"author_fanbox","remoteId":""}]}`},
		{"PUT sync/ignored", `{"ignored":true,"items":[{"authorId":"author_fanbox","remoteId":"44","restore":true}]}`},
		{"PUT sync/ignored", `{"ignored":true,"items":[{"authorId":"author_fanbox","remoteId":"44"},{"authorId":"author_fanbox","remoteId":"44"}]}`},
		{"POST sync/lists", `{}`},
		{"POST sync/lists", `{"platformIds":["patreon"]}`},
		{"POST sync/lists", `{"authorIds":["author_local"]}`},
		{"POST sync/lists", `{"authorIds":["author_x"],"from":""}`},
		{"POST sync/lists", `{"authorIds":["author_x"],"from":"2026-02-29"}`},
		{"POST sync/lists", `{"authorIds":["author_x"],"from":"2026-03-01T00:00:00Z"}`},
		{"POST sync/lists", `{"authorIds":["author_x"],"to":"2026-03-01"}`},
		{"POST sync/lists", `{"authorIds":["author_x"],"from":"2026-03-01","to":""}`},
		{"POST sync/lists", `{"authorIds":["author_x"],"from":"2026-03-01","to":"2026-04-31"}`},
		{"POST sync/lists", `{"authorIds":["author_x"],"from":"2026-03-01","to":"2026-02-28"}`},
		{"POST sync/lists", `{"platformIds":["fanbox","x"],"sinceLastSync":true,"from":"2026-03-01"}`},
		{"POST sync/lists", `{"authorIds":["author_x"],"sinceLastSync":true,"from":"2026-03-01","to":"2026-03-08"}`},
		{"POST sync/runs", `{"items":[]}`},
		{"POST sync/runs", `{"items":[{"authorId":"author_x","remoteId":"42","url":"https://elsewhere.test/"}]}`},
		{"POST sync/runs", `{"items":[{"authorId":"author_x","remoteId":"42"},{"authorId":"author_x","remoteId":"42"}]}`},
		{"POST sync/runs", `{"items":[{"authorId":"author_x","remoteId":"42","restore":true}]}`},
		{"POST sync/updates", `{"items":[{"authorId":"author_x","remoteId":"42","overwrite":true}]}`},
		{"GET sync/updates?limit=1", ""},
		{"POST sync/updates/apply", `{"items":[]}`},
		{"POST sync/updates/apply", `{"items":[{"postId":"post_author_fanbox_42","revision":1}]}`},
		{"POST sync/updates/discard", `{"items":[{"postId":"","id":"update_1"}]}`},
	}
	for _, tc := range invalid {
		c.call(t, tc.route, tc.body, 400, `"code":"invalid"`)
	}
	if raw := c.call(t, bothLists, "", 200); strings.Contains(raw, `"ignored":true`) {
		t.Fatal("invalid request partially applied")
	}
	c.call(t, "POST sync/runs", `{"items":[{"authorId":"author_fanbox","remoteId":"42"},{"authorId":"author_x","remoteId":"unknown"}]}`, 404)
	if n := len(c.Tasks.List()); n != 0 {
		t.Fatalf("invalid request enqueued %d tasks", n)
	}
	for _, tc := range []struct{ method, path, body string }{
		{"POST", "lists", `{"platformIds":["x"]}`},
		{"PUT", "ignored", `{"ignored":true,"items":[{"authorId":"author_fanbox","remoteId":"44"}]}`},
		{"POST", "updates/apply", `{"items":[{"postId":"post_author_fanbox_42","id":"update_1","revision":1}]}`},
	} {
		req := httptest.NewRequest(tc.method, testOrigin+"/api/sync/"+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Origin", "https://other.example")
		w := httptest.NewRecorder()
		c.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Fatalf("cross-origin %s: %d", tc.path, w.Code)
		}
	}
	if _, err := c.Access.Setup("", "protection", false, false); err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"GET sync/scope", bothLists, "PUT sync/ignored", "POST sync/lists", "POST sync/runs", "POST sync/updates",
		"GET sync/updates", "GET sync/updates/post_author_fanbox_42", "POST sync/updates/apply", "POST sync/updates/discard"} {
		c.call(t, route, "", 401, `"code":"unauthorized"`)
	}
}
