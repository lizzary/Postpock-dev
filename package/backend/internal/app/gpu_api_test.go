package app

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"postpock/internal/gpu"
	"postpock/internal/tasks"
	"postpock/internal/tui"
)

func TestGPUAPI(t *testing.T) {
	c := client(t)
	c.call(t, "GET gpu", "", 200, `"status":"pending"`, `"installed":false`)
	c.call(t, "POST gpu/runtime", "", 409, "gpuUnavailable")
	c.call(t, "PUT gpu/use", `{"enabled":true}`, 409, "gpuUnavailable")
	c.call(t, "PUT gpu/use", `{"enabled":true,"devices":[]}`, 409, "gpuUnavailable")
	c.call(t, "PUT gpu/use", `{"devices":[]}`, 400)
	c.call(t, "PUT gpu/use", `{"enabled":false}`, 200, `"enabled":false`)
	c.call(t, "POST gpu/check", `{"unused":1}`, 400)
	id := field(t, c.call(t, "POST gpu/check", "", 202), "taskId")
	waitTask(t, c, id, tasks.Done)
	var status gpu.State
	if err := json.Unmarshal([]byte(c.call(t, "GET gpu", "", 200)), &status); err != nil {
		t.Fatal(err)
	}
	for _, s := range []gpu.Step{status.Driver, status.CUDA, status.CuDNN, status.Runtime} {
		if s.Status == "failed" && s.Reason != "" && s.Required != "" {
			break
		}
		if s.Status != "passed" || s.Version == "" {
			t.Fatalf("bad GPU step %+v", s)
		}
	}
	if status.Runtime.Status == "passed" || status.Enabled {
		t.Fatal("uninstalled GPU available", status)
	}
	id = field(t, c.call(t, "DELETE gpu/runtime", "", 202), "taskId")
	waitTask(t, c, id, tasks.Done)
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, filepath.Join(c.ProgramDir, "new")), 200)
	c.call(t, "GET gpu", "", 200, `"enabled":false`)
	if _, err := c.Access.Setup("", "test-password", false, false); err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"GET gpu", "POST gpu/check", "POST gpu/runtime", "DELETE gpu/runtime", "PUT gpu/use", "GET favorites", "PATCH favorites", "POST favorites/search", "PUT favorites/order", "POST favorites/items"} {
		c.call(t, route, "", 401)
	}
}

func TestTerminalStatus(t *testing.T) {
	c := client(t)
	c.call(t, "POST authors", `{"name":"Alice","platformId":"x"}`, 200)
	a := &App{api: c.API, access: c.Access, service: tui.Service{Phase: tui.Running, URL: testOrigin}}
	a.refreshLibrary(t.Context(), c.dbs)
	s := a.Snapshot()
	if s.Library.Authors != 1 || len(s.Platforms) != 2 || s.Access.MCPURL != "" {
		t.Fatal(s)
	}
	s.Platforms[0].Name = "mutated"
	c.call(t, "PUT access/mcp", `{"enabled":true}`, 200)
	s = a.Snapshot()
	if s.Platforms[0].Name == "mutated" || s.Access.MCPURL != testOrigin+"/mcp" {
		t.Fatal(s)
	}
	when := time.Now().Add(2 * time.Minute)
	if x := terminalTask(tasks.View{ResumeAt: &when}); !x.Resume.Equal(when) {
		t.Fatal(x)
	}
}
