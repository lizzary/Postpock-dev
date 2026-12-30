package app

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"postpock/internal/syncing"
	"postpock/internal/tasks"
)

func TestSyncAPIUsesOwningConnection(t *testing.T) {
	c := syncClient(t)
	b := c.dbs.active
	// No live account needed. B's expired login distinguishes its jobs from
	// the disconnected primary even though both authors use the same handle.
	err := b.db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO connections(platform_id,account,browser,session,invalid)
			VALUES(2,'{"id":"75","name":"Archive account"}','chrome',NULL,1);
			INSERT INTO account_authors(platform_id,remote_id,handle,name,profile)
			VALUES(2,'101','artist','Creator','{"following":true}')`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, filepath.Join(c.ProgramDir, "primary")), 200)
	a := c.dbs.active
	author := field(t, c.call(t, "POST authors", `{"name":"X","platformId":"x","handle":"user_x"}`, 200), "id")
	c.call(t, "POST database/mount", fmt.Sprintf(`{"path":%q}`, b.dir.Path), 200)
	events := connectionStream(t, c)
	events("connections", "Archive account")
	onlyB := "?databaseId=" + b.db.ID
	c.call(t, "GET connections", "", 200, a.db.ID, b.db.ID, "Archive account")
	c.call(t, "GET connections/x/authors", "", 409, "notConnected")
	c.call(t, "GET connections/x/authors"+onlyB, "", 200, "artist")
	c.call(t, "PUT platforms/order", `{"ids":["x","fanbox","fantia","patreon"]}`, 200)
	c.call(t, "GET sync/scope", "", 200, `[{"id":"x"`, author, "author_x", a.db.ID, b.db.ID)
	if scoped := c.call(t, "GET sync/scope"+onlyB, "", 200, "author_x"); strings.Contains(scoped, author) {
		t.Fatal("another library's author in scoped result")
	}
	c.call(t, "GET sync/checklists?authorIds="+author+",author_x", "", 200, author, "post_author_x_42")
	c.call(t, "GET sync/checklists?authorIds=author_x&databaseId="+a.db.ID, "", 400)
	data := c.call(t, "POST sync/checks", `{"platformIds":["x"]}`, 202)
	var accepted syncing.Accepted
	if err := json.Unmarshal([]byte(data), &accepted); err != nil || len(accepted.TaskIDs) != 2 {
		t.Fatalf("expected one task per account: %v %s", err, data)
	}
	want := map[string]string{a.db.ID: "notConnected", b.db.ID: "connectionExpired"}
	for _, id := range accepted.TaskIDs {
		v := waitTask(t, c, id, tasks.Failed)
		if code, ok := want[v.DatabaseID]; !ok || code != v.Error {
			t.Fatalf("unexpected account used: %+v", v)
		}
		delete(want, v.DatabaseID)
	}
	c.call(t, "DELETE connections/x"+onlyB, "", 200)
	c.call(t, "GET connections/x/authors"+onlyB, "", 409, "notConnected")
}
