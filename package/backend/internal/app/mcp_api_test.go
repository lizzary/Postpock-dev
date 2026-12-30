package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"postpock/internal/tasks"
)

type mcpClient struct {
	*libraryClient
	keyID, secret string
}

func issueKey(t *testing.T, c *libraryClient, body string) mcpClient {
	t.Helper()
	out := c.call(t, "POST mcp/keys", body, 200)
	return mcpClient{c, field(t, out, "id"), field(t, out, "secret")}
}

func (m mcpClient) rpc(t *testing.T, method, params string, want int) string {
	t.Helper()
	body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":%s}`, method, params)
	r := httptest.NewRequest("POST", testOrigin+"/mcp", strings.NewReader(body))
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("MCP-Protocol-Version", "2025-11-25")
	if m.secret != "" {
		r.Header.Set("Authorization", "Bearer "+m.secret)
	}
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	if w.Code != want || !json.Valid(w.Body.Bytes()) {
		t.Fatalf("%s: %d want %d: %.500s", method, w.Code, want, w.Body)
	}
	return w.Body.String()
}

func (m mcpClient) tool(t *testing.T, name, args string, fail bool) string {
	t.Helper()
	raw := m.rpc(t, "tools/call", fmt.Sprintf(`{"name":%q,"arguments":%s}`, name, args), 200)
	var response struct {
		Result struct {
			IsError bool            `json:"isError"`
			Data    json.RawMessage `json:"structuredContent"`
		}
		Error json.RawMessage
	}
	if err := json.Unmarshal([]byte(raw), &response); err != nil || (response.Result.IsError || len(response.Error) != 0) != fail {
		t.Fatalf("%s: %.500s (%v)", name, raw, err)
	}
	if fail {
		return raw
	}
	if len(response.Result.Data) == 0 {
		t.Fatalf("no result for %s: %.300s", name, raw)
	}
	return string(response.Result.Data)
}

func TestMCPKeysAndTransport(t *testing.T) {
	c := client(t)
	for _, bad := range []string{`{}`, `{"name":" "}`, `{"name":"bad","authorIds":["missing"]}`, `{"name":"bad","permissions":["root"]}`, `{"name":"bad","permissions":["export","export"]}`} {
		c.call(t, "POST mcp/keys", bad, 400)
	}
	m := issueKey(t, c, `{"name":"test","permissions":["platform.read"]}`)
	m.rpc(t, "tools/list", "{}", 404)
	c.call(t, "PUT access/mcp", `{"enabled":true}`, 200)
	mcpClient{libraryClient: c}.rpc(t, "tools/list", "{}", 401)
	mcpClient{libraryClient: c, secret: "wrong"}.rpc(t, "tools/list", "{}", 401)
	r := httptest.NewRequest("POST", testOrigin+"/mcp", nil)
	r.Header.Set("Origin", "http://untrusted.test")
	r.Header.Set("Authorization", "Bearer "+m.secret)
	w := httptest.NewRecorder()
	c.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("cross-origin MCP: %d", w.Code)
	}
	list := c.call(t, "GET mcp/keys", "", 200, m.secret[len(m.secret)-4:], `"lastUsedAt":null`)
	if strings.Contains(list, m.secret) || strings.Contains(list, "digest") || strings.Contains(list, "secret") {
		t.Fatal("credential disclosed")
	}
	hello := m.rpc(t, "initialize", `{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}`, 200)
	if !strings.Contains(hello, "PostPock") {
		t.Fatal(hello)
	}
	list = m.rpc(t, "tools/list", "{}", 200)
	if strings.Count(list, `"name":"`) == 0 || !strings.Contains(list, "list_platforms") || !strings.Contains(list, "search") || strings.Contains(list, "list_authors") || strings.Contains(list, "create_platform") {
		t.Fatal(list)
	}
	used := c.call(t, "GET mcp/keys", "", 200)
	if strings.Contains(used, `"lastUsedAt":null`) {
		t.Fatal(used)
	}
	result := m.tool(t, "search", `{"text":"Fanbox"}`, false)
	if !strings.Contains(result, "Fanbox") || strings.Contains(result, "authors") || strings.Contains(result, "posts") {
		t.Fatal(result)
	}
	m.tool(t, "create_platform", `{"name":"bad"}`, true)
	if c.call(t, "GET mcp/keys", "", 200) != used {
		t.Fatal("lastUsedAt changed twice within one minute")
	}
	c.call(t, "PATCH mcp/keys/"+m.keyID, `{"name":"updated","permissions":["author.read"]}`, 200, "updated")
	if tools := m.rpc(t, "tools/list", "{}", 200); !strings.Contains(tools, "get_author") || strings.Contains(tools, "list_platforms") {
		t.Fatal(tools)
	}
	rotated := field(t, c.call(t, "POST mcp/keys/"+m.keyID+"/regenerate", "{}", 200), "secret")
	m.rpc(t, "tools/list", "{}", 401)
	m.secret = rotated
	c.call(t, "PUT access/password", `{"password":"hidden passphrase"}`, 200)
	c.call(t, "GET mcp/keys", "", 401)
	m.rpc(t, "tools/list", "{}", 200)
	if err := c.Access.SetMCP(nil, false); err != nil {
		t.Fatal(err)
	}
	m.rpc(t, "tools/list", "{}", 404)
	if err := c.Access.SetMCP(nil, true); err != nil {
		t.Fatal(err)
	}
	if err := c.Access.ResetPassword(); err != nil {
		t.Fatal(err)
	}
	c.call(t, "DELETE mcp/keys/"+m.keyID, "", 200)
	m.rpc(t, "tools/list", "{}", 401)
	c.call(t, "POST mcp/keys/"+m.keyID+"/regenerate", "{}", 404)
	c.call(t, "DELETE mcp/keys/"+m.keyID, "", 404)
}

