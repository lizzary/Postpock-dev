package app

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"postpock/internal/events"
	"postpock/internal/tasks"
	"postpock/internal/workspace"
)

func (c *libraryClient) member(t *testing.T, path string) (id string, available bool, problem string) {
	t.Helper()
	var list struct {
		Databases []struct {
			ID, Path, Problem string
			Available         bool
		}
	}
	data := c.call(t, "GET database", "", 200)
	if err := json.Unmarshal([]byte(data), &list); err != nil {
		t.Fatal(err)
	}
	for _, d := range list.Databases {
		if strings.EqualFold(d.Path, path) {
			return d.ID, d.Available, d.Problem
		}
	}
	t.Fatalf("%s is not listed: %s", path, data)
	return
}

// federated opens base/data with base/b attached. Each has an author.
func federated(t *testing.T, base string) (c *libraryClient, first, second, a, b string) {
	t.Helper()
	first, second = filepath.Join(base, "data"), filepath.Join(base, "b")
	c = openClient(t, base, first)
	a = field(t, c.call(t, "GET database", "", 200), "primaryId")
	c.call(t, "POST authors", `{"name":"On A","platformId":"x"}`, 200)
	c.call(t, "PUT database", databasePath(second), 200)
	b = field(t, c.call(t, "GET database", "", 200), "primaryId")
	c.call(t, "POST authors", `{"name":"On B","platformId":"x"}`, 200)
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q,"attachments":[%q]}`, first, second), 200)
	return
}

func copyLibrary(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.Name() == "postpock.lock" {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0700)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, rel), data, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The handles of a drive that was pulled out stay dead when it is back.
func TestDriveComesBack(t *testing.T) {
	c, _, second, _, b := federated(t, t.TempDir())
	var told int
	c.Events.OnChange(func(e events.Change) {
		if e.Topic == events.Databases {
			told++
		}
	})
	c.dbs.watch(t.Context())
	if told != 0 {
		t.Fatal("announced an unchanged list")
	}
	if err := c.dbs.members[1].db.db.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		c.dbs.watch(t.Context())
	}
	if _, available, problem := c.member(t, second); told != 1 || available || problem != "unavailable" {
		t.Fatalf("announced %d times, available %v, %q", told, available, problem)
	}
	c.call(t, "GET home", "", 200, `"authorCount":1`, "On A")
	c.call(t, "POST authors?databaseId="+b, `{"name":"Too late","platformId":"x"}`, 503, "libraryOffline")
	c.call(t, "POST database/mount", databasePath(second), 200)
	if id, available, _ := c.member(t, second); id != b || !available || told != 2 {
		t.Fatalf("not mounted again: %s %v, announced %d times", id, available, told)
	}
	c.call(t, "GET home", "", 200, `"authorCount":2`)
	c.call(t, "POST database/mount", databasePath(second), 409, `"mounted"`)
	c.call(t, "DELETE database/mount/db_unknown", "", 404)
	c.call(t, "PUT database/primary", `{"id":"db_unknown"}`, 404)
}

func TestDriveComesBackWithAnotherLetter(t *testing.T) {
	c, first, second, a, b := federated(t, t.TempDir())
	if err := c.dbs.members[1].db.db.Close(); err != nil {
		t.Fatal(err)
	}
	// Windows does not rename a directory while its lock is held.
	moved := filepath.Join(c.ProgramDir, "moved")
	copyLibrary(t, second, moved)
	c.call(t, "POST database/mount", databasePath(moved), 200)
	checkDatabases(t, c, a, map[string]string{a: first, b: moved})
	c.call(t, "GET home", "", 200, `"authorCount":2`)
}

// Retrying a missing primary must not lose the libraries that are still there.
func TestRetryKeepsTheOtherLibraries(t *testing.T) {
	c, first, second, a, b := federated(t, t.TempDir())
	if err := c.dbs.active.db.Close(); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(first, "postpock.db")
	if err := os.Rename(file, file+".gone"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		c.call(t, "PUT database", databasePath(first), 503, "unavailable")
		if _, available, _ := c.member(t, second); !available {
			t.Fatal("a failed retry closed the other library")
		}
	}
	c.call(t, "GET home", "", 503, "databaseUnavailable")
	c.call(t, "PUT database/primary", fmt.Sprintf(`{"id":%q}`, b), 200, `"available":false`)
	c.call(t, "GET home", "", 200, "On B", `"authorCount":1`)
	if err := os.Rename(file+".gone", file); err != nil {
		t.Fatal(err)
	}
	c.call(t, "POST database/mount", databasePath(first), 200)
	c.call(t, "PUT database/primary", fmt.Sprintf(`{"id":%q}`, a), 200)
	checkDatabases(t, c, a, map[string]string{a: first, b: second})
	c.call(t, "GET home", "", 200, `"authorCount":2`)
}

func TestChooseAnotherPrimaryAtStartup(t *testing.T) {
	base := t.TempDir()
	var first, second, a, b string
	if !t.Run("configure", func(t *testing.T) { _, first, second, a, b = federated(t, base) }) {
		return
	}
	if err := os.Rename(first, first+".offline"); err != nil {
		t.Fatal(err)
	}
	c := openClient(t, base, first)
	if id, _, problem := c.member(t, first); id != a || problem != "unavailable" {
		t.Fatalf("primary %s: %q", id, problem)
	}
	if id, _, problem := c.member(t, second); id != b || problem != "closed" {
		t.Fatalf("attachment %s: %q", id, problem)
	}
	c.call(t, "PUT database/primary", fmt.Sprintf(`{"id":%q}`, b), 200)
	c.call(t, "GET home", "", 200, "On B", `"authorCount":1`)
	if id, available, _ := c.member(t, first); id != a || available {
		t.Fatal("the missing primary was forgotten")
	}
	if err := os.Rename(first+".offline", first); err != nil {
		t.Fatal(err)
	}
	c.call(t, "POST database/mount", databasePath(first), 200)
	c.call(t, "GET home", "", 200, `"authorCount":2`)
}

func TestMountNewLibrary(t *testing.T) {
	c := client(t)
	c.call(t, "PATCH settings", `{"language":"en"}`, 200)
	empty, full := filepath.Join(c.ProgramDir, "new"), filepath.Join(c.ProgramDir, "full")
	create := func(path string) string { return fmt.Sprintf(`{"path":%q,"create":true}`, path) }
	c.call(t, "POST database/mount", create(empty), 503)
	if _, err := os.Stat(empty); !os.IsNotExist(err) {
		t.Fatal("created a library in place of a missing folder")
	}
	for _, dir := range []string{empty, full} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(full, "notes.txt"), []byte("mine"), 0600); err != nil {
		t.Fatal(err)
	}
	c.call(t, "POST database/mount", databasePath(empty), 503)
	c.call(t, "POST database/mount", create(full), 409, `"occupied"`)
	c.call(t, "POST database/mount", create(empty), 200)
	id, _, _ := c.member(t, empty)
	c.call(t, "PUT database/primary", fmt.Sprintf(`{"id":%q}`, id), 200)
	c.call(t, "GET settings", "", 200, `"language":"en"`)
}

// A snapshot carries the IDs of its authors into another library.
func TestSameAuthorsStayApart(t *testing.T) {
	base := t.TempDir()
	var first, second, b string
	if !t.Run("copy with a snapshot", func(t *testing.T) {
		var c *libraryClient
		c, first, second, _, b = federated(t, base)
		c.snapshotJob(t, "POST snapshots", `{"name":"A"}`)
		snapshot := field(t, c.call(t, "GET snapshots", "", 200), "currentId")
		archive := c.snapshotJob(t, "POST snapshots/export", fmt.Sprintf(`{"path":%q,"ids":[%q]}`, base, snapshot)).Path
		c.snapshotJob(t, "POST snapshots/import?databaseId="+b, databasePath(archive))
		load := "POST snapshots/" + snapshot + "/load?databaseId=" + b
		v := waitTask(t, c, field(t, c.call(t, load, "{}", 202), "taskId"), tasks.Failed)
		if v.Error != "sameAuthors" {
			t.Fatal(v)
		}
		c.call(t, "GET home", "", 200, "On A", "On B", `"authorCount":2`)
		// On its own there is nothing to mix it up with.
		c.call(t, "PUT database", fmt.Sprintf(`{"path":%q,"attachments":[]}`, second), 200)
		c.snapshotJob(t, "POST snapshots/"+snapshot+"/load", "{}")
		c.call(t, "GET home", "", 200, "On A", `"authorCount":1`)
		c.call(t, "POST database/mount", databasePath(first), 409, `"sameAuthors"`, `"names":["On A"]`, `"count":1`)
		c.call(t, "GET home", "", 200, `"authorCount":1`)
	}) {
		return
	}
	// A saved attachment may have been changed elsewhere in the meantime.
	c := openClient(t, base, first)
	if _, available, problem := c.member(t, second); available || problem != "sameAuthors" {
		t.Fatalf("available %v, %q", available, problem)
	}
	c.call(t, "GET favorites", "", 200)
}

// Copying the folder to a larger drive and going on there keeps the identity.
func TestGoOnWithACopy(t *testing.T) {
	c, first, second, a, b := federated(t, t.TempDir())
	moved := filepath.Join(c.ProgramDir, "moved")
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q,"attachments":[]}`, second), 200)
	copyLibrary(t, first, moved)
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q,"attachments":[%q]}`, first, second), 200)
	c.call(t, "POST database/mount", databasePath(moved), 409, `"copy"`)
	lock, err := workspace.Reserve(moved)
	if err != nil {
		t.Fatal(err)
	}
	c.call(t, "PUT database", databasePath(moved), 409, `"locked"`)
	checkDatabases(t, c, a, map[string]string{a: first, b: second})
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	c.call(t, "PUT database", databasePath(moved), 200)
	checkDatabases(t, c, a, map[string]string{a: moved, b: second})
	c.call(t, "GET home", "", 200, `"authorCount":2`)
}

func TestAuthorBringsItsPlatform(t *testing.T) {
	c, _, _, a, b := federated(t, t.TempDir())
	p := field(t, c.call(t, "POST platforms", `{"name":"Zines","color":"#112233","icon":"book"}`, 200), "id")
	author := field(t, c.call(t, "POST authors?databaseId="+b, fmt.Sprintf(`{"name":"Press","platformId":%q}`, p), 200, fmt.Sprintf(`"platformId":%q`, p)), "id")
	if strings.Count(c.call(t, "GET platforms", "", 200, a, b), `"name":"Zines"`) != 1 {
		t.Fatal("the platform is listed twice")
	}
	c.call(t, "GET platforms?databaseId="+b, "", 200, "Zines", "#112233", "book")
	c.call(t, "GET authors/"+author+"?databaseId="+b, "", 200)
	c.call(t, "POST authors?databaseId="+b, `{"name":"Nobody","platformId":"platform_unknown"}`, 400, "platformId")
}
