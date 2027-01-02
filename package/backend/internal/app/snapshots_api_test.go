package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"postpock"
	"postpock/internal/events"
	"postpock/internal/snapshots"
	"postpock/internal/tasks"
)

func (c *libraryClient) snapshotJob(t *testing.T, route, body string) tasks.View {
	t.Helper()
	job := c.call(t, route, body, 202)
	return waitTask(t, c, field(t, job, "taskId"), tasks.Done)
}
func (c *libraryClient) timeline(t *testing.T) snapshots.Timeline {
	t.Helper()
	var line snapshots.Timeline
	if err := json.Unmarshal([]byte(c.call(t, "GET snapshots", "", 200)), &line); err != nil {
		t.Fatal(err)
	}
	return line
}
func (c *libraryClient) current(t *testing.T) string {
	t.Helper()
	line := c.timeline(t)
	if line.CurrentID == nil {
		t.Fatal("missing current snapshot")
	}
	return *line.CurrentID
}

func TestSnapshotSelectionAndVisibility(t *testing.T) {
	c := client(t)
	empty := func(body string) {
		t.Helper()
		v := waitTask(t, c, field(t, c.call(t, "POST snapshots", body, 202), "taskId"), tasks.Failed)
		if v.Error != "nothing" {
			t.Fatal(v)
		}
	}
	empty(`{"name":"Empty"}`)
	a := field(t, c.call(t, "POST authors", `{"name":"Alice","platformId":"x"}`, 200), "id")
	b := field(t, c.call(t, "POST authors", `{"name":"Bob","platformId":"fanbox"}`, 200), "id")
	post := field(t, c.saved(t, "POST authors/"+a+"/posts", `{"title":"First"}`), "id")
	second := field(t, c.saved(t, "POST authors/"+b+"/posts", `{"title":"Second"}`), "id")
	c.call(t, "PUT views/home", fmt.Sprintf(`{"authorOrder":[%q,%q]}`, b, a), 200)
	c.snapshotJob(t, "POST snapshots", `{"name":"Initial"}`)
	first := c.current(t)
	empty(`{"name":"No change"}`)
	c.call(t, "PATCH posts/"+post, `{"revision":1,"title":"Edited"}`, 200)
	c.call(t, "PATCH posts/"+second, `{"revision":1,"title":"Not selected"}`, 200)
	c.snapshotJob(t, "POST snapshots", fmt.Sprintf(`{"name":"Partial","authorIds":[%q]}`, a))
	partial := c.current(t)
	changes := c.timeline(t).Working
	if len(changes.Content) != 1 || len(changes.Authors) != 1 || changes.Authors[0].ID != b || changes.Content[0].ID != second {
		t.Fatal(changes)
	}
	c.call(t, "GET snapshots/working/changes", "", 200, second, "Not selected", `"inLibrary":true`)
	c.call(t, "GET snapshots/"+partial+"/changes", "", 200, post, "Edited", `"inLibrary":true`)
	c.call(t, "DELETE snapshots/"+partial, "", 200, `"cleared":false`)
	if c.current(t) != first || len(c.timeline(t).Working.Authors) != 2 {
		t.Fatal("baseline did not move back")
	}
	c.call(t, "POST snapshots/"+partial+"/restore", "", 200)
	if c.current(t) != partial || len(c.timeline(t).Working.Authors) != 1 {
		t.Fatal("undo lost baseline")
	}
	c.call(t, "PUT views/home", `{"theme":"other"}`, 200)
	c.snapshotJob(t, "POST snapshots", `{"name":"Views only","authorIds":[]}`)
	if len(c.timeline(t).Working.Authors) != 1 {
		t.Fatal("empty selection captured an author")
	}
	c.snapshotJob(t, "POST snapshots/"+partial+"/load", `{"saveBefore":true}`)
	line := c.timeline(t)
	if len(line.Snapshots) != 4 || len(line.Working.Content) != 0 || c.current(t) != partial {
		t.Fatalf("unexpected timeline %+v", line)
	}
	c.call(t, "GET posts/"+second, "", 200, `"title":"Second"`)
	c.call(t, "GET posts/"+post, "", 200, `"title":"Edited"`)
	c.call(t, "GET views/home", "", 200, fmt.Sprintf(`"authorOrder":[%q,%q]`, b, a))
	c.snapshotJob(t, "POST snapshots/"+line.Snapshots[0].ID+"/load", "{}")
	c.call(t, "GET posts/"+second, "", 200, "Not selected")
	for _, x := range line.Snapshots[:3] {
		c.call(t, "DELETE snapshots/"+x.ID, "", 200)
	}
	c.call(t, "DELETE snapshots/"+first, "", 409, `"code":"last"`)
	blocked := make(chan struct{})
	_, err := c.dbs.active.tasks.Submit(tasks.Job{Type: "snapshot-export", Run: func(ctx context.Context, _ *tasks.Task) (tasks.Result, error) {
		select {
		case <-blocked:
		case <-ctx.Done():
		}
		return nil, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	c.call(t, "DELETE snapshots/"+first+"?confirm=true", "", 503, `"code":"busy"`)
	close(blocked)
	waitTask(t, c, c.Tasks.List()[0].ID, tasks.Done)
	c.call(t, "DELETE snapshots/"+first+"?confirm=true", "", 200, `"cleared":true`)
	if line := c.timeline(t); len(line.Snapshots) != 0 || line.Bytes != 0 || line.CurrentID != nil {
		t.Fatal(line)
	}
	c.call(t, "GET posts/"+second, "", 200, "Not selected")
	c.call(t, "POST snapshots/"+partial+"/restore", "", 404)
	c.snapshotJob(t, "POST snapshots", `{"name":"Fresh start"}`)
}

func TestSnapshotPortableArchiveAndDelete(t *testing.T) {
	c := client(t)
	dir := t.TempDir()
	platform := field(t, c.call(t, "POST platforms", `{"name":"My platform"}`, 200), "id")
	author := field(t, c.call(t, "POST authors", fmt.Sprintf(`{"name":"Archive","platformId":%q}`, platform), 200), "id")
	pic := uploadPNG(t)
	upload := c.upload(t, "a.png", pic, "image")
	post := decodePost(t, c.saved(t, "POST authors/"+author+"/posts", fmt.Sprintf(`{"title":"Archived","body":[{"type":"image","fileId":%q}]}`, upload)))
	file := post.Files[0].ID
	c.call(t, "GET snapshots", "", 200, `"inLibrary":true`, `"coverId":"`+file+`"`)
	c.call(t, "PUT views/author:"+author, `{"columns":3}`, 200)
	c.snapshotJob(t, "POST snapshots", `{"name":"Original"}`)
	first := c.current(t)
	c.call(t, "GET snapshots/"+first+"/changes", "", 200, `"inLibrary":true`, `"coverId":"`+file+`"`)
	c.call(t, "GET authors/"+author+"/deletion", "", 200, `"restorable":true`, `"unsaved":0`)
	c.call(t, "PUT files/"+file+"/notes", `{"notes":[{"text":"Important"}]}`, 200)
	c.call(t, "GET authors/"+author+"/deletion", "", 200, `"restorable":false`, `"unsaved":1`)
	c.snapshotJob(t, "DELETE authors/"+author+"?snapshot=true", "")
	saved := c.current(t)
	c.call(t, "GET authors/"+author, "", 404)
	if diff := c.call(t, "GET snapshots/"+first+"/changes", "", 200, post.ID); strings.Contains(diff, "inLibrary") || strings.Contains(diff, "coverId") {
		t.Fatal("removed post is still navigable", diff)
	}
	c.dbs.active.library.Wait()
	preview := "/api/snapshots/" + saved + "/previews/" + file
	res := c.fetch(t, preview, "", 200)
	cfg, _, err := image.DecodeConfig(res.Body)
	if err != nil || max(cfg.Width, cfg.Height) > 400 || min(cfg.Width, cfg.Height) < 1 {
		t.Fatalf("invalid snapshot preview %v %v", cfg, err)
	}
	c.fetch(t, preview+"bad", "", 404)
	c.snapshotJob(t, "POST snapshots/"+saved+"/load", "{}")
	c.call(t, "GET authors/"+author, "", 200, `"postCount":1`)
	c.call(t, "GET views/author:"+author, "", 200, `"columns":3`)
	c.call(t, "GET platforms/"+platform+"/deletion", "", 200, `"restorable":true`)
	if got := c.fetch(t, "/api/files/"+file+"/download", "", 200).Body.String(); got != pic {
		t.Fatal("original mismatch")
	}
	if git, err := exec.LookPath("git"); err == nil {
		history := filepath.Join(c.dbs.active.dir.Path, "history")
		clone := filepath.Join(t.TempDir(), "copy")
		for _, args := range [][]string{{"-C", history, "fsck", "--strict", "--full"}, {"clone", "--no-local", history, clone}} {
			if out, err := exec.CommandContext(t.Context(), git, args...).CombinedOutput(); err != nil {
				t.Fatalf("git: %v %s", err, out)
			}
		}
		tree, err := exec.CommandContext(t.Context(), git, "-C", history, "ls-tree", "-r", "--name-only", "HEAD").Output()
		if err != nil || len(strings.Fields(string(tree))) != 2 || !strings.Contains(string(tree), "snapshot.db") || !strings.Contains(string(tree), file) {
			t.Fatalf("unexpected tree %s: %v", tree, err)
		}
		blob, err := exec.CommandContext(t.Context(), git, "-C", history, "rev-parse", "HEAD:snapshot.db").Output()
		if err != nil {
			t.Fatal(err)
		}
		hash := strings.TrimSpace(string(blob))
		if _, err := os.Stat(filepath.Join(history, "objects", hash[:2], hash[2:])); !os.IsNotExist(err) {
			t.Fatal("database stored loose", err)
		}
		db, err := sql.Open("sqlite3", filepath.Join(clone, "snapshot.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		var version, title string
		if err := db.QueryRow("SELECT version,title FROM snapshot_meta,posts WHERE id=?", post.ID).Scan(&version, &title); err != nil || title != "Archived" || version != postpock.Version() {
			t.Fatal(version, title, err)
		}
	}
	exported := c.snapshotJob(t, "POST snapshots/export", fmt.Sprintf(`{"path":%q,"ids":[%q]}`, dir, saved))
	path := fmt.Sprintf(`{"path":%q}`, exported.Path)
	c.call(t, "POST snapshots/inspect", path, 200, `"exists":true`)
	next := client(t)
	next.call(t, "POST snapshots/inspect", path, 200, `"exists":false`, saved)
	next.snapshotJob(t, "POST snapshots/import", path)
	if line := next.timeline(t); len(line.Snapshots) != 1 || line.CurrentID != nil || line.Snapshots[0].Source != "imported" {
		t.Fatal(line)
	}
	next.call(t, "GET authors/"+author, "", 404)
	next.fetch(t, preview, "", 200)
	var detail snapshots.Changes
	if err := json.Unmarshal([]byte(next.call(t, "GET snapshots/"+saved+"/changes", "", 200)), &detail); err != nil || detail.Counts != next.timeline(t).Snapshots[0].Changes.Counts {
		t.Fatalf("inconsistent shallow history: %+v %v", detail, err)
	}
	next.snapshotJob(t, "POST snapshots/"+saved+"/load", "{}")
	next.call(t, "GET views/author:"+author, "", 200, `"columns":3`)
	if words := next.stream(t, "media/search", `{"text":"Important"}`)["words"]; !strings.Contains(words, file) {
		t.Fatal(words)
	}
	if got := next.fetch(t, "/api/files/"+file+"/download", "", 200).Body.String(); got != pic {
		t.Fatal("import mismatch")
	}
	next.call(t, "DELETE snapshots/"+saved+"?confirm=true", "", 200, `"cleared":true`)
	if next.timeline(t).Bytes != 0 {
		t.Fatal("preview left a repository file open")
	}
	c.call(t, "DELETE snapshots/"+saved, "", 200)
	c.fetch(t, preview, "", 404)
	c.snapshotJob(t, "POST snapshots/import", path)
	if len(c.timeline(t).Snapshots) != 2 || c.current(t) != first {
		t.Fatal("import should unhide without loading")
	}
	original := c.dbs.active.dir.Path
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, filepath.Join(c.ProgramDir, "other")), 200)
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, original), 200)
	if c.current(t) != first {
		t.Fatal("reopening changed the baseline after import")
	}
	c.call(t, "PATCH platforms/"+platform, `{"name":"Updated"}`, 200)
	c.snapshotJob(t, "DELETE platforms/"+platform+"?snapshot=true", "")
	c.call(t, "GET authors/"+author, "", 404)
	c.snapshotJob(t, "POST snapshots/"+c.current(t)+"/load", "{}")
	c.call(t, "GET platforms", "", 200, "Updated")
	c.call(t, "GET authors/"+author, "", 200, "Archive")
}

func TestSnapshotCorruptionDoesNotDelete(t *testing.T) {
	c := client(t)
	a := field(t, c.call(t, "POST authors", `{"name":"Author","platformId":"x"}`, 200), "id")
	upload := c.upload(t, "missing.bin", "preserve this", "attachment")
	post := decodePost(t, c.saved(t, "POST authors/"+a+"/posts", fmt.Sprintf(`{"title":"Preserve","body":[{"type":"file","fileId":%q}]}`, upload)))
	dir := c.dbs.active.dir
	filename, err := post.Files[0].Path(a, post.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := dir.Root.Remove(filename); err != nil {
		t.Fatal(err)
	}
	failure := field(t, c.call(t, "DELETE authors/"+a+"?snapshot=true", "", 202), "taskId")
	waitTask(t, c, failure, tasks.Failed)
	c.call(t, "GET authors/"+a, "", 200, "Author")
	if err := dir.Root.WriteFile(filename, []byte("preserve this"), 0600); err != nil {
		t.Fatal(err)
	}
	c.snapshotJob(t, "POST snapshots", `{"name":"test"}`)
	id := c.current(t)
	var hash string
	err = c.dbs.active.db.Read(t.Context(), func(tx *sql.Tx) error { return tx.QueryRow("SELECT object_hash FROM snapshot_objects").Scan(&hash) })
	if err != nil {
		t.Fatal(err)
	}
	if err := dir.Root.Remove("history/objects/" + hash[:2] + "/" + hash[2:]); err != nil {
		t.Fatal(err)
	}
	c.call(t, "PATCH authors/"+a, `{"name":"Unchanged"}`, 200)
	result := waitTask(t, c, field(t, c.call(t, "POST snapshots/"+id+"/load", "{}", 202), "taskId"), tasks.Failed)
	if result.Error != "checksum" {
		t.Fatal(result)
	}
	c.call(t, "GET authors/"+a, "", 200, "Unchanged")
}

func TestSnapshotLoaderProcess(t *testing.T) {
	if os.Getenv("POSTPOCK_TEST_LOAD_EXIT") != "1" {
		return
	}
	base, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	c := openClient(t, base, filepath.Join(base, "data"))
	author := field(t, c.call(t, "POST authors", `{"name":"Crash recovery","platformId":"fanbox"}`, 200), "id")
	for i := 0; i < 2; i++ {
		u := c.upload(t, "recover.bin", "data-"+fmt.Sprint(i), "attachment")
		c.saved(t, "POST authors/"+author+"/posts", fmt.Sprintf(`{"title":"Recover","body":[{"type":"file","fileId":%q}]}`, u))
	}
	c.snapshotJob(t, "DELETE authors/"+author+"?snapshot=true", "")
	id := c.current(t)
	c.Events.OnChange(func(e events.Change) {
		if e.Topic != events.Tasks {
			return
		}
		for _, v := range c.Tasks.List() {
			if v.Type == "snapshot-load" && v.Stage == "loading" && v.Done == 1 {
				os.Exit(73)
			}
		}
	})
	c.snapshotJob(t, "POST snapshots/"+id+"/load", "{}")
	t.Fatal("did not reach crash point")
}

func TestSnapshotRestartsInterruptedLoad(t *testing.T) {
	base := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSnapshotLoaderProcess$")
	cmd.Dir = base
	cmd.Env = append(os.Environ(), "POSTPOCK_TEST_LOAD_EXIT=1")
	if out, err := cmd.CombinedOutput(); err == nil || cmd.ProcessState.ExitCode() != 73 {
		t.Fatalf("test process: %v %s", err, out)
	}
	c := openClient(t, base, filepath.Join(base, "data"))
	if c.dbs.problem != nil {
		t.Fatal(c.dbs.problem)
	}
	c.call(t, "GET authors", "", 200, "Crash recovery", `"postCount":2`, `"fileCount":2`)
	if line := c.timeline(t); line.CurrentID == nil || len(line.Working.Content) != 0 {
		t.Fatal(line)
	}
	var pending int
	if err := c.dbs.active.db.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRow("SELECT count(*) FROM app_state WHERE key='snapshotLoading'").Scan(&pending)
	}); err != nil || pending != 0 {
		t.Fatal(pending, err)
	}
}