func TestMCPScopeBeforeCountSortAndWrite(t *testing.T) {
	c := client(t)
	c.call(t, "PUT access/mcp", `{"enabled":true}`, 200)
	hidden := field(t, c.call(t, "POST authors", `{"platformId":"x","name":"Topic private"}`, 200), "id")
	target := field(t, c.saved(t, "POST authors/"+hidden+"/posts", `{"title":"topic private"}`), "id")
	visible := field(t, c.call(t, "POST authors", `{"platformId":"x","name":"Topic public"}`, 200), "id")
	post := field(t, c.saved(t, "POST authors/"+visible+"/posts", fmt.Sprintf(`{"title":"topic public","body":[{"type":"linkCard","link":{"postId":%q}}]}`, target)), "id")
	// The hidden matches fill more than one page and rank above the
	// visible one. Post-filtering the first page would lose that match.
	if err := c.dbs.active.db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<65)
			INSERT INTO posts(id,author_id,title,title_key,published_at,archived_at,body,language)
			SELECT 'hidden_'||i,(SELECT pk FROM authors WHERE id=?),'topic private','a',2200000000000+i,0,'[]','en' FROM n`, hidden)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO fts_posts(rowid,title,body,notes) SELECT pk,title,'','' FROM posts WHERE id LIKE 'hidden_%';
			INSERT INTO post_keys(post_id,kind,key,value) SELECT pk,'data','private','secret' FROM posts WHERE id=?`, target)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	m := issueKey(t, c, fmt.Sprintf(`{"name":"restricted","authorIds":[%q],"permissions":["author.read","author.edit","author.delete","post.read","post.create","post.editInfo","post.editContent","post.delete","export"]}`, visible))
	byID := func(id string) string { return fmt.Sprintf(`{"id":%q}`, id) }
	for _, got := range []string{
		m.tool(t, "list_authors", "{}", false), m.tool(t, "list_posts", `{"pageSize":1}`, false),
		m.tool(t, "search", `{"text":"topic"}`, false),
		m.tool(t, "search", fmt.Sprintf(`{"text":"topic","platformIds":["x"],"authorIds":[%q],"fields":["title","file"]}`, hidden), false),
	} {
		if !strings.Contains(got, `"total":1`) || !strings.Contains(got, visible) || strings.Contains(got, hidden) || strings.Contains(got, "private") {
			t.Fatal(got)
		}
	}
	got := m.tool(t, "get_post", byID(post), false)
	if strings.Contains(got, target) || strings.Contains(got, "private") || !strings.Contains(got, post) {
		t.Fatal(got)
	}
	id := field(t, m.tool(t, "export_posts", fmt.Sprintf(`{"mode":"posts","authorIds":[%q]}`, visible), false), "taskId")
	waitTask(t, c, id, tasks.Done)
	link := field(t, m.tool(t, "get_export", fmt.Sprintf(`{"taskId":%q}`, id), false), "url")
	md := postArchive(t, m.download(t, link, 200), 1)["Topic public/topic public.md"]
	if !strings.Contains(md, "topic public") || strings.Contains(md, target) || strings.Contains(md, "private") {
		t.Fatal(md)
	}
	m.tool(t, "export_posts", fmt.Sprintf(`{"mode":"posts","authorIds":[%q],"template":[{"key":"custom:private"}]}`, visible), true)
	for tool, args := range map[string]string{
		"get_author": byID(hidden), "delete_author": byID(hidden), "get_post": byID(target), "delete_post": byID(target),
		"list_posts":          fmt.Sprintf(`{"authorId":%q}`, hidden),
		"update_author":       fmt.Sprintf(`{"id":%q,"name":"denied"}`, hidden),
		"create_post":         fmt.Sprintf(`{"authorId":%q,"title":"denied"}`, hidden),
		"update_post_info":    fmt.Sprintf(`{"id":%q,"revision":1,"coverId":""}`, target),
		"update_post_content": fmt.Sprintf(`{"id":%q,"revision":1,"title":"denied"}`, target),
		"export_posts":        fmt.Sprintf(`{"authorIds":[%q,%q]}`, visible, hidden),
	} {
		if got := m.tool(t, tool, args, true); !strings.Contains(got, "resource not found") {
			t.Fatal(tool, got)
		}
	}
	c.call(t, "GET posts/"+target, "", 200, "topic private", `"revision":1`)
	for _, unknown := range []string{target, "missing"} {
		args := fmt.Sprintf(`{"id":%q,"revision":1,"body":[{"type":"paragraph","runs":[{"text":"x","link":{"postId":%q}}]}]}`, post, unknown)
		if got := m.tool(t, "update_post_content", args, true); !strings.Contains(got, "resource not found") {
			t.Fatal(got)
		}
	}
	c.call(t, "PATCH mcp/keys/"+m.keyID, `{"permissions":["author.read"]}`, 200)
	if got := m.tool(t, "search", `{"text":"topic"}`, false); !strings.Contains(got, visible) || strings.Contains(got, "posts") || strings.Contains(got, hidden) || strings.Contains(got, post) {
		t.Fatal(got)
	}
	c.call(t, "PATCH mcp/keys/"+m.keyID, `{"permissions":["post.read"]}`, 200)
	if got := m.tool(t, "search", `{"text":"topic"}`, false); !strings.Contains(got, post) || strings.Contains(got, "authors") || strings.Contains(got, "Topic public") || strings.Contains(got, hidden) {
		t.Fatal(got)
	}
	c.call(t, "PATCH mcp/keys/"+m.keyID, `{"authorIds":[]}`, 200)
	if got := m.tool(t, "search", `{"text":"topic"}`, false); !strings.Contains(got, `"total":0`) || strings.Contains(got, visible) {
		t.Fatal(got)
	}
}

