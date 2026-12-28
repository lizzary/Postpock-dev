package app

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"postpock/internal/events"
	"postpock/internal/tasks"
)

// Terminate a real process at both sides of the SQLite commit. No cleanup
// handlers, task cancellation or orderly connection shutdown may intervene.
func TestCrashWriter(t *testing.T) {
	mode := os.Getenv("POSTPOCK_TEST_CRASH_POINT")
	if mode == "" {
		return
	}
	base, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	c := openClient(t, base, filepath.Join(base, "data"))
	author := field(t, c.call(t, "POST authors", `{"platformId":"x","name":"Example"}`, 200), "id")
	id := c.upload(t, "one.bin", "original", "attachment")
	create := func() string {
		return field(t, c.call(t, "POST authors/"+author+"/posts", fmt.Sprintf(`{"title":"Durable","body":[{"type":"file","fileId":%q}]}`, id), 202), "postId")
	}
	switch mode {
	case "installed":
		// Hold the single SQLite writer. The task can rename the file but
		// cannot make any part of its article visible in the database.
		err = c.dbs.active.db.Write(t.Context(), func(tx *sql.Tx) error {
			post := create()
			for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
				entries, _ := os.ReadDir(filepath.Join(base, "data", "media", author, post))
				if len(entries) == 1 {
					os.Exit(72)
				}
				time.Sleep(5 * time.Millisecond)
			}
			return fmt.Errorf("original not installed")
		})
		t.Fatal(err)
	case "committed":
		c.Events.OnChange(func(e events.Change) {
			if e.Topic == events.Library && len(e.PostIDs) == 1 {
				os.Exit(72)
			}
		})
		create()
		time.Sleep(10 * time.Second)
		t.Fatal("no commit notification")
	default:
		t.Fatal("unexpected crash point")
	}
}

func TestResumeAfterProcessExit(t *testing.T) {
	for _, point := range []string{"installed", "committed"} {
		t.Run(point, func(t *testing.T) {
			base := t.TempDir()
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCrashWriter$")
			cmd.Dir = base
			cmd.Env = append(os.Environ(), "POSTPOCK_TEST_CRASH_POINT="+point)
			out, err := cmd.CombinedOutput()
			if err == nil || cmd.ProcessState.ExitCode() != 72 {
				t.Fatalf("crash point not reached: %v %s", err, out)
			}
			path := filepath.Join(base, "data")
			entries, err := os.ReadDir(filepath.Join(path, "temp", "uploads"))
			if err != nil || len(entries) != 1 {
				t.Fatalf("missing submission: %v %v", entries, err)
			}
			data, err := os.ReadFile(filepath.Join(path, "temp", "uploads", entries[0].Name(), "submission.json"))
			if err != nil {
				t.Fatal(err)
			}
			post := field(t, string(data), "postId")
			for i := 1; i <= 2; i++ {
				t.Run(fmt.Sprintf("open-%d", i), func(t *testing.T) {
					c := openClient(t, base, path)
					for _, v := range c.Tasks.List() {
						if i > 1 || point == "committed" {
							t.Fatalf("replayed committed task: %+v", v)
						}
						waitTask(t, c, v.ID, tasks.Done)
					}
					c.call(t, "GET home", "", 200, `"postCount":1`, `"fileCount":1`)
					p := decodePost(t, c.call(t, "GET posts/"+post, "", 200, "Durable", `"revision":1`))
					if len(p.Files) != 1 || c.fetch(t, "/media/"+p.Files[0].ID, "", 200).Body.String() != "original" {
						t.Fatal("lost or duplicated original")
					}
					checkUploadFiles(t, path, 0)
					if ids, err := c.dbs.active.library.Receipts(ctx); err != nil || len(ids) != 0 {
						t.Fatal("leftover receipts", ids, err)
					}
				})
			}
		})
	}
}

func waitTask(t *testing.T, c *libraryClient, id, state string) tasks.View {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); {
		for _, v := range c.Tasks.List() {
			if v.ID != id || v.Finished == nil {
				continue
			}
			if v.State != state {
				t.Fatalf("expected %s, got %+v", state, v)
			}
			return v
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("task timeout %s", id)
	return tasks.View{}
}

func TestIngestDoesNotOverwriteConcurrentEdit(t *testing.T) {
	c := client(t)
	author := field(t, c.call(t, "POST authors", `{"platformId":"x","name":"A"}`, 200), "id")
	post := field(t, c.saved(t, "POST authors/"+author+"/posts", `{"title":"Before"}`), "id")
	upload := c.upload(t, "x.txt", "Never replace newer text", "attachment")
	cover := c.upload(t, "cover.png", uploadPNG(t), "image")
	release, err := c.Tasks.Document(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	job := c.call(t, "PATCH posts/"+post, fmt.Sprintf(`{"revision":1,"title":"Older","coverId":%q,"body":[{"type":"file","fileId":%q}]}`, cover, upload), 202)
	c.call(t, "PATCH posts/"+post, `{"revision":1,"title":"Latest"}`, 200)
	release()
	v := waitTask(t, c, field(t, job, "taskId"), tasks.Failed)
	if v.Error != "conflict" {
		t.Fatalf("expected conflict: %+v", v)
	}
	c.call(t, "GET posts/"+post, "", 200, `"revision":2`, `"files":[]`, "Latest")
	c.fetch(t, "/api/uploads/"+cover+"/preview", "", 200)
	c.call(t, "DELETE uploads/"+cover, "", 404)
	c.call(t, "PATCH posts/"+post, fmt.Sprintf(`{"revision":2,"coverId":%q}`, cover), 400)
	entries, err := os.ReadDir(filepath.Join(c.dbs.active.dir.Path, "media", author, post))
	if err != nil || len(entries) > 0 {
		t.Fatal("installed conflicting file", entries, err)
	}
}

func TestTargetDeletedDuringIngest(t *testing.T) {
	c := client(t)
	author := field(t, c.call(t, "POST authors", `{"platformId":"x","name":"A"}`, 200), "id")
	upload := c.upload(t, "file.txt", "Transient", "attachment")
	release, err := c.Tasks.Document(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	job := c.call(t, "POST authors/"+author+"/posts", fmt.Sprintf(`{"title":"Pending","body":[{"type":"file","fileId":%q}]}`, upload), 202)
	c.call(t, "DELETE authors/"+author, "", 200)
	c.dbs.active.library.Wait()
	release()
	v := waitTask(t, c, field(t, job, "taskId"), tasks.Failed)
	if v.Error != "notFound" {
		t.Fatal(v)
	}
	checkUploadFiles(t, c.dbs.active.dir.Path, 0)
	c.call(t, "GET home", "", 200, `"postCount":0`, `"fileCount":0`)
}
