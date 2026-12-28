package app

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"postpock/internal/host"
	"postpock/internal/snapshots"
	"postpock/internal/tasks"
)

// This writes a real original and its uncompressed Git blob on the test volume.
func TestSnapshotTenGiB(t *testing.T) {
	if os.Getenv("POSTPOCK_TEST_LARGE_SNAPSHOT") != "1" {
		t.Skip("set POSTPOCK_TEST_LARGE_SNAPSHOT=1 to snapshot a 10 GiB original")
	}
	const size = 10 << 30
	c := client(t)
	dir, _, _ := c.dbs.Status()
	free, err := host.FreeSpace(dir)
	if err != nil {
		t.Fatal(err)
	}
	if free < 2*size+2<<30 {
		t.Skip("need 22 GiB free on the test volume")
	}
	author := field(t, c.call(t, "POST authors", `{"name":"Large","platformId":"x"}`, 200), "id")
	stream := io.MultiReader(io.LimitReader(zeroStream{}, size-4), strings.NewReader("tail"))
	upload, err := c.dbs.active.ingest.Upload(t.Context(), "large.bin", stream)
	if err != nil {
		t.Fatal(err)
	}
	path := "POST authors/" + author + "/posts"
	post := field(t, c.saved(t, path, fmt.Sprintf(`{"title":"Large","body":[{"type":"file","fileId":%q}]}`, upload.ID)), "id")
	c.saved(t, path, `{"title":"Unchanged"}`)
	timeline := func() snapshots.Timeline {
		t.Helper()
		var list snapshots.Timeline
		if err := json.Unmarshal([]byte(c.call(t, "GET snapshots", "", 200)), &list); err != nil {
			t.Fatal(err)
		}
		return list
	}
	if before := timeline(); before.EstimatedBytes != size+size/20 || before.CurrentID != nil {
		t.Fatalf("unexpected initial estimate %d", before.EstimatedBytes)
	}
	submit := func(name string) string {
		t.Helper()
		return field(t, c.call(t, "POST snapshots", fmt.Sprintf(`{"name":%q}`, name), 202), "taskId")
	}
	runtime.GC()
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	base, peak := mem.HeapAlloc, mem.HeapAlloc
	started := time.Now()
	id := submit("large")
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
wait:
	for range tick.C {
		runtime.ReadMemStats(&mem)
		peak = max(peak, mem.HeapAlloc)
		if peak-base > 64<<20 || time.Since(started) > 5*time.Minute {
			t.Fatalf("snapshot exceeded budget after %s, Go heap grew by %d bytes", time.Since(started), peak-base)
		}
		for _, v := range c.Tasks.List() {
			if v.ID == id && v.Finished != nil {
				if v.State != tasks.Done {
					t.Fatalf("snapshot failed: %+v", v)
				}
				break wait
			}
		}
	}
	first := timeline()
	if first.CurrentID == nil || len(first.Snapshots) != 1 || first.Bytes < size || first.Bytes > size+8<<20 {
		t.Fatalf("first snapshot: %d bytes, %d entries", first.Bytes, len(first.Snapshots))
	}
	t.Logf("%d bytes in %s, sampled peak Go heap %.2f MiB, increase %.2f MiB", first.Bytes, time.Since(started).Round(time.Millisecond), float64(peak)/(1<<20), float64(peak-base)/(1<<20))
	if v := waitTask(t, c, submit("repeat"), tasks.Failed); v.Error != "nothing" {
		t.Fatalf("empty snapshot: %+v", v)
	}
	if again := timeline(); again.CurrentID == nil || *again.CurrentID != *first.CurrentID || again.Bytes != first.Bytes || len(again.Snapshots) != 1 {
		t.Fatal("empty snapshot changed history")
	}
	c.call(t, "PATCH posts/"+post, `{"revision":1,"title":"Updated"}`, 200)
	waitTask(t, c, submit("updated"), tasks.Done)
	second := timeline()
	delta := second.Bytes - first.Bytes
	if second.CurrentID == nil || *second.CurrentID == *first.CurrentID || len(second.Snapshots) != 2 || delta <= 0 || delta > 1<<20 {
		t.Fatalf("unexpected repository growth after one edit: %d bytes", delta)
	}
	var changes snapshots.Changes
	if err := json.Unmarshal([]byte(c.call(t, "GET snapshots/"+*second.CurrentID+"/changes", "", 200)), &changes); err != nil {
		t.Fatal(err)
	}
	if len(changes.Files) != 0 || len(changes.Content) != 1 || changes.Content[0].ID != post || changes.Content[0].Action != "modified" {
		t.Fatalf("unexpected changes: %+v", changes)
	}
	t.Logf("title edit added %d bytes", delta)
}