func TestMCPWritesAndFutureScope(t *testing.T) {
	c := client(t)
	c.call(t, "PUT access/mcp", `{"enabled":true}`, 200)
	m := issueKey(t, c, `{"name":"editor","permissions":["platform.read","platform.create","platform.edit","platform.delete","author.read","author.create","author.edit","author.delete","post.read","post.create","post.editInfo","post.editContent","post.delete","export"]}`)
	list := m.rpc(t, "tools/list", "{}", 200)
	if strings.Count(list, `"destructiveHint":true`) != 3 {
		t.Fatalf("missing destructive annotations: %.500s", list)
	}
	observer := issueKey(t, c, `{"name":"observer","includeFutureAuthors":true,"permissions":["author.read"]}`)
	platform := field(t, m.tool(t, "create_platform", `{"name":"Mine"}`, false), "id")
	m.tool(t, "update_platform", fmt.Sprintf(`{"id":%q,"name":"Updated"}`, platform), false)
	if got := m.tool(t, "list_platforms", "{}", false); !strings.Contains(got, "Updated") {
		t.Fatal(got)
	}
	author := field(t, m.tool(t, "create_author", fmt.Sprintf(`{"name":"New","platformId":%q}`, platform), false), "id")
	m.tool(t, "update_author", fmt.Sprintf(`{"id":%q,"name":"Public"}`, author), false)
	for _, other := range []mcpClient{m, observer} {
		if got := other.tool(t, "get_author", fmt.Sprintf(`{"id":%q}`, author), false); !strings.Contains(got, "Public") {
			t.Fatal(got)
		}
	}
	m.tool(t, "delete_platform", `{"id":"x"}`, true)
	m.tool(t, "delete_platform", fmt.Sprintf(`{"id":%q}`, platform), true)
	m.tool(t, "create_post", fmt.Sprintf(`{"authorId":%q,"title":"bad","body":[{"type":"file","fileId":"upload_x"}]}`, author), true)
	job := m.tool(t, "create_post", fmt.Sprintf(`{"authorId":%q,"title":"Created","body":[{"type":"quote","children":[{"type":"paragraph","runs":[{"text":"quoted"}]}]}]}`, author), false)
	waitTask(t, c, field(t, job, "taskId"), tasks.Done)
	id := field(t, job, "postId")
	m.tool(t, "update_post_info", fmt.Sprintf(`{"id":%q,"revision":1,"title":"bad"}`, id), true)
	m.tool(t, "update_post_info", fmt.Sprintf(`{"id":%q,"revision":1,"publishedAt":"2019-08-07T00:00:00Z"}`, id), false)
	m.tool(t, "update_post_content", fmt.Sprintf(`{"id":%q,"revision":1,"title":"stale"}`, id), true)
	m.tool(t, "update_post_content", fmt.Sprintf(`{"id":%q,"revision":2,"title":"New title"}`, id), false)
	c.call(t, "GET posts/"+id, "", 200, "New title", "quoted", `"revision":3`)
	m.tool(t, "delete_post", fmt.Sprintf(`{"id":%q}`, id), false)
	m.tool(t, "delete_author", fmt.Sprintf(`{"id":%q}`, author), false)
	m.tool(t, "delete_platform", fmt.Sprintf(`{"id":%q}`, platform), false)
	if strings.Contains(c.call(t, "GET mcp/keys", "", 200), author) {
		t.Fatal("stale author scope")
	}
}

