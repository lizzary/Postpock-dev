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

	"postpock/internal/config"
	"postpock/internal/tasks"
	"postpock/internal/workspace"
)

func databasePath(path string) string { return fmt.Sprintf(`{"path":%q}`, path) }

// Check the public topology, including which directory each identity names.
// Avoid depending on mount order when a secondary becomes the primary.
func checkDatabases(t *testing.T, c *libraryClient, primary string, want map[string]string) {
	t.Helper()
	var got struct {
		PrimaryID string `json:"primaryId"`
		Databases []struct {
			ID, Path           string
			Primary, Available bool
		}
	}
	data := c.call(t, "GET database", "", 200)
	if err := json.Unmarshal([]byte(data), &got); err != nil {
		t.Fatal(err)
	}
	if got.PrimaryID != primary || len(got.Databases) != len(want) {
		t.Fatal(data)
	}
	seen := map[string]bool{}
	for _, d := range got.Databases {
		if seen[d.ID] || !d.Available || d.Primary != (d.ID == primary) || !strings.EqualFold(d.Path, want[d.ID]) {
			t.Fatal(data)
		}
		seen[d.ID] = true
	}
}

func TestFederationContentOwnership(t *testing.T) {
	c := client(t)
	a := field(t, c.call(t, "GET database", "", 200), "primaryId")
	first, second := c.dbs.active.dir.Path, filepath.Join(c.ProgramDir, "归档 #2")
	platform := field(t, c.call(t, "POST platforms", `{"name":"Archive"}`, 200), "id")
	author := field(t, c.call(t, "POST authors", fmt.Sprintf(`{"name":"Writer","platformId":%q}`, platform), 200), "id")
	c.call(t, "PUT database", databasePath(second), 200)
	b := field(t, c.call(t, "GET database", "", 200), "primaryId")
	c.call(t, "PUT database", databasePath(first), 200)
	c.call(t, "POST database/mount", databasePath(second), 200)
	checkDatabases(t, c, a, map[string]string{a: first, b: second})

	// One display platform represents two separate local rows. A request may
	// use the visible platform ID even when the new author lives on disk B.
	localPlatform := field(t, c.call(t, "POST platforms?databaseId="+b, `{"name":"Archive"}`, 200), "id")
	other := field(t, c.call(t, "POST authors?databaseId="+b, fmt.Sprintf(`{"name":"Writer","platformId":%q}`, platform), 200), "id")
	platforms := c.call(t, "GET platforms", "", 200, platform, localPlatform)
	if strings.Count(platforms, `"name":"Archive"`) != 1 {
		t.Fatal(platforms)
	}
	home := c.call(t, "GET home", "", 200, author, other, `"authorCount":2`, a, b)
	if strings.Count(home, `"name":"Writer"`) != 2 {
		t.Fatal(home)
	}
	c.call(t, "PUT views/author:"+other, `{"columns":3}`, 200)
	c.call(t, "PUT views/home", fmt.Sprintf(`{"authorOrder":[%q,%q]}`, other, author), 200)
	c.call(t, "GET views/home", "", 200, fmt.Sprintf(`"authorOrder":[%q,%q]`, other, author))

	payload := uploadPNG(t)
	upload := field(t, c.call(t, "POST uploads?name=b.png&databaseId="+b, payload, 200), "id")
	post := decodePost(t, c.saved(t, "POST authors/"+other+"/posts", fmt.Sprintf(`{"title":"Original","body":[{"type":"image","fileId":%q}]}`, upload)))
	if len(post.Files) != 1 {
		t.Fatal(post)
	}
	file := post.Files[0].ID
	c.call(t, "PUT files/"+file+"/notes", `{"notes":[{"text":"My note"}]}`, 200)
	c.call(t, "PATCH favorites", fmt.Sprintf(`{"add":[%q]}`, post.ID), 200)
	c.call(t, "PATCH posts/"+post.ID, `{"revision":1,"title":"Revised"}`, 200)
	token := field(t, c.call(t, "POST posts/delete", fmt.Sprintf(`{"ids":[%q]}`, post.ID), 200), "token")
	c.call(t, "GET posts/"+post.ID, "", 404)
	c.call(t, "POST posts/restore", fmt.Sprintf(`{"token":%q}`, token), 200, post.ID)
	c.call(t, "GET posts/"+post.ID+"?databaseId="+a, "", 404)
	link := field(t, c.saved(t, "POST authors/"+author+"/posts", fmt.Sprintf(`{"title":"Link","body":[{"type":"linkCard","link":{"postId":%q}}]}`, post.ID), `"kind":"internal"`, "Revised"), "id")
	// Validate every target before deleting either database's rows.
	c.call(t, "POST posts/delete", fmt.Sprintf(`{"ids":[%q,"not-found"]}`, link), 404)
	token = field(t, c.call(t, "POST posts/delete", fmt.Sprintf(`{"ids":[%q,%q]}`, link, post.ID), 200), "token")
	c.call(t, "GET home", "", 200, `"overview":{"authorCount":2,"postCount":0`)
	c.call(t, "POST posts/restore", fmt.Sprintf(`{"token":%q}`, token), 200, link, post.ID)
	if c.fetch(t, "/media/"+file, "", 200).Body.String() != payload {
		t.Fatal("wrong media bytes")
	}

	c.call(t, "DELETE database/mount/"+b, "", 200)
	c.call(t, "GET posts/"+link, "", 200, `"kind":"missing"`)
	c.call(t, "GET posts/"+post.ID, "", 404)
	c.call(t, "GET authors/"+other, "", 404)
	c.call(t, "GET favorites", "", 200, `"ids":[]`)
	c.call(t, "POST authors?databaseId="+b, `{"name":"stale","platformId":"x"}`, 503)
	c.fetch(t, "/media/"+file, "", 404)
	c.call(t, "GET home", "", 200, `"authorCount":1`, `"postCount":1`)
	if !t.Run("use B independently", func(t *testing.T) {
		separate := openClient(t, t.TempDir(), second)
		checkDatabases(t, separate, b, map[string]string{b: second})
		separate.call(t, "GET home", "", 200, other, localPlatform, `"authorCount":1`, `"postCount":1`)
		separate.call(t, "GET posts/"+link, "", 404)
		separate.call(t, "GET posts/"+post.ID, "", 200, "Revised")
		separate.call(t, "POST media/items", fmt.Sprintf(`{"ids":[%q]}`, file), 200, "My note")
		separate.call(t, "GET favorites", "", 200, post.ID)
		separate.call(t, "GET views/author:"+other, "", 200, `"columns":3`)
		separate.call(t, "GET views/home", "", 200, "null")
		if separate.fetch(t, "/media/"+file, "", 200).Body.String() != payload {
			t.Fatal("media missing on B")
		}
	}) {
		return
	}
	c.call(t, "POST database/mount", databasePath(second), 200)
	c.call(t, "GET posts/"+link, "", 200, `"kind":"internal"`, "Revised")
}