func TestSnapshotRequests(t *testing.T) {
	c := client(t)
	for _, body := range []string{`{}`, `{"name":" "}`, `{"extra":1}`, `{"name":"test","authorIds":["bad"]}`} {
		c.call(t, "POST snapshots", body, 400)
	}
	c.call(t, "POST snapshots/export", `{"ids":[]}`, 400)
	c.call(t, "GET snapshots/missing/changes", "", 404)
	c.call(t, "POST snapshots/missing/load", "{}", 404)
	c.call(t, "DELETE snapshots/missing", "", 404)
	c.call(t, "DELETE snapshots/missing?confirm=bad", "", 400)
	c.call(t, "POST snapshots/inspect", `{"path":"invalid"}`, 400)
	if _, err := c.Access.Setup("", "protected", false, false); err != nil {
		t.Fatal(err)
	}
	c.fetch(t, "/api/snapshots/test/previews/file", "", 401)
	for _, route := range []string{"GET snapshots", "GET snapshots/working/changes", "POST snapshots", "POST snapshots/x/load", "DELETE snapshots/x", "POST snapshots/x/restore", "POST snapshots/inspect", "POST snapshots/export", "POST snapshots/import"} {
		body := ""
		if strings.HasPrefix(route, "POST") {
			body = "{}"
		}
		c.call(t, route, body, 401, `"code":"unauthorized"`)
	}
}

