package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"postpock/internal/syncing"
	"postpock/internal/tasks"
)

func TestSyncAPIUsesPrimaryConnection(t *testing.T) {
	c := syncClient(t)
	b := c.dbs.active
	// B has a different saved login. Its state should only become visible
	// after promotion, including for A's authors.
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
	events("connections", `"state":"disconnected"`)
	onlyB := "?databaseId=" + b.db.ID
	for _, suffix := range []string{"", onlyB} {
		data := c.call(t, "GET connections"+suffix, "", 200)
		if strings.Count(data, `"state":"disconnected"`) != 2 || strings.Contains(data, "Archive account") || strings.Contains(data, "databaseId") {
			t.Fatal(data)
		}
		c.call(t, "GET connections/x/authors"+suffix, "", 409, "notConnected")
	}
	c.call(t, "PUT platforms/order", `{"ids":["x","fanbox","fantia","patreon"]}`, 200)
	c.call(t, "GET sync/scope", "", 200, `[{"id":"x"`, author, "author_x", a.db.ID, b.db.ID)
	if scoped := c.call(t, "GET sync/scope"+onlyB, "", 200, "author_x"); strings.Contains(scoped, author) {
		t.Fatal("another library's author in scoped result")
	}
	c.call(t, "GET sync/lists?authorIds="+author+",author_x", "", 200, author, "post_author_x_42")
	c.call(t, "GET sync/lists?authorIds=author_x&databaseId="+a.db.ID, "", 400)
	// An update that waits in an attachment is decided on like any other.
	c.call(t, "GET sync/updates", "", 200, `[{"databaseId":"`+b.db.ID+`","id":"update_1"`)
	c.call(t, "GET sync/updates/post_author_fanbox_42", "", 200, `"databaseId":"`+b.db.ID+`"`, "Second edition")
	c.call(t, "POST sync/updates/apply", `{"items":[{"postId":"post_author_fanbox_42","id":"update_1","revision":1}]}`, 200, `"applied":["post_author_fanbox_42"]`)
	c.call(t, "GET posts/post_author_fanbox_42", "", 200, "Second edition")
	check := func(code string) {
		t.Helper()
		data := c.call(t, "POST sync/lists", `{"platformIds":["x"]}`, 202)
		var accepted syncing.Accepted
		if err := json.Unmarshal([]byte(data), &accepted); err != nil || len(accepted.TaskIDs) != 2 {
			t.Fatalf("expected one task per content library: %v %s", err, data)
		}
		owners := map[string]bool{a.db.ID: true, b.db.ID: true}
		for _, id := range accepted.TaskIDs {
			v := waitTask(t, c, id, tasks.Failed)
			if !owners[v.DatabaseID] || v.Error != code {
				t.Fatalf("wrong connection for %s: %+v", v.DatabaseID, v)
			}
			delete(owners, v.DatabaseID)
		}
	}
	check("notConnected")
	c.call(t, "PUT database/primary", fmt.Sprintf(`{"id":%q}`, b.db.ID), 200)
	events("connections", "Archive account")
	c.call(t, "GET connections/x/authors?databaseId="+a.db.ID, "", 200, "artist")
	check("connectionExpired")
	c.call(t, "GET sync/lists?authorIds=author_x", "", 200, "post_author_x_42")
	c.call(t, "DELETE connections/x?databaseId="+a.db.ID, "", 200)
	c.call(t, "GET connections/x/authors"+onlyB, "", 409, "notConnected")
	check("notConnected")
}

