package app

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"postpock/internal/access"
	"postpock/internal/config"
	"postpock/internal/doctext"
	"postpock/internal/events"
	"postpock/internal/gpu"
	"postpock/internal/httpapi"
	"postpock/internal/store"
	"postpock/internal/tasks"
	"postpock/internal/workspace"
)

const testOrigin = "http://127.0.0.1:6180"

func testProgramDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("POSTPOCK_TEST_PROGRAM_DIR")
	if dir == "" {
		t.Skip("set POSTPOCK_TEST_PROGRAM_DIR to a prepared PostPock directory")
	}
	return dir
}

func TestMain(m *testing.M) {
	if gpu.IsWorker() {
		os.Exit(gpu.RunWorker())
	}
	if doctext.IsWorker() {
		os.Exit(doctext.RunWorker())
	}
	os.Exit(m.Run())
}

type libraryClient struct {
	*httpapi.API
	dbs *databases
}

func openClient(t *testing.T, base, path string) *libraryClient {
	t.Helper()
	var bus events.Bus
	cfg, err := config.Open(base)
	if err != nil {
		t.Fatal(err)
	}
	s, err := access.New(cfg, func() { bus.Publish(events.Change{Topic: events.Access}) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	logger := slog.New(slog.DiscardHandler)
	m := &databases{gate: workspace.NewGate(), config: cfg, bus: &bus, log: logger, tasks: tasks.New(cfg.Snapshot().Parallelism(), &bus, logger), programDir: base}
	// A failed initial open still serves recovery endpoints.
	if err := m.start(t.Context(), path); err != nil {
		t.Logf("initial database unavailable: %v", err)
	}
	t.Cleanup(func() {
		if err := m.close(func() {}); err != nil {
			t.Error(err)
		}
	})
	if err := m.listen(6180); err != nil {
		t.Fatal(err)
	}
	api := httpapi.New(httpapi.Options{ProgramDir: base, Port: 6180, Access: s, Events: &bus, Logger: logger, Databases: m, Tasks: m.tasks, Models: m.models})
	return &libraryClient{api, m}
}

func client(t *testing.T) *libraryClient {
	base := t.TempDir()
	c := openClient(t, base, filepath.Join(base, "data"))
	if c.dbs.problem != nil {
		t.Fatal(c.dbs.problem)
	}
	return c
}

func (c *libraryClient) call(t *testing.T, route, body string, want int, fragments ...string) string {
	t.Helper()
	method, path, _ := strings.Cut(route, " ")
	r := httptest.NewRequest(method, testOrigin+"/api/"+path, strings.NewReader(body))
	r.Header.Set("Origin", testOrigin)
	w := httptest.NewRecorder()
	c.ServeHTTP(w, r)
	data := w.Body.String()
	if w.Code != want || !json.Valid(w.Body.Bytes()) {
		t.Fatalf("%s: %d want %d, %.350s", route, w.Code, want, data)
	}
	for _, fragment := range fragments {
		if !strings.Contains(data, fragment) {
			t.Fatalf("%s: missing %q in %.350s", route, fragment, data)
		}
	}
	return data
}

func field(t *testing.T, s, key string) string {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal([]byte(s), &value); err != nil {
		t.Fatal(err)
	}
	result, ok := value[key].(string)
	if !ok || result == "" {
		t.Fatalf("%s missing %q", s, key)
	}
	return result
}

func (c *libraryClient) saved(t *testing.T, route, body string, fragments ...string) string {
	t.Helper()
	job := c.call(t, route, body, 202)
	waitTask(t, c, field(t, job, "taskId"), tasks.Done)
	return c.call(t, "GET posts/"+field(t, job, "postId"), "", 200, fragments...)
}

func TestLibraryAPI(t *testing.T) {
	c := client(t)
	c.call(t, "GET home", "", 200, `"authors":[]`, `"lastPost":null`, `"postCount":0`)
	c.call(t, "GET platforms", "", 200, "Fanbox", "Patreon", "Fantia", `"name":"X"`)
	platform := field(t, c.call(t, "POST platforms", `{"name":"Archive","color":"#AB1234"}`, 200), "id")
	c.call(t, "PATCH platforms/"+platform, `{"name":"Notebook"}`, 200, "Notebook")
	c.call(t, "PUT platforms/order", `{"ids":["`+platform+`","fanbox","x","fantia","patreon"]}`, 200, `[{"id":"`+platform+`"`)
	author := field(t, c.call(t, "POST authors", `{"name":"作者","platformId":"`+platform+`"}`, 200), "id")
	c.call(t, "PATCH authors/"+author, `{"name":"新作者","handle":"writer"}`, 200, `"name":"新作者"`)
	c.call(t, "GET authors", "", 200, platform, author, `"postCount":0`)
	c.call(t, "GET authors/"+author, "", 200, "writer")
	c.call(t, "GET views/author:"+author, "", 200, "null")
	c.call(t, "PUT views/author:"+author, `{"columns":2}`, 200)
	c.call(t, "GET views/author:"+author, "", 200, `"columns":2`)
	c.call(t, "PUT views/home", `{"authorOrder":["`+author+`"]}`, 200)
	path := "authors/" + author + "/posts"
	first := field(t, c.saved(t, "POST "+path, `{"title":"第 10 话","body":[{"type":"paragraph","runs":[{"text":"Hello","italic":true}]}]}`, `"revision":1`), "id")
	second := field(t, c.saved(t, "POST "+path, `{"title":"第 2 话","body":[{"type":"linkCard","link":{"postId":"`+first+`"}}]}`, `"kind":"internal"`), "id")
	c.call(t, "GET "+path+"?sort=title&order=asc&idsOnly=true", "", 200, `"ids":["`+second+`","`+first+`"]`)
	c.call(t, "GET "+path+"?pageSize=1&page=2", "", 200, `"total":2`, first)
	c.call(t, "GET posts/"+first, "", 200, second, "Hello")
	c.call(t, "PATCH posts/"+first, `{"revision":1,"title":"更新"}`, 200, `"revision":2`, `"localModified":false`)
	c.call(t, "PATCH posts/"+first, `{"revision":1,"title":"冲突"}`, 409, `"code":"conflict"`)
	c.call(t, "GET posts/"+second, "", 200, "更新")
	c.call(t, "POST posts/"+first+"/views", "", 200)
	c.call(t, "GET home", "", 200, `"lastPost":{"id":"`+first+`"`, `"authorOrder":["`+author+`"]`)
	c.call(t, "GET posts/random?authorId="+author, "", 200, author)
	c.call(t, "GET posts/covers?limit=3", "", 200, "[]")
	c.call(t, "GET authors/"+author+"/deletion", "", 200, `"postCount":2`)
	c.call(t, "GET platforms/"+platform+"/deletion", "", 200, `"authorCount":1`)
	undo := field(t, c.call(t, "POST posts/delete", `{"ids":["`+first+`","`+second+`"]}`, 200, "expiresAt"), "token")
	c.call(t, "GET posts/"+first, "", 404)
	c.call(t, "POST posts/restore", `{"token":"`+undo+`"}`, 200, first, second)
	c.call(t, "POST posts/restore", `{"token":"`+undo+`"}`, 409)
	c.call(t, "GET posts/"+first, "", 200, "Hello", "更新")
	c.call(t, "DELETE authors/"+author, "", 200)
	c.call(t, "GET home", "", 200, `"authorOrder":[]`, `"postCount":0`)
	c.call(t, "DELETE platforms/"+platform, "", 200)
	c.call(t, "GET platforms/"+platform+"/deletion", "", 404)
}

func TestEndpointValidationAndAccess(t *testing.T) {
	c := client(t)
	routes := map[string]string{
		"GET home?skip=1": "", "POST platforms": `{"Name":"invalid"}`, "PATCH platforms/x": `{"color":"#fff"}`,
		"PUT platforms/order": `{"ids":["x","x"]}`, "GET platforms?secret=1": "",
		"GET authors?secret=1": "", "POST authors": `{"name":"no platform"}`, "PATCH authors/bad": `{"crop":2}`,
		"GET authors/bad": "", "GET authors/bad/deletion": "", "GET platforms/bad/deletion": "",
		"DELETE authors/bad": `{"snapshot":true}`, "DELETE platforms/x": `{"unknown":true}`,
		"GET authors/bad/posts?pageSize=0": "", "POST authors/bad/posts": `{"title":"x","body":[{"type":"paragraph","runs":[{"text":"x","foo":1}]}]}`,
		"GET posts/bad": "", "PATCH posts/bad": `{"title":"no revision"}`,
		"POST posts/delete": `{"ids":[]}`, "POST posts/restore": "{}", "POST posts/bad/views": `{"other":0}`,
		"GET posts/random?authorId=": "", "GET posts/covers?limit=201": "",
		"GET views/invalid": "", "PUT views/home": "[]", "GET settings?limit=2": "",
		"PATCH settings": `{"theme":"dark","theme":"light"}`, "PUT database": `{"path":"relative"}`,
		"GET host/places?unknown=x": "", "GET host/folders?path=x": "", "POST host/folders": `{"name":".."}`,
	}
	for route, body := range routes {
		want := 400
		if route == "GET authors/bad" || route == "GET posts/bad" || strings.HasSuffix(route, "/deletion") {
			want = 404
		}
		c.call(t, route, body, want)
	}
	if _, err := c.Access.Setup("", "protection", false, false); err != nil {
		t.Fatal(err)
	}
	for route, body := range routes {
		c.call(t, route, body, 401, `"code":"unauthorized"`)
	}
}

func TestFoldersAndSwitch(t *testing.T) {
	c := client(t)
	base := c.ProgramDir
	orig := filepath.Join(base, "data")
	next := filepath.Join(base, "第二库 #100%")
	c.call(t, "GET host/places", "", 200, `"drives":[{`, `"folders":[{`)
	c.call(t, "POST host/folders", fmt.Sprintf(`{"parent":%q,"name":"第二库 #100%%"}`, base), 200, "第二库")
	c.call(t, "GET host/folders?path="+url.QueryEscape(base)+"&ext=toml", "", 200, `"database":true`, "config.toml")
	c.call(t, "GET settings", "", 200, `"language":"zh-CN"`, `"syncThreads":4`)
	c.call(t, "PATCH settings", `{"language":"en","theme":"dark","syncThreads":8}`, 200, `"theme":"dark"`)
	for _, body := range []string{`{"language":"xx"}`, `{"theme":"blue"}`, `{"syncThreads":9}`, `{"syncThreads":0}`} {
		c.call(t, "PATCH settings", body, 400)
	}
	c.call(t, "POST authors", `{"name":"Keep","platformId":"x"}`, 200)
	change := func(path string, want int, fragment string) {
		t.Helper()
		c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, path), want, fragment)
	}
	change(next, 200, `"databaseGeneration":1`)
	c.call(t, "GET settings", "", 200, `"theme":"dark"`, `"syncThreads":8`)
	c.call(t, "GET home", "", 200, `"authors":[]`)
	c.call(t, "PATCH settings", `{"theme":"light"}`, 200)
	change(orig, 200, `"databaseGeneration":2`)
	c.call(t, "GET settings", "", 200, `"theme":"dark"`)
	c.call(t, "GET home", "", 200, "Keep")
	change(filepath.Join(orig, "other"), 400, "nested")
	change(base, 409, "occupied")
	change(`\\remote\share\lib`, 400, "network")
	reserved, err := workspace.Reserve(next)
	if err != nil {
		t.Fatal(err)
	}
	change(next, 409, "locked")
	if err := reserved.Close(); err != nil {
		t.Fatal(err)
	}
	// Force config replacement to fail after successfully opening the target.
	configFile := filepath.Join(base, "config.toml")
	if err := os.Rename(configFile, configFile+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(configFile, 0700); err != nil {
		t.Fatal(err)
	}
	change(next, 503, "databaseUnavailable")
	c.call(t, "GET home", "", 200, "Keep")
	other, err := store.Open(t.Context(), filepath.Join(next, "postpock.db"), 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Write(t.Context(), func(tx *sql.Tx) error { _, e := tx.Exec("PRAGMA application_id=0"); return e }); err != nil {
		t.Fatal(err)
	}
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
	change(next, 409, "invalidDatabase")
	c.call(t, "GET home", "", 200, "Keep")
	c.call(t, "GET info", "", 200, `"databaseGeneration":2`, `"databaseProblem":null`)
	if got := c.dbs.config.Snapshot().Database.Path; !strings.EqualFold(got, orig) {
		t.Fatalf("wrong path after rollback: %s", got)
	}
}

func TestRecoverAtStartup(t *testing.T) {
	base := t.TempDir()
	c := openClient(t, base, base)
	c.call(t, "GET info", "", 200, `"databaseProblem":"occupied"`)
	c.call(t, "GET home", "", 503, "databaseUnavailable")
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, filepath.Join(base, "data")), 200, `"databaseProblem":null`)
	c.call(t, "GET home", "", 200, "Fanbox")
}