func TestSnapshotRetriesConcurrentEditAndCancels(t *testing.T) {
	c := client(t)
	a := field(t, c.call(t, "POST authors", `{"name":"Author","platformId":"fanbox"}`, 200), "id")
	u := c.upload(t, "data.bin", strings.Repeat("snapshot", 100000), "attachment")
	post := decodePost(t, c.saved(t, "POST authors/"+a+"/posts", fmt.Sprintf(`{"title":"Before","body":[{"type":"file","fileId":%q}]}`, u)))
	var paused atomic.Bool
	start, resume := make(chan struct{}), make(chan struct{})
	c.Events.OnChange(func(e events.Change) {
		if e.Topic != events.Tasks || !e.Progress || paused.Load() {
			return
		}
		for _, v := range c.Tasks.List() {
			if v.Stage == "writing" && v.Done > 0 && v.State == tasks.Active && paused.CompareAndSwap(false, true) {
				close(start)
				<-resume
			}
		}
	})
	id := field(t, c.call(t, "POST snapshots", `{"name":"Concurrent"}`, 202), "taskId")
	func() {
		defer close(resume)
		select {
		case <-start:
		case <-time.After(5 * time.Second):
			t.Fatal("worker did not stream an original")
		}
		c.call(t, "PATCH posts/"+post.ID, `{"revision":1,"title":"During"}`, 200)
	}()
	waitTask(t, c, id, tasks.Done)
	if line := c.timeline(t); len(line.Working.Content) != 0 || len(line.Snapshots) != 1 {
		t.Fatal(line)
	}
	c.call(t, "PATCH posts/"+post.ID, `{"revision":2,"title":"After"}`, 200)
	release, err := c.dbs.gate.Enter(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer release()
		id := field(t, c.call(t, "DELETE authors/"+a+"?snapshot=true", "", 202), "taskId")
		if err := c.Tasks.Cancel(id); err != nil {
			t.Fatal(err)
		}
		waitTask(t, c, id, tasks.Canceled)
	}()
	c.call(t, "GET posts/"+post.ID, "", 200, "After")
	if len(c.timeline(t).Snapshots) != 1 {
		t.Fatal("canceled snapshot was published")
	}
	waiting := make(chan struct{})
	_, err = c.dbs.active.tasks.Submit(tasks.Job{Type: "index", Run: func(ctx context.Context, t *tasks.Task) (tasks.Result, error) {
		<-ctx.Done()
		close(waiting)
		return nil, ctx.Err()
	}})
	if err != nil {
		t.Fatal(err)
	}
	generation := c.dbs.gate.Generation()
	c.snapshotJob(t, "POST snapshots/"+c.current(t)+"/load", "{}")
	select {
	case <-waiting:
	default:
		t.Fatal("library task still active after load")
	}
	if c.dbs.gate.Generation() != generation+1 {
		t.Fatal("load did not invalidate prior generation")
	}
	c.call(t, "GET posts/"+post.ID, "", 200, "During")
}