func (m mcpClient) download(t *testing.T, link string, status int) []byte {
	t.Helper()
	r := httptest.NewRequest("GET", link, nil)
	r.Header.Set("Authorization", "Bearer "+m.secret)
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("download: %d want %d", w.Code, status)
	}
	return w.Body.Bytes()
}

func TestMCPExport(t *testing.T) {
	c := client(t)
	post, _ := exportFixture(t, c)
	c.call(t, "PUT access/mcp", `{"enabled":true}`, 200)
	input := fmt.Sprintf(`{"name":"download","permissions":["export"],"authorIds":[%q]}`, post.AuthorID)
	m := issueKey(t, c, input)
	other := issueKey(t, c, input)
	id := field(t, m.tool(t, "export_posts", fmt.Sprintf(`{"mode":"files","authorIds":[%q]}`, post.AuthorID), false), "taskId")
	waitTask(t, c, id, tasks.Done)
	args := fmt.Sprintf(`{"taskId":%q}`, id)
	other.tool(t, "get_export", args, true)
	result := m.tool(t, "get_export", args, false)
	link := field(t, result, "url")
	if !strings.HasPrefix(link, testOrigin+"/mcp/exports/") || strings.Contains(link, m.secret) || field(t, result, "expiresAt") == "" {
		t.Fatal("invalid download link")
	}
	mcpClient{libraryClient: c}.download(t, link, 401)
	other.download(t, link, 404)
	checkArchive(t, m.download(t, link, 200), []string{"作者/夏／秋/空の色.bin", "作者/夏／秋/图.bin"}, []string{"blue", "green"})
	c.call(t, "PATCH mcp/keys/"+m.keyID, `{"authorIds":[]}`, 200)
	m.download(t, link, 404)
	m.tool(t, "get_export", args, true)
}