func TestNewerDatabaseRequiresUpdate(t *testing.T) {
	base := t.TempDir()
	var newer, otherID string
	if !t.Run("prepare", func(t *testing.T) {
		var c *libraryClient
		c, newer, _, _, otherID = federated(t, base)
		if err := c.dbs.active.db.Write(t.Context(), func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE app_state SET value='999.0.0' WHERE key='database.version'")
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}) {
		return
	}

	c := openClient(t, base, newer)
	requireUpdate := func(data string) {
		t.Helper()
		if !strings.Contains(data, "999.0.0") || !strings.Contains(strings.ToLower(data), "update") {
			t.Fatalf("missing program update instructions: %s", data)
		}
	}
	requireUpdate(c.call(t, "GET info", "", 200, `"databaseProblem":"databaseVersion"`, `"databaseMessage":`))
	const version = `"version":{"reason":"newer","found":"999.0.0"}`
	requireUpdate(c.call(t, "GET database", "", 200, `"available":false`, `"problem":"databaseVersion"`, `"message":`, version))
	requireUpdate(c.call(t, "GET home", "", 422, `"code":"databaseVersion"`, version))

	// Recovery still works. A rejected switch or mount must keep this library active.
	requireUpdate(c.call(t, "PUT database/primary", fmt.Sprintf(`{"id":%q}`, otherID), 200, `"problem":"databaseVersion"`))
	for _, route := range []string{"PUT database", "POST database/mount"} {
		requireUpdate(c.call(t, route, databasePath(newer), 422, `"code":"databaseVersion"`, `"reason":"databaseVersion"`, version))
		c.call(t, "GET home", "", 200, "On B", `"authorCount":1`)
		c.call(t, "GET info", "", 200, `"databaseGeneration":1`, `"databaseProblem":null`)
	}
}

func TestLibraryResponseTimes(t *testing.T) {
	c := client(t)
	ctx := t.Context()
	for batch := 0; batch < 100; batch++ {
		err := c.dbs.active.db.Write(ctx, func(tx *sql.Tx) error {
			if batch == 0 {
				if _, err := tx.Exec(`WITH RECURSIVE n(i) AS(SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<500)
					INSERT INTO authors(platform_id,id,name) SELECT 1,'author_'||i,'作者 '||i FROM n`); err != nil {
					return err
				}
			}
			_, err := tx.Exec(`WITH RECURSIVE n(i) AS(SELECT ?1 UNION ALL SELECT i+1 FROM n WHERE i<?1+199)
				INSERT INTO posts(author_id,id,title,title_key,published_at,archived_at,body,language)
				SELECT 1+i%500,'post_'||i,'文章 '||i,i,i,i,'[]','zh' FROM n`, batch*200)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		route, content string
		limit          time.Duration
	}{
		{"GET home", `"postCount":20000`, 200 * time.Millisecond},
		{"GET authors/author_1/posts", `"total":40`, 100 * time.Millisecond},
	} {
		start := time.Now()
		c.call(t, tc.route, "", 200, tc.content)
		elapsed := time.Since(start)
		t.Logf("%s: %s", tc.route, elapsed)
		if elapsed > tc.limit {
			t.Errorf("budget exceeded: %s", tc.limit)
		}
	}
}
