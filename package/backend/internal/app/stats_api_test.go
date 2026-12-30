package app

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path/filepath"
	"testing"
	"time"

	"postpock/internal/stats"
	"postpock/internal/tasks"
)

func TestStatisticsAPI(t *testing.T) {
	c := client(t)
	overview := func() stats.Overview {
		t.Helper()
		var out stats.Overview
		if err := json.Unmarshal([]byte(c.call(t, "GET stats/overview", "", 200)), &out); err != nil {
			t.Fatal(err)
		}
		if len(out.Days) == 0 || out.FreeBytes == 0 {
			t.Fatal(out)
		}
		var total int64
		err := filepath.Walk(c.dbs.active.dir.Path, func(_ string, info fs.FileInfo, err error) error {
			if err == nil && info.Mode().IsRegular() {
				total += info.Size()
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		d := out.Space
		if d.Posts <= 0 || d.Index <= 0 || d.Total != total || d.Files+d.Index+d.Posts+d.Snapshots+d.Other != total {
			t.Fatalf("space %+v, directory %d", d, total)
		}
		return out
	}
	if o := overview(); len(o.Days) != 1 || o.Days[0].PostCount != 0 || o.Space.Files != 0 || len(o.Snapshots) != 0 {
		t.Fatal(o)
	}
	c.call(t, "GET stats/files", "", 200, `"files":[]`, `"extensions":[]`)
	image := uploadPNG(t)
	avatar := c.upload(t, "profile.png", image, "image")
	author := field(t, c.call(t, "POST authors", fmt.Sprintf(`{"platformId":"x","name":"Tester","avatar":%q}`, avatar), 200), "id")
	upload := c.upload(t, "image.PNG", image, "image")
	item := c.upload(t, "asset.psd", "layers", "attachment")
	now := time.Now()
	stamp := time.Date(now.Year(), now.Month(), now.Day()-2, 0, 7, 0, 0, time.Local)
	day := stamp.Format(time.DateOnly)
	p := decodePost(t, c.saved(t, "POST authors/"+author+"/posts", fmt.Sprintf(
		`{"title":"Stats","archivedAt":%q,"body":[{"type":"image","fileId":%q},{"type":"file","fileId":%q}]}`,
		stamp.UTC().Format(time.RFC3339), upload, item)))
	c.call(t, "POST stats/usage", `{"seconds":121}`, 200)
	c.call(t, "POST stats/usage", `{"seconds":7}`, 200)
	for range 2 {
		c.call(t, "POST posts/"+p.ID+"/views", "", 200)
	}
	o := overview()
	if len(o.Days) < 3 || o.Days[0].Day != day || o.Days[0].FileCount != 2 || o.Days[0].Bytes != int64(len(image)+6) ||
		o.Days[0].PostCount != 1 || o.Days[1].PostCount != 0 || o.Space.Files != int64(2*len(image)+6) {
		t.Fatal(o)
	}
	var views, seconds int64
	for _, d := range o.Days {
		views += d.Views
		seconds += d.Seconds
	}
	if views != 1 || seconds != 127 {
		t.Fatal(o.Days)
	}
	c.call(t, "GET stats/days/"+day+"?pageSize=1", "", 200, `"total":1`, p.ID, author, `"fileCount":2`, fmt.Sprintf(`"bytes":%d`, len(image)+6), fmt.Sprintf(`"coverId":%q`, p.Files[0].ID))
	c.call(t, "GET stats/days/"+day+"?page=2&pageSize=1", "", 200, `"total":1`, `"posts":[]`)
	c.call(t, "GET stats/space", "", 200, `"childType":"platform"`, `"postCount":1`, `"authorCount":1`)
	c.call(t, "GET stats/space?platformId=x", "", 200, `"childType":"author"`, author, `"project":{"fileCount":1,"bytes":6}`)
	c.call(t, "GET stats/space?authorId="+author, "", 200, `"childType":"post"`, p.ID, fmt.Sprintf(`"auxiliaryBytes":%d`, len(image)))
	c.call(t, "GET stats/space?details=true&platformId=x", "", 200, p.ID, author, `"postTypes":{"image":1}`, fmt.Sprintf(`"coverId":%q`, p.Files[0].ID))
	c.call(t, "GET stats/files?postId="+p.ID, "", 200, `"total":2`, `"kind":"image"`, `"kind":"attachment"`)
	c.call(t, "GET stats/files?postId=removed", "", 200, `"total":0`, `"files":[]`)
	c.call(t, "GET stats/files?authorId="+author+"&type=image&extension=png&size=lt1MiB", "", 200, `"total":1`, p.Files[0].ID, p.ID, `"extension":"PNG"`)
	c.call(t, "GET stats/files?platformId=x&page=2&pageSize=1", "", 200, `"total":2`, p.Files[1].ID, `"type":"project"`)
	undo := field(t, c.call(t, "POST posts/delete", fmt.Sprintf(`{"ids":[%q]}`, p.ID), 200), "token")
	if deleted := overview(); deleted.Space.Files != int64(len(image)) || deleted.Space.Other < o.Days[0].Bytes {
		t.Fatal(deleted)
	}
	c.call(t, "GET stats/days/"+day, "", 200, `"total":0`, `"posts":[]`)
	c.call(t, "POST posts/restore", fmt.Sprintf(`{"token":%q}`, undo), 200)
	if restored := overview(); restored.Space.Files != o.Space.Files || restored.Days[0] != o.Days[0] {
		t.Fatal(restored)
	}
	job := c.call(t, "POST snapshots", `{"name":"Statistics"}`, 202)
	waitTask(t, c, field(t, job, "taskId"), tasks.Done)
	if saved := overview(); len(saved.Snapshots) != 1 || saved.Snapshots[0].Name != "Statistics" ||
		saved.Space.Snapshots <= 0 || saved.Space.Files != o.Space.Files {
		t.Fatal(saved)
	}
}

func TestStatisticsInputAndPermissions(t *testing.T) {
	c := client(t)
	c.call(t, "GET stats/space?platformId=missing", "", 404)
	c.call(t, "GET stats/files?authorId=missing", "", 404)
	for _, raw := range []string{`{}`, `{"seconds":0}`, `{"seconds":-5}`, `{"seconds":1.1}`, `{"seconds":3,"views":1}`} {
		c.call(t, "POST stats/usage", raw, 400, `"code":"invalid"`)
	}
	for _, path := range []string{"overview?unexpected=1", "days/2025-02-29", "days/2025-01-01?pageSize=201", "days/2025-01-01?page=0",
		"space?platformId=x&authorId=a", "space?details=bad", "files?postId=p&authorId=a", "files?type=cover", "files?extension=..", "files?size=1", "files?page=-1", "files?pageSize=0"} {
		c.call(t, "GET stats/"+path, "", 400, `"code":"invalid"`)
	}
	if _, err := c.Access.Setup("", "protected", false, false); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"overview", "days/2025-01-01", "space", "files"} {
		c.call(t, "GET stats/"+path, "", 401, `"code":"unauthorized"`)
	}
	c.call(t, "POST stats/usage", `{"seconds":1}`, 401, `"code":"unauthorized"`)
}

func TestStatisticsMembershipAndActivity(t *testing.T) {
	c := client(t)
	first, second := c.dbs.active.dir.Path, filepath.Join(c.ProgramDir, "archive")
	a := field(t, c.call(t, "GET database", "", 200), "primaryId")
	c.call(t, "PUT database", databasePath(second), 200)
	b := field(t, c.call(t, "GET database", "", 200), "primaryId")
	author := field(t, c.call(t, "POST authors", `{"platformId":"x","name":"Writer"}`, 200), "id")
	post := decodePost(t, c.saved(t, "POST authors/"+author+"/posts", `{"title":"Archive","body":[]}`))
	c.call(t, "POST stats/usage", `{"seconds":5}`, 200)
	c.call(t, "PUT database", databasePath(first), 200)
	c.call(t, "POST database/mount", databasePath(second), 200)
	c.call(t, "POST stats/usage", `{"seconds":7}`, 200)
	c.call(t, "POST posts/"+post.ID+"/views", "", 200)
	check := func(filter string, wantSeconds, wantViews int64, wantPosts int) {
		t.Helper()
		var totals stats.Overview
		if err := json.Unmarshal([]byte(c.call(t, "GET stats/overview"+filter, "", 200)), &totals); err != nil {
			t.Fatal(err)
		}
		var seconds, views int64
		var posts int
		for _, day := range totals.Days {
			seconds += day.Seconds
			views += day.Views
			posts += day.PostCount
		}
		if seconds != wantSeconds || views != wantViews || posts != wantPosts {
			t.Fatalf("overview %q: %+v", filter, totals.Days)
		}
	}
	check("", 12, 1, 1)
	check("?databaseId="+a, 7, 0, 0)
	check("?databaseId="+b, 5, 1, 1)
	c.call(t, "GET stats/space?platformId=x&details=true", "", 200, author, post.ID, b)
	c.call(t, "DELETE database/mount/"+b, "", 200)
	check("", 7, 0, 0)
	c.call(t, "GET stats/space?authorId="+author, "", 404)
}
