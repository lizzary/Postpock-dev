package app

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModelDirectoryAPI(t *testing.T) {
	base := t.TempDir()
	data, original := filepath.Join(base, "data"), filepath.Join(base, "model")
	shared := filepath.Join(t.TempDir(), "共享 权重")
	partial := filepath.Join(original, "qwen3_06b_int8.partial")
	if err := os.MkdirAll(partial, 0700); err != nil {
		t.Fatal(err)
	}
	oldFile := filepath.Join(partial, "tokenizer.json")
	if err := os.WriteFile(oldFile, []byte("unfinished"), 0600); err != nil {
		t.Fatal(err)
	}
	checkDir := func(t *testing.T, response, want string) {
		t.Helper()
		if got := field(t, response, "directory"); !strings.EqualFold(got, want) {
			t.Fatalf("directory = %q, want %q", got, want)
		}
	}
	if !t.Run("switch", func(t *testing.T) {
		c := openClient(t, base, data)
		checkDir(t, c.call(t, "GET models", "", 200, `"state":"incomplete"`, `"freeBytes":`), original)
		body := fmt.Sprintf(`{"path":%q}`, shared)
		checkDir(t, c.call(t, "PUT models/directory", body, 200, `"id":"fgclip2_base"`), shared)
		if got := field(t, c.call(t, "GET info", "", 200), "modelDir"); !strings.EqualFold(got, shared) {
			t.Fatalf("modelDir = %q", got)
		}
		if fi, err := os.Stat(shared); err != nil || !fi.IsDir() {
			t.Fatalf("shared directory not created: %v", err)
		}
		if strings.Contains(c.call(t, "GET models", "", 200), `"state":"incomplete"`) {
			t.Fatal("catalog still lists the previous directory's partial download")
		}
		if b, err := os.ReadFile(oldFile); err != nil || string(b) != "unfinished" {
			t.Fatalf("previous download changed: %q, %v", b, err)
		}
		for _, body := range []string{
			`{}`, `{"path":" "}`, `{"path":"relative"}`, `{"path":"//server/share"}`,
			fmt.Sprintf(`{"path":%q}`, oldFile),
		} {
			c.call(t, "PUT models/directory", body, 400, `"code":"invalid"`)
		}
		for _, dir := range []string{data, filepath.Join(data, "temp", "model")} {
			c.call(t, "PUT models/directory", fmt.Sprintf(`{"path":%q}`, dir), 400, `"reason":"nested"`)
		}
		// An unfinished download does not make a folder one with models.
		list := "GET host/folders?path=" + url.QueryEscape(base) + "&models="
		if got := c.call(t, list+"true", "", 200, `"name":"model"`); strings.Contains(got, `"models":`) {
			t.Fatal(got)
		}
		c.call(t, list+"some", "", 400, `"models"`)
		c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, filepath.Join(base, "second")), 200)
		checkDir(t, c.call(t, "GET models", "", 200), shared)
	}) {
		return
	}

	restarted := openClient(t, base, data)
	checkDir(t, restarted.call(t, "GET models", "", 200), shared)
	// Foreign files under a model ID are never cleared away for a download.
	foreign := filepath.Join(shared, "qwen3_06b")
	if err := os.Mkdir(foreign, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(foreign, "notes.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	restarted.call(t, "POST models/qwen3_06b/download", `{"reset":true}`, 409, `"code":"conflict"`, `"reason":"modelFiles"`)
	// A file in place of the directory stands for a drive that is gone.
	if err := os.RemoveAll(shared); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shared, nil, 0600); err != nil {
		t.Fatal(err)
	}
	restarted.call(t, "POST models/qwen3_06b/download", "{}", 400, `"code":"invalid"`, `"reason":`)
	if _, err := restarted.Access.Setup("", "test-password", false, false); err != nil {
		t.Fatal(err)
	}
	restarted.call(t, "PUT models/directory", fmt.Sprintf(`{"path":%q}`, original), 401)
}

func TestModelDirectorySaveFailure(t *testing.T) {
	c := client(t)
	before := c.Models.Directory()
	cfg := filepath.Join(c.ProgramDir, "config.toml")
	// A directory at the destination makes the atomic replacement fail.
	if err := os.Rename(cfg, cfg+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(cfg, 0700); err != nil {
		t.Fatal(err)
	}
	c.call(t, "PUT models/directory", fmt.Sprintf(`{"path":%q}`, t.TempDir()), 500, `"code":"internal"`)
	if c.Models.Directory() != before || c.dbs.config.Snapshot().Models.Directory != "model" {
		t.Fatal("failed save changed the active directory or config")
	}
}
