package app

import (
	"fmt"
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
		if got := field(t, response, "modelDir"); !strings.EqualFold(got, want) {
			t.Fatalf("modelDir = %q, want %q", got, want)
		}
	}
	if !t.Run("switch", func(t *testing.T) {
		c := openClient(t, base, data)
		checkDir(t, c.call(t, "GET info", "", 200), original)
		c.call(t, "GET models", "", 200, `"state":"incomplete"`)
		body := fmt.Sprintf(`{"path":%q}`, shared)
		checkDir(t, c.call(t, "PUT models/directory", body, 200), shared)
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
			fmt.Sprintf(`{"path":%q}`, oldFile), fmt.Sprintf(`{"path":%q}`, data),
			fmt.Sprintf(`{"path":%q}`, filepath.Join(data, "temp", "model")),
		} {
			c.call(t, "PUT models/directory", body, 400, `"code":"invalid"`)
		}
		c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, filepath.Join(base, "second")), 200)
		checkDir(t, c.call(t, "GET info", "", 200), shared)
	}) {
		return
	}

	restarted := openClient(t, base, data)
	checkDir(t, restarted.call(t, "GET info", "", 200), shared)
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