func TestSnapshotHandledFailureDoesNotReplay(t *testing.T) {
	c := client(t)
	a := field(t, c.call(t, "POST authors", `{"name":"Archived","platformId":"x"}`, 200), "id")
	u := c.upload(t, "file.bin", "restore", "attachment")
	p := decodePost(t, c.saved(t, "POST authors/"+a+"/posts", fmt.Sprintf(`{"title":"Preserve","body":[{"type":"file","fileId":%q}]}`, u)))
	c.snapshotJob(t, "DELETE authors/"+a+"?snapshot=true", "")
	c.dbs.active.library.Wait()
	root := c.dbs.active.dir.Root
	filename, err := p.Files[0].Path(a, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := root.MkdirAll(filename, 0700); err != nil {
		t.Fatal(err)
	}
	id := field(t, c.call(t, "POST snapshots/"+c.current(t)+"/load", "{}", 202), "taskId")
	waitTask(t, c, id, tasks.Failed)
	if err := root.Remove(filename); err != nil {
		t.Fatal(err)
	}
	live := field(t, c.call(t, "POST authors", `{"name":"After failed load","platformId":"x"}`, 200), "id")
	original := c.dbs.active.dir.Path
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, filepath.Join(c.ProgramDir, "other")), 200)
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, original), 200)
	c.call(t, "GET authors/"+live, "", 200, "After failed load")
	c.call(t, "GET authors/"+a, "", 404)
}