func TestFederationPrimaryAndPreferences(t *testing.T) {
	base := t.TempDir()
	first, second, third := filepath.Join(base, "data"), filepath.Join(base, "b"), filepath.Join(base, "c")
	var a, b, d string
	if !t.Run("mount and promote", func(t *testing.T) {
		c := openClient(t, base, first)
		a = field(t, c.call(t, "GET database", "", 200), "primaryId")
		c.call(t, "PUT database", databasePath(second), 200)
		b = field(t, c.call(t, "GET database", "", 200), "primaryId")
		c.call(t, "PUT database", databasePath(third), 200)
		d = field(t, c.call(t, "GET database", "", 200), "primaryId")

		// B normally mounts C. Mounting B on A must neither mount C
		// recursively nor rewrite B's private list of attachments.
		c.call(t, "PUT database", fmt.Sprintf(`{"path":%q,"attachments":[%q]}`, second, third), 200)
		checkDatabases(t, c, b, map[string]string{b: second, d: third})
		c.call(t, "PUT database", databasePath(first), 200)
		c.call(t, "POST database/mount", databasePath(second), 200)
		checkDatabases(t, c, a, map[string]string{a: first, b: second})
		c.call(t, "DELETE database/mount/"+b, "", 200)
		c.call(t, "PUT database", databasePath(second), 200)
		checkDatabases(t, c, b, map[string]string{b: second, d: third})
		c.call(t, "PUT database", fmt.Sprintf(`{"path":%q,"attachments":[%q,%q]}`, first, second, third), 200)
		c.call(t, "PATCH settings", `{"language":"en","syncThreads":7,"theme":"dark"}`, 200)
		c.call(t, "POST database/sync", fmt.Sprintf(`{"ids":[%q]}`, d), 200)
		c.call(t, "PUT database/primary", fmt.Sprintf(`{"id":%q}`, b), 200)
		checkDatabases(t, c, b, map[string]string{a: first, b: second, d: third})
		c.call(t, "GET settings", "", 200, `"theme":"light"`, `"syncThreads":4`)
	}) {
		return
	}
	cfg, err := config.Open(base)
	if err != nil {
		t.Fatal(err)
	}
	path := cfg.Snapshot().Database.Path
	if !strings.EqualFold(path, second) {
		t.Fatalf("wrong primary after restart: %q", path)
	}
	c := openClient(t, base, path)
	checkDatabases(t, c, b, map[string]string{a: first, b: second, d: third})
	c.call(t, "PUT database/primary", fmt.Sprintf(`{"id":%q}`, d), 200)
	c.call(t, "GET settings", "", 200, `"theme":"dark"`, `"language":"en"`, `"syncThreads":7`)
	c.call(t, "PATCH settings", `{"syncThreads":3}`, 200)
	c.call(t, "POST database/sync", `{"all":true}`, 200)
	for _, path := range []string{first, second} {
		c.call(t, "PUT database", fmt.Sprintf(`{"path":%q,"attachments":[]}`, path), 200)
		c.call(t, "GET settings", "", 200, `"syncThreads":3`)
	}
	checkDatabases(t, c, b, map[string]string{b: second})
}

