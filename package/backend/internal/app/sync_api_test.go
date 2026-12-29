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

// Seed a completed check without a browser. Two platforms use the same
// remote ID so that a join or a selection by remote ID alone would fail.
func syncClient(t *testing.T) *libraryClient {
	t.Helper()
	c := client(t)
	original := content.Original{Title: "Archived", PublishedAt: 1000, Body: "[]"}
	err := c.dbs.active.db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO authors(id,platform_id,handle,name)
            SELECT 'author_'||id,pk,'user_'||id,name FROM platforms WHERE builtin=1;
            INSERT INTO authors(id,platform_id,name)
            SELECT 'author_local',pk,'Local only' FROM platforms WHERE id='x';
            INSERT INTO checklists(author_id,checked_at)
            SELECT pk,5000 FROM authors WHERE id IN ('author_fanbox','author_x');
            WITH entries(author,remote,status,reason,stamp) AS (VALUES
                ('fanbox','42','updated',NULL,4000), ('fanbox','43','synced','gone',3000),
                ('fanbox','44','unsynced',NULL,2000), ('fanbox','45','unavailable','noAccess',1000),
                ('x','42','synced',NULL,1000))
            INSERT INTO checklist_items(author_id,remote_id,status,reason,title,published_at,source_url,plan,source_updated_at)
            SELECT a.pk,remote,status,reason,'Remote '||remote,stamp,'https://example.test/posts/'||remote,'300',4500
            FROM entries JOIN authors a ON a.id='author_'||author;
            INSERT INTO posts(id,author_id,remote_id,title,title_key,published_at,archived_at,body,language,fingerprint,source_hash,parser_version)
            SELECT 'post_'||a.id||'_'||i.remote_id,a.pk,i.remote_id,'Archived','archived',1000,2000,'[]','en',?,?,1
            FROM checklist_items i JOIN authors a ON a.pk=i.author_id WHERE i.status IN ('synced','updated')`,
			original.Fingerprint(), original.SourceHash(nil, nil, nil))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

const bothLists = "GET sync/checklists?authorIds=author_fanbox,author_x"

func TestSyncAPIChecklists(t *testing.T) {
	c := syncClient(t)
	var scope []syncing.Platform
	raw := c.call(t, "GET sync/scope", "", 200)
	if err := json.Unmarshal([]byte(raw), &scope); err != nil || len(scope) != 2 ||
		scope[0].ID != "fanbox" || scope[1].ID != "x" || len(scope[0].Authors) != 1 || len(scope[1].Authors) != 1 {
		t.Fatalf("scope: %v %s", err, raw)
	}
	f := scope[0].Authors[0]
	if f.ID != "author_fanbox" || f.Handle != "user_fanbox" || f.CheckedAt == nil || f.CheckedAt.UnixMilli() != 5000 ||
		f.Counts != (syncing.Counts{Synced: 1, Unsynced: 1, Updated: 1, Unavailable: 1}) || scope[1].Authors[0].Counts.Synced != 1 {
		t.Fatalf("bad counts: %s", raw)
	}
	var lists []syncing.Checklist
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
	c.call(t, "GET sync/checklists?authorIds="+field(t, data, "id"), "", 200, `"checkedAt":null`, `"items":[]`)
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
	event("checklists", `"authorIds":["author_fanbox"]`)
	c.call(t, "PUT sync/ignored", mixed, 200, `"changed":[]`)
	c.call(t, "POST sync/runs", `{"items":[`+targets+`]}`, 202, `"taskIds":[]`)
	if n := len(c.Tasks.List()); n != 0 {
		t.Fatalf("ignored posts scheduled %d tasks", n)
	}

	check := func(ignored bool) {
		t.Helper()
		var lists []syncing.Checklist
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
	event("checklists", `"authorIds":["author_fanbox"]`)
	c.call(t, "PUT sync/ignored", undo, 200, `"changed":[]`)
	check(false)
}

func TestSyncAPIRestoreClearsIgnore(t *testing.T) {
	c := syncClient(t)
	const deletePost = `{"ids":["post_author_x_42"]}`
	const ignore = `{"ignored":true,"items":[{"authorId":"author_x","remoteId":"42"}]}`
	const list = "GET sync/checklists?authorIds=author_x"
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
			raw := c.call(t, "GET sync/checklists?authorIds="+tc.author, "", 200)
			var lists []syncing.Checklist
			if err := json.Unmarshal([]byte(raw), &lists); err != nil || len(lists) != 1 || len(lists[0].Items) == 0 {
				t.Fatalf("checklist: %v %s", err, raw)
			}
			return lists[0].Items[0]
		}
		c.call(t, "PATCH posts/"+id, `{"revision":1,"title":"Edited","subtitle":"Mine"}`, 200, `"localModified":true`)
		event("checklists", id)
		edited := item()
		if !edited.LocalModified || edited.EditedAt == nil || !slices.Equal(edited.ModifiedFields, []string{"title", "subtitle"}) ||
			edited.Status != tc.status || edited.LocalTitle == nil || *edited.LocalTitle != "Edited" || edited.Title != "Remote 42" {
			t.Fatalf("local changes: %+v", edited)
		}
		c.call(t, "PATCH posts/"+id, `{"revision":2,"title":"Archived","subtitle":"","archivedAt":"2026-01-01T00:00:00Z"}`, 200, `"localModified":false`)
		event("checklists", id)
		if reset := item(); reset.Status != tc.status || reset.LocalModified || reset.EditedAt != nil || len(reset.ModifiedFields) != 0 {
			t.Fatalf("reverted fields: %+v", reset)
		}
		undo := field(t, c.call(t, "POST posts/delete", `{"ids":["`+id+`"]}`, 200), "token")
		event("checklists", id)
		if deleted := item(); deleted.Status != "unsynced" || deleted.PostID != nil || deleted.LocalTitle != nil {
			t.Fatalf("deleted item: %+v", deleted)
		}
		c.call(t, "POST posts/restore", `{"token":"`+undo+`"}`, 200, id)
		event("checklists", id)
		if restored := item(); restored.Status != tc.status || restored.PostID == nil || *restored.PostID != id {
			t.Fatalf("restored item: %+v", restored)
		}
	}
}

func TestSyncAPIDisconnectedTasks(t *testing.T) {
	c := syncClient(t)
	event := connectionStream(t, c)
	event("tasks", "[]")
	before := c.call(t, bothLists, "", 200)
	for _, tc := range []struct{ route, body, kind, unit string }{
		{"checks", `{"platformIds":["fanbox","x"],"authorIds":["author_fanbox"]}`, "status-check", "authors"},
		{"checks", `{"authorIds":["author_fanbox","author_x"],"sinceLastSync":true}`, "status-check", "authors"},
		{"checks", `{"platformIds":["fanbox","x"],"sinceLastSync":true}`, "status-check", "authors"},
		{"checks", `{"authorIds":["author_fanbox","author_x"],"from":"2026-12-22"}`, "status-check", "authors"},
		{"checks", `{"platformIds":["fanbox","x"],"from":"2026-11-29"}`, "status-check", "authors"},
		{"checks", `{"authorIds":["author_fanbox","author_x"],"from":"2025-03-03","to":"2025-03-12"}`, "status-check", "authors"},
		{"checks", `{"platformIds":["fanbox","x"],"from":"2024-02-29","to":"2024-02-29"}`, "status-check", "authors"},
		{"runs", `{"items":[{"authorId":"author_fanbox","remoteId":"42","overwrite":true},{"authorId":"author_x","remoteId":"42"}]}`, "sync", "posts"},
		{"updates", `{"items":[{"authorId":"author_x","remoteId":"42"},{"authorId":"author_fanbox","remoteId":"42"}]}`, "update-check", "posts"},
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
	c.call(t, "GET tasks", "", 200, `"error":"notConnected"`, `"type":"update-check"`)
	if after := c.call(t, bothLists, "", 200); after != before {
		t.Fatal("failed checks changed the last complete checklist")
	}
}

func TestSyncAPIValidationAndAccess(t *testing.T) {
	c := syncClient(t)
	invalid := []struct{ route, body string }{
		{"GET sync/scope?limit=1", ""},
		{"GET sync/checklists", ""},
		{"GET sync/checklists?authorIds=author_fanbox,author_fanbox", ""},
		{"GET sync/checklists?authorIds=author_x,author_local", ""},
		{"GET sync/checklists?authorIds=author_patreon", ""},
		{"PUT sync/ignored", `{"ignored":true,"items":[]}`},
		{"PUT sync/ignored", `{"items":[{"authorId":"author_fanbox","remoteId":"44"}]}`},
		{"PUT sync/ignored", `{"ignored":null,"items":[{"authorId":"author_fanbox","remoteId":"44"}]}`},
		{"PUT sync/ignored", `{"ignored":true,"items":[{"authorId":"","remoteId":"44"}]}`},
		{"PUT sync/ignored", `{"ignored":true,"items":[{"authorId":"author_fanbox","remoteId":""}]}`},
		{"PUT sync/ignored", `{"ignored":true,"items":[{"authorId":"author_fanbox","remoteId":"44","overwrite":true}]}`},
		{"PUT sync/ignored", `{"ignored":true,"items":[{"authorId":"author_fanbox","remoteId":"44"},{"authorId":"author_fanbox","remoteId":"44"}]}`},
		{"POST sync/checks", `{}`},
		{"POST sync/checks", `{"platformIds":["patreon"]}`},
		{"POST sync/checks", `{"authorIds":["author_local"]}`},
		{"POST sync/checks", `{"authorIds":["author_x"],"from":""}`},
		{"POST sync/checks", `{"authorIds":["author_x"],"from":"2026-02-29"}`},
		{"POST sync/checks", `{"authorIds":["author_x"],"from":"2026-03-01T00:00:00Z"}`},
		{"POST sync/checks", `{"authorIds":["author_x"],"to":"2026-03-01"}`},
		{"POST sync/checks", `{"authorIds":["author_x"],"from":"2026-03-01","to":""}`},
		{"POST sync/checks", `{"authorIds":["author_x"],"from":"2026-03-01","to":"2026-04-31"}`},
		{"POST sync/checks", `{"authorIds":["author_x"],"from":"2026-03-01","to":"2026-02-28"}`},
		{"POST sync/checks", `{"platformIds":["fanbox","x"],"sinceLastSync":true,"from":"2026-03-01"}`},
		{"POST sync/checks", `{"authorIds":["author_x"],"sinceLastSync":true,"from":"2026-03-01","to":"2026-03-08"}`},
		{"POST sync/runs", `{"items":[]}`},
		{"POST sync/runs", `{"items":[{"authorId":"author_x","remoteId":"42","url":"https://elsewhere.test/"}]}`},
		{"POST sync/runs", `{"items":[{"authorId":"author_x","remoteId":"42"},{"authorId":"author_x","remoteId":"42"}]}`},
		{"POST sync/updates", `{"items":[{"authorId":"author_x","remoteId":"42","overwrite":true}]}`},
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
		{"POST", "checks", `{"platformIds":["x"]}`},
		{"PUT", "ignored", `{"ignored":true,"items":[{"authorId":"author_fanbox","remoteId":"44"}]}`},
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
	for _, route := range []string{"GET sync/scope", bothLists, "PUT sync/ignored", "POST sync/checks", "POST sync/runs", "POST sync/updates"} {
		c.call(t, route, "", 401, `"code":"unauthorized"`)
	}
}