func TestMCPMarkdownExportRequiresPostRead(t *testing.T) {
	c := client(t)
	post, _ := exportFixture(t, c)
	c.call(t, "PUT access/mcp", `{"enabled":true}`, 200)
	m := issueKey(t, c, fmt.Sprintf(`{"name":"reader","permissions":["export","post.read"],"authorIds":[%q]}`, post.AuthorID))
	var args, link string
	for _, tc := range []struct{ options, name string }{
		{"", "作者/夏／秋.md"},
		{`,"mode":"posts","template":[{"text":"posts/"},{"key":"postTitle"}]`, "posts/夏／秋.md"},
	} {
		input := fmt.Sprintf(`{"authorIds":[%q]%s}`, post.AuthorID, tc.options)
		id := field(t, m.tool(t, "export_posts", input, false), "taskId")
		waitTask(t, c, id, tasks.Done)
		args = fmt.Sprintf(`{"taskId":%q}`, id)
		link = field(t, m.tool(t, "get_export", args, false), "url")
		files := postArchive(t, m.download(t, link, 200), 3)
		if !strings.Contains(files[tc.name], post.Title) || files["access/空の色.bin"] != "blue" || files["access/图.bin"] != "green" {
			t.Fatal(files)
		}
	}
	c.call(t, "PATCH mcp/keys/"+m.keyID, `{"permissions":["export"]}`, 200)
	m.download(t, link, 404)
	m.tool(t, "get_export", args, true)
	m.tool(t, "export_posts", fmt.Sprintf(`{"mode":"posts","authorIds":[%q]}`, post.AuthorID), true)
	m.tool(t, "export_posts", fmt.Sprintf(`{"authorIds":[%q]}`, post.AuthorID), true)
}

func TestMCPRevokedDuringRequestAndWorkspaceSwitch(t *testing.T) {
	c := client(t)
	c.call(t, "PUT access/mcp", `{"enabled":true}`, 200)
	m := issueKey(t, c, `{"name":"editor","permissions":["platform.create"]}`)
	started, resume := make(chan struct{}), make(chan struct{})
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"create_platform","arguments":{"name":"Stale"}}}`
	r := httptest.NewRequest("POST", testOrigin+"/mcp", &pausedBody{started, resume, strings.NewReader(body)})
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("MCP-Protocol-Version", "2025-11-25")
	r.Header.Set("Authorization", "Bearer "+m.secret)
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { defer close(done); c.ServeHTTP(w, r) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("SDK did not begin reading the request")
	}
	c.call(t, "PATCH mcp/keys/"+m.keyID, `{"permissions":["platform.read"]}`, 200)
	close(resume)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("revoked request blocked")
	}
	if !strings.Contains(w.Body.String(), `"isError":true`) || strings.Contains(c.call(t, "GET platforms", "", 200), "Stale") {
		t.Fatal(w.Body)
	}
	original := c.dbs.active.dir.Path
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, filepath.Join(c.ProgramDir, "other")), 200)
	m.rpc(t, "tools/list", "{}", 401)
	c.call(t, "GET mcp/keys", "", 200, "[]")
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, original), 200)
	m.tool(t, "list_platforms", "{}", false)
}

func TestMCPRechecksQueuedExport(t *testing.T) {
	c := client(t)
	post, _ := exportFixture(t, c)
	c.call(t, "PUT access/mcp", `{"enabled":true}`, 200)
	m := issueKey(t, c, fmt.Sprintf(`{"name":"export","permissions":["export"],"authorIds":[%q]}`, post.AuthorID))
	block, release := context.WithCancel(t.Context())
	defer release()
	for range 2 {
		_, err := c.dbs.active.tasks.Submit(tasks.Job{Type: "export", Run: func(ctx context.Context, _ *tasks.Task) (tasks.Result, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-block.Done():
				return nil, nil
			}
		}})
		if err != nil {
			t.Fatal(err)
		}
	}
	id := field(t, m.tool(t, "export_posts", fmt.Sprintf(`{"mode":"files","authorIds":[%q]}`, post.AuthorID), false), "taskId")
	reader := issueKey(t, c, fmt.Sprintf(`{"name":"reader","permissions":["export","post.read"],"authorIds":[%q]}`, post.AuthorID))
	markdown := field(t, reader.tool(t, "export_posts", fmt.Sprintf(`{"authorIds":[%q]}`, post.AuthorID), false), "taskId")
	c.call(t, "PATCH mcp/keys/"+m.keyID, `{"authorIds":[]}`, 200)
	c.call(t, "PATCH mcp/keys/"+reader.keyID, `{"permissions":["export"]}`, 200)
	release()
	for _, taskID := range []string{id, markdown} {
		if v := waitTask(t, c, taskID, tasks.Failed); v.Error != "notFound" {
			t.Fatal(v)
		}
	}
}