func TestPrimaryRosterAndLoginSurviveAttachmentChanges(t *testing.T) {
	c, driver := connectionClient(t)
	primary := c.dbs.active
	events := connectionStream(t, c)
	events("connections", "Reader")
	c.call(t, "POST connections/x/sign-in", "", 202)
	events("connections", `"stage":"waiting"`)
	path := t.TempDir()
	c.call(t, "POST database/mount", fmt.Sprintf(`{"path":%q,"create":true}`, path), 200)
	b := c.dbs.members[1].db
	q := "?databaseId=" + b.db.ID
	c.call(t, "GET connections"+q, "", 200, "Reader", `"stage":"waiting"`)
	if data := c.call(t, "GET connections/x/authors"+q, "", 200, "artist", `"inLibrary":false`); strings.Contains(data, "databaseIds") {
		t.Fatal(data)
	}
	data := c.call(t, "POST connections/x/authors/add"+q, `{"ids":["101"]}`, 200)
	var ids []string
	if err := json.Unmarshal([]byte(data), &ids); err != nil || len(ids) != 1 {
		t.Fatal(data)
	}
	c.call(t, "GET connections/x/authors"+q, "", 200, ids[0], `"inLibrary":true`)
	// Not in the primary, but the page still has to know that somebody is saved.
	saved := fmt.Sprintf(`"databaseIds":[%q]`, b.db.ID)
	c.call(t, "GET connections/x/authors"+q, "", 200, saved)
	c.call(t, "GET connections/x/authors", "", 200, `"inLibrary":false`, saved)
	c.call(t, "GET authors/"+ids[0]+"?databaseId="+primary.db.ID, "", 404)
	c.call(t, "GET authors/"+ids[0]+q, "", 200, "Creator")
	c.call(t, "GET platforms/x/deletion"+q, "", 200, `"account":null`)
	c.call(t, "DELETE platforms/x"+q, "", 200)
	c.call(t, "GET connections", "", 200, "Reader", `"stage":"waiting"`)
	c.call(t, "DELETE database/mount/"+b.db.ID, "", 200)
	c.call(t, "GET connections", "", 200, "Reader", `"stage":"waiting"`)
	c.call(t, "POST database/mount", fmt.Sprintf(`{"path":%q}`, path), 200)
	c.call(t, "PUT database/primary", fmt.Sprintf(`{"id":%q}`, b.db.ID), 200)
	driver.checkClosed(t)
	if data := c.call(t, "GET connections", "", 200); strings.Contains(data, "Reader") || strings.Count(data, `"state":"disconnected"`) != 2 {
		t.Fatal(data)
	}
	c.call(t, "PUT database/primary", fmt.Sprintf(`{"id":%q}`, primary.db.ID), 200)
	c.call(t, "GET connections", "", 200, "Reader", `"progress":null`)
}

func TestDormantLoginStaysUntouched(t *testing.T) {
	c := client(t)
	a := c.dbs.active.dir.Path
	b := filepath.Join(c.ProgramDir, "archive")
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, b), 200)
	// Loading this invalid session through connect.New would expire and erase it.
	if err := c.dbs.active.db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO connections(platform_id,account,browser,session,invalid)
 VALUES(2,'{"id":"75","name":"Inactive"}','chrome',x'ABCD',0)`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q,"attachments":[%q]}`, a, b), 200)
	archive := c.dbs.members[1].db
	q := "?databaseId=" + archive.db.ID
	// Force config replacement to fail after the candidate was loaded.
	file := filepath.Join(c.ProgramDir, "config.toml")
	if err := os.Rename(file, file+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file, 0700); err != nil {
		t.Fatal(err)
	}
	original := c.dbs.connections
	c.call(t, "PUT database/primary", fmt.Sprintf(`{"id":%q}`, archive.db.ID), 503)
	if c.dbs.connections != original {
		t.Fatal("failed promotion replaced the active login")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(file+".old", file); err != nil {
		t.Fatal(err)
	}
	c.call(t, "GET platforms/x/deletion"+q, "", 200, `"account":null`)
	c.call(t, "DELETE platforms/x"+q, "", 200)
	if err := archive.db.Read(t.Context(), func(tx *sql.Tx) error {
		var ok bool
		if err := tx.QueryRow(`SELECT invalid=0 AND session=x'ABCD' FROM connections WHERE platform_id=2`).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			t.Fatal("dormant session modified")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPromotionCancelsOnlyPlatformWork(t *testing.T) {
	c := client(t)
	c.call(t, "POST database/mount", fmt.Sprintf(`{"path":%q,"create":true}`, t.TempDir()), 200)
	a, b := c.dbs.active, c.dbs.members[1].db
	if a.syncer.Platforms != b.syncer.Platforms {
		t.Fatal("expected shared account and limiter")
	}
	old := c.dbs.connections
	submit := func(d *database, kind string) string {
		id, err := d.tasks.Submit(tasks.Job{Type: kind, Platform: "x", Run: func(ctx context.Context, _ *tasks.Task) (tasks.Result, error) { <-ctx.Done(); return nil, ctx.Err() }})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	running := submit(a, "sync")
	queued := submit(b, "sync")
	checking := submit(b, "post-list")
	indexing := submit(b, "index")
	defer c.Tasks.Cancel(indexing)
	if list := b.tasks.List(); len(list) != 3 || list[2].ID != queued || list[2].State != tasks.Queued {
		t.Fatalf("expected shared sync lane: %+v", list)
	}
	c.call(t, "PUT database/primary", fmt.Sprintf(`{"id":%q}`, b.db.ID), 200)
	if old == c.dbs.connections || a.syncer.Platforms != b.syncer.Platforms {
		t.Fatal("connection not rebound")
	}
	for _, id := range []string{running, queued, checking} {
		waitTask(t, c, id, tasks.Canceled)
	}
	for _, v := range c.Tasks.List() {
		if v.ID == indexing && v.State == tasks.Active {
			return
		}
	}
	t.Fatal("primary change interrupted indexing")
}