func TestBrokenSnapshotDoesNotBlockLibrary(t *testing.T) {
	c := client(t)
	author := field(t, c.call(t, "POST authors", `{"name":"Current author","platformId":"x"}`, 200), "id")
	post := field(t, c.saved(t, "POST authors/"+author+"/posts", `{"title":"Archived"}`), "id")
	c.snapshotJob(t, "POST snapshots", `{"name":"Saved"}`)
	id := c.current(t)
	c.call(t, "PATCH posts/"+post, `{"revision":1,"title":"Live edit"}`, 200)
	home := c.dbs.active.dir.Path
	packs, err := filepath.Glob(filepath.Join(home, "history", "objects", "pack", "*.pack"))
	if err != nil || len(packs) != 1 {
		t.Fatal(packs, err)
	}
	pack := packs[0]
	if err := os.Rename(pack, pack+".away"); err != nil {
		t.Fatal(err)
	}
	named := fmt.Sprintf(`"data":{"snapshot":{"id":%q,"name":"Saved","createdAt":`, id)
	c.call(t, "GET snapshots/"+id+"/changes", "", 422, `"code":"checksum"`, "missing snapshot.db pack", named)
	job := c.call(t, "POST snapshots/"+id+"/load", "{}", 202)
	v := waitTask(t, c, field(t, job, "taskId"), tasks.Failed)
	if v.Error != "checksum" || !strings.Contains(v.Message, "missing snapshot.db pack") {
		t.Fatal(v)
	}
	c.call(t, "GET tasks", "", 200, `"error":"checksum"`, named)
	// Simulate a process exit followed by a missing database pack.
	if err := c.dbs.active.db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO app_state VALUES('snapshotLoading',?)", id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	reopen := func() {
		t.Helper()
		for _, dir := range []string{filepath.Join(c.ProgramDir, "other"), home} {
			c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, dir), 200)
		}
	}
	reopen()
	c.call(t, "GET posts/"+post, "", 200, "Live edit")
	c.call(t, "GET snapshots", "", 422, "missing snapshot.db pack", named)
	c.call(t, "GET stats/overview", "", 200)
	c.call(t, "PATCH posts/"+post, `{"revision":2,"title":"Edit after failure"}`, 200)
	if err := os.Rename(pack+".away", pack); err != nil {
		t.Fatal(err)
	}
	if c.current(t) != id {
		t.Fatal("repair not picked up")
	}
	reopen()
	c.call(t, "GET posts/"+post, "", 200, "Edit after failure")
	if len(c.timeline(t).Working.Content) != 1 {
		t.Fatal("failed restore replayed")
	}
	c.snapshotJob(t, "POST snapshots/"+id+"/load", "{}")
	c.call(t, "GET posts/"+post, "", 200, "Archived")
}

func TestUnusableHistoryDoesNotBlockStartup(t *testing.T) {
	base := t.TempDir()
	path := filepath.Join(base, "data")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	// First initialize the library, then make history unusable while it is closed.
	t.Run("initialize", func(t *testing.T) {
		c := openClient(t, base, path)
		c.call(t, "POST authors", `{"name":"Existing","platformId":"x"}`, 200)
	})
	if err := os.WriteFile(filepath.Join(path, "history"), []byte("unrelated file"), 0600); err != nil {
		t.Fatal(err)
	}
	c := openClient(t, base, path)
	if c.dbs.problem != nil {
		t.Fatal(c.dbs.problem)
	}
	c.call(t, "GET authors", "", 200, "Existing")
	c.call(t, "GET snapshots", "", 422, "snapshot repository")
	c.call(t, "POST authors", `{"name":"New","platformId":"x"}`, 200)
	c.call(t, "GET stats/overview", "", 200)
}