func TestFederationSnapshotAndDetachOnlyCancelTheirOwnJobs(t *testing.T) {
	c := client(t)
	first, second := c.dbs.active.dir.Path, filepath.Join(c.ProgramDir, "b")
	a := field(t, c.call(t, "GET database", "", 200), "primaryId")
	c.call(t, "PUT database", databasePath(second), 200)
	b := field(t, c.call(t, "GET database", "", 200), "primaryId")
	// A physical copy keeps A's database ID. Rejecting it must not shut
	// down A's own jobs, even though the scheduler groups them by ID.
	clone := t.TempDir()
	data, err := os.ReadFile(filepath.Join(first, "postpock.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(clone, "postpock.db"), data, 0600); err != nil {
		t.Fatal(err)
	}
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q,"attachments":[%q]}`, first, second), 200)
	author := field(t, c.call(t, "POST authors?databaseId="+b, `{"name":"Before","platformId":"x"}`, 200), "id")
	c.call(t, "GET snapshots/working/changes", "", 200)
	c.snapshotJob(t, "POST snapshots", fmt.Sprintf(`{"name":"Only B","authorIds":[%q]}`, author))
	c.call(t, "GET snapshots?databaseId="+a, "", 200, `"snapshots":[]`)
	snapshot := field(t, c.call(t, "GET snapshots?databaseId="+b, "", 200), "currentId")
	c.call(t, "PATCH authors/"+author, `{"name":"After"}`, 200)
	primaryAuthor := field(t, c.call(t, "POST authors", `{"name":"On A","platformId":"x"}`, 200), "id")
	ready, done := make(chan struct{}), make(chan struct{})
	defer close(done)
	job, err := c.Tasks.ForDatabase(a).Submit(tasks.Job{Type: "export", Run: func(ctx context.Context, _ *tasks.Task) (tasks.Result, error) {
		close(ready)
		select {
		case <-done:
		case <-ctx.Done():
		}
		return nil, ctx.Err()
	}})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-ready:
	case <-t.Context().Done():
		t.Fatal("job did not start")
	}
	checkJob := func() {
		t.Helper()
		for _, v := range c.Tasks.List() {
			if v.ID == job && v.State == tasks.Active && v.Cancelable {
				return
			}
		}
		t.Fatal("an unrelated task on A was canceled or removed")
	}
	c.call(t, "POST database/mount", databasePath(clone), 409)
	checkJob()
	c.snapshotJob(t, "POST snapshots/"+snapshot+"/load", "{}")
	checkJob()
	c.call(t, "GET authors/"+author, "", 200, "Before")
	c.call(t, "DELETE database/mount/"+b, "", 200)
	c.call(t, "GET authors/"+primaryAuthor, "", 200, "On A")
	checkJob()
}

func TestFederationRejectsUnavailableMounts(t *testing.T) {
	base := t.TempDir()
	first, second := filepath.Join(base, "data"), filepath.Join(base, "b")
	var a, b string
	if !t.Run("validated mount", func(t *testing.T) {
		c := openClient(t, base, first)
		a = field(t, c.call(t, "GET database", "", 200), "primaryId")
		c.call(t, "PUT database", databasePath(second), 200)
		b = field(t, c.call(t, "GET database", "", 200), "primaryId")
		c.call(t, "PUT database", databasePath(first), 200)
		missing := filepath.Join(base, "absent")
		c.call(t, "POST database/mount", databasePath(missing), 503)
		if _, err := os.Stat(missing); !os.IsNotExist(err) {
			t.Fatal("mount created a new directory", err)
		}
		lock, err := workspace.Reserve(second)
		if err != nil {
			t.Fatal(err)
		}
		c.call(t, "POST database/mount", databasePath(second), 409)
		if err := lock.Close(); err != nil {
			t.Fatal(err)
		}
		checkDatabases(t, c, a, map[string]string{a: first})
		c.call(t, "POST database/mount", databasePath(second), 200)
		c.call(t, "POST database/mount", databasePath(second), 409)
		checkDatabases(t, c, a, map[string]string{a: first, b: second})
	}) {
		return
	}
	// A missing drive must not be created as an empty PostPock database.
	if err := os.Rename(second, second+".offline"); err != nil {
		t.Fatal(err)
	}
	if !t.Run("missing disk", func(t *testing.T) {
		c := openClient(t, base, first)
		c.call(t, "GET database", "", 200, b, `"available":false`)
		c.call(t, "GET home", "", 200)
		c.call(t, "POST authors?databaseId="+b, `{"name":"stale","platformId":"x"}`, 503)
		if _, err := os.Stat(second); !os.IsNotExist(err) {
			t.Fatal("missing directory was recreated", err)
		}
		if err := os.Rename(second+".offline", second); err != nil {
			t.Fatal(err)
		}
		c.call(t, "POST database/mount", databasePath(second), 200)
		checkDatabases(t, c, a, map[string]string{a: first, b: second})
	}) {
		return
	}
	if err := os.Rename(second, second+".offline"); err != nil {
		t.Fatal(err)
	}
	if !t.Run("different disk", func(t *testing.T) {
		c := openClient(t, t.TempDir(), second)
		c.call(t, "POST authors", `{"name":"Replacement","platformId":"x"}`, 200)
	}) {
		return
	}
	c := openClient(t, base, first)
	c.call(t, "GET database", "", 200, b, `"available":false`)
	c.call(t, "GET home", "", 200, `"authors":[]`)
	c.call(t, "DELETE database/mount/"+b, "", 200)
	c.call(t, "POST database/mount", databasePath(second), 200)
	c.call(t, "GET home", "", 200, "Replacement")
}

func TestFederationMissingPrimaryPausesUntilUserChooses(t *testing.T) {
	base := t.TempDir()
	first, second := filepath.Join(base, "data"), filepath.Join(base, "b")
	if !t.Run("configure", func(t *testing.T) {
		c := openClient(t, base, first)
		c.call(t, "PUT database", databasePath(second), 200)
		c.call(t, "POST authors", `{"name":"Independent","platformId":"x"}`, 200)
		c.call(t, "PUT database", fmt.Sprintf(`{"path":%q,"attachments":[%q]}`, first, second), 200)
	}) {
		return
	}
	if err := os.Rename(first, first+".offline"); err != nil {
		t.Fatal(err)
	}
	c := openClient(t, base, first)
	c.call(t, "GET home", "", 503, "databaseUnavailable")
	c.call(t, "POST authors", `{"name":"Do not redirect","platformId":"x"}`, 503)
	c.call(t, "PUT database", databasePath(first), 503)
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Fatal("missing primary was recreated", err)
	}
	c.call(t, "PUT database", databasePath(second), 200)
	c.call(t, "GET home", "", 200, "Independent", `"authorCount":1`)
}

func TestFederationClearReferencesRestoresStandalone(t *testing.T) {
	base := t.TempDir()
	first, second := filepath.Join(base, "data"), filepath.Join(base, "b")
	var a, local string
	if !t.Run("clear primary references", func(t *testing.T) {
		c := openClient(t, base, first)
		a = field(t, c.call(t, "GET database", "", 200), "primaryId")
		local = field(t, c.call(t, "POST authors", `{"name":"Local","platformId":"x"}`, 200), "id")
		c.call(t, "PUT database", databasePath(second), 200)
		remote := field(t, c.call(t, "POST authors", `{"name":"Remote","platformId":"x"}`, 200), "id")
		c.call(t, "PUT database", fmt.Sprintf(`{"path":%q,"attachments":[%q]}`, first, second), 200)
		c.call(t, "PUT views/home", fmt.Sprintf(`{"authorOrder":[%q,%q]}`, remote, local), 200)
		if err := c.dbs.active.db.Write(t.Context(), func(tx *sql.Tx) error {
			_, err := tx.Exec("DROP TABLE library_refs")
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}) {
		return
	}
	c := openClient(t, base, first)
	checkDatabases(t, c, a, map[string]string{a: first})
	c.call(t, "GET home", "", 200, local, `"authorCount":1`)
	if len(c.dbs.config.Snapshot().Database.Attachments) != 0 {
		t.Fatal("stale attachment paths remain in program settings")
	}
}

func TestRestorePrimaryWithoutRestart(t *testing.T) {
	c := client(t)
	a, b := c.dbs.active.dir.Path, filepath.Join(c.ProgramDir, "b")
	c.call(t, "POST authors", `{"name":"Primary","platformId":"x"}`, 200)
	c.call(t, "PUT database", databasePath(b), 200)
	attached := c.dbs.active.db.ID
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q,"attachments":[%q]}`, a, b), 200)
	// Simulate the OS invalidating the old primary's SQLite handles.
	if err := c.dbs.active.db.Close(); err != nil {
		t.Fatal(err)
	}
	c.call(t, "GET home", "", 503)
	c.call(t, "POST authors?databaseId="+attached, `{"platformId":"x","name":"Rejected"}`, 503)
	c.call(t, "PUT database", databasePath(a), 200)
	c.call(t, "GET home", "", 200, "Primary", `"authorCount":1`)
	c.call(t, "GET database", "", 200, attached)
	if err := c.dbs.active.db.Close(); err != nil {
		t.Fatal(err)
	}
	c.call(t, "PUT database/primary", fmt.Sprintf(`{"id":%q}`, attached), 200, `"available":false`)
	c.call(t, "GET home", "", 200, `"authors":[]`)
	c.call(t, "POST database/mount", databasePath(a), 200)
	c.call(t, "GET home", "", 200, "Primary")
}
