package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"postpock/internal/tasks"
)

func TestMCPFederatedAuthorsAndPrimary(t *testing.T) {
	c := client(t)
	a, b := c.dbs.active.dir.Path, filepath.Join(c.ProgramDir, "other")
	c.call(t, "PUT access/mcp", `{"enabled":true}`, 200)
	author := field(t, c.call(t, "POST authors", `{"platformId":"x","name":"Writer"}`, 200), "id")
	live := issueKey(t, c, fmt.Sprintf(`{"name":"live","permissions":["author.read","author.create","post.read","post.create","post.editContent","export"],"platformIds":["x"],"authorIds":[%q]}`, author))
	post := field(t, c.saved(t, "POST authors/"+author+"/posts", `{"title":"Topic 10"}`), "id")
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, b), 200)
	bid := c.dbs.active.db.ID
	// Mounting a library must leave its existing authors unselected.
	existing := field(t, c.call(t, "POST authors", `{"platformId":"x","name":"Already here"}`, 200), "id")
	hidden := field(t, c.saved(t, "POST authors/"+existing+"/posts", `{"title":"Topic secret"}`), "id")
	dormant := issueKey(t, c, `{"name":"dormant","permissions":["author.read"],"platformIds":["x"]}`)
	c.call(t, "PUT access/mcp", `{"enabled":false}`, 200)
	mount := fmt.Sprintf(`{"path":%q}`, b)
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, a), 200)
	c.call(t, "POST database/mount", mount, 200)
	c.call(t, "GET access", "", 200, `"mcpEnabled":true`)
	dormant.rpc(t, "tools/list", "{}", 401)
	check := func(got string, yes, no []string) {
		t.Helper()
		for _, v := range yes {
			if !strings.Contains(got, v) {
				t.Fatalf("missing %q: %.650s", v, got)
			}
		}
		for _, v := range no {
			if strings.Contains(got, v) {
				t.Fatalf("unexpected %q: %.650s", v, got)
			}
		}
	}
	check(c.call(t, "GET mcp/keys?databaseId="+bid, "", 200), []string{author, live.keyID}, []string{existing, dormant.keyID})
	check(live.tool(t, "list_authors", "{}", false), []string{author}, []string{existing})
	live.tool(t, "get_post", fmt.Sprintf(`{"id":%q}`, hidden), true)
	second := field(t, c.call(t, "POST authors?databaseId="+bid, `{"platformId":"x","name":"Writer"}`, 200), "id")
	check(live.tool(t, "list_authors", "{}", false), []string{author}, []string{existing, second})
	c.call(t, "PATCH mcp/keys/"+live.keyID, fmt.Sprintf(`{"platformIds":["x"],"authorIds":[%q,%q]}`, author, second), 200)
	check(live.tool(t, "list_authors", "{}", false), []string{author, second, `"total":2`}, []string{existing})
	job := live.tool(t, "create_post", fmt.Sprintf(`{"authorId":%q,"title":"Topic 2","body":[{"type":"linkCard","link":{"postId":%q}}]}`, second, post), false)
	waitTask(t, c, field(t, job, "taskId"), tasks.Done)
	remotePost := field(t, job, "postId")
	c.call(t, "GET posts/"+remotePost+"?databaseId="+bid, "", 200)
	check(live.tool(t, "get_post", fmt.Sprintf(`{"id":%q}`, remotePost), false), []string{remotePost, post}, nil)
	check(live.tool(t, "list_posts", `{"sort":"title","order":"asc","pageSize":1}`, false), []string{remotePost, `"total":2`}, []string{post, hidden})
	check(live.tool(t, "search", `{"text":"topic"}`, false), []string{post, remotePost, `"total":2`}, []string{hidden})
	live.tool(t, "update_post_content", fmt.Sprintf(`{"id":%q,"revision":1,"title":"Topic updated"}`, remotePost), false)
	c.call(t, "GET posts/"+remotePost+"?databaseId="+bid, "", 200, "Topic updated")
	archive := live.tool(t, "export_posts", fmt.Sprintf(`{"authorIds":[%q,%q]}`, author, second), false)
	waitTask(t, c, field(t, archive, "taskId"), tasks.Done)
	markdown := importFixtureFile(t, t.TempDir(), "attached.md", "# Imported on the second disk")
	imported := live.tool(t, "import_posts", fmt.Sprintf(`{"platformId":"x","authorId":%q,"paths":[%q]}`, second, markdown), false)
	importID := field(t, imported, "taskId")
	task := waitTask(t, c, importID, tasks.Done)
	if len(task.Imports) != 1 || task.Imports[0].PostID == "" {
		t.Fatal(task)
	}
	c.call(t, "GET posts/"+task.Imports[0].PostID+"?databaseId="+bid, "", 200)
	importStatus := fmt.Sprintf(`{"taskId":%q}`, importID)
	live.tool(t, "get_import", importStatus, false)
	// Same-name platforms outside the scope cannot supply display metadata.
	other := field(t, c.call(t, "POST platforms", `{"name":"Attached","color":"#123456"}`, 200), "id")
	creator := issueKey(t, c, `{"name":"creator","permissions":["platform.create","platform.read","author.create","author.read"]}`)
	creator.tool(t, "create_author", fmt.Sprintf(`{"databaseId":%q,"platformId":"x","name":"blocked"}`, bid), true)
	platform := field(t, creator.tool(t, "create_platform", fmt.Sprintf(`{"databaseId":%q,"name":"Attached"}`, bid), false), "id")
	check(creator.tool(t, "list_platforms", "{}", false), []string{platform, bid, `"total":1`}, []string{other, "#123456"})
	check(creator.tool(t, "search", `{"text":"Attached"}`, false), []string{platform, bid}, []string{other, "#123456"})
	creator.tool(t, "create_author", fmt.Sprintf(`{"platformId":%q,"name":"blocked"}`, other), true)
	added := field(t, creator.tool(t, "create_author", fmt.Sprintf(`{"databaseId":%q,"platformId":%q,"name":"Another"}`, bid, platform), false), "id")
	check(creator.tool(t, "list_authors", "{}", false), []string{added}, []string{second, author, existing})
	c.call(t, "PATCH mcp/keys/"+creator.keyID, fmt.Sprintf(`{"platformIds":[%q],"authorIds":[%q]}`, other, added), 400)
	check(live.tool(t, "list_authors", "{}", false), []string{author, second}, []string{added})
	c.call(t, "PATCH mcp/keys/"+live.keyID, fmt.Sprintf(`{"authorIds":[%q,%q]}`, author, existing), 200)
	check(live.tool(t, "list_authors", "{}", false), []string{existing, author}, []string{second, added})
	live.tool(t, "get_import", importStatus, true)
	live.tool(t, "get_export", fmt.Sprintf(`{"taskId":%q}`, field(t, archive, "taskId")), true)
	c.call(t, "DELETE database/mount/"+bid, "", 200)
	check(live.tool(t, "list_authors", "{}", false), []string{author}, []string{existing})
	c.call(t, "POST database/mount", mount, 200)
	check(live.tool(t, "list_authors", "{}", false), []string{author, existing}, []string{second})
	c.call(t, "PUT database/primary", fmt.Sprintf(`{"id":%q}`, bid), 200)
	c.call(t, "GET access", "", 200, `"mcpEnabled":false`)
	live.rpc(t, "tools/list", "{}", 404)
	check(c.call(t, "GET mcp/keys", "", 200), []string{dormant.keyID, `"authorIds":[]`}, []string{platform, added, second, live.keyID})
	c.call(t, "PUT access/mcp", `{"enabled":true}`, 200)
	live.rpc(t, "tools/list", "{}", 401)
	check(dormant.tool(t, "list_authors", "{}", false), []string{`"total":0`}, nil)
}

// The management API shows the libraries that are open. What was selected in
// another one must neither be lost by an edit nor survive being revoked.
func TestMCPScopeOfAbsentLibraries(t *testing.T) {
	c := client(t)
	a, b := c.dbs.active.dir.Path, filepath.Join(c.ProgramDir, "other")
	c.call(t, "PUT access/mcp", `{"enabled":true}`, 200)
	aid := c.dbs.active.db.ID
	here := field(t, c.call(t, "POST authors", `{"platformId":"x","name":"Here"}`, 200), "id")
	m := issueKey(t, c, fmt.Sprintf(`{"name":"both","permissions":["author.read"],"platformIds":["x"],"authorIds":[%q]}`, here))
	patch := func(body string, want ...string) {
		t.Helper()
		c.call(t, "PATCH mcp/keys/"+m.keyID, body, 200, want...)
	}
	source := func(db, id string) string { return fmt.Sprintf(`{"databaseId":%q,"id":%q}`, db, id) }
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, b), 200)
	bid := c.dbs.active.db.ID
	own := field(t, c.call(t, "POST platforms", `{"name":"Own"}`, 200), "id")
	there := field(t, c.call(t, "POST authors", `{"platformId":"x","name":"There"}`, 200), "id")
	custom := field(t, c.call(t, "POST authors", fmt.Sprintf(`{"platformId":%q,"name":"Custom"}`, own), 200), "id")
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, a), 200)
	if got := c.call(t, "GET mcp/keys", "", 200); strings.Contains(got, "sources") {
		t.Fatal("a single library needs no sources", got)
	}
	mount := func() { t.Helper(); c.call(t, "POST database/mount", fmt.Sprintf(`{"path":%q}`, b), 200) }
	leave := func() { t.Helper(); c.call(t, "DELETE database/mount/"+bid, "", 200) }
	names := func(want ...string) {
		t.Helper()
		got := m.tool(t, "list_authors", "{}", false)
		for _, name := range []string{"Here", "There", "Custom"} {
			if strings.Contains(got, `"name":"`+name+`"`) != slices.Contains(want, name) {
				t.Fatalf("want %v: %.400s", want, got)
			}
		}
	}
	// A platform with the same ID in the new library was never selected.
	mount()
	c.call(t, "GET mcp/keys", "", 200, `"sources":[`+source(aid, "x")+`]`)
	all := fmt.Sprintf(`{"platformIds":["x",%q],"authorIds":[%q,%q,%q]}`, own, here, there, custom)
	patch(all, source(aid, "x"), source(bid, "x"), source(bid, own))
	names("Here", "There", "Custom")

	// Replacing what is open leaves the library on the other drive alone.
	leave()
	names("Here")
	patch(fmt.Sprintf(`{"platformIds":["x","fanbox"],"authorIds":[%q]}`, here))
	patch(`{"name":"renamed"}`)
	mount()
	names("Here", "There", "Custom")
	// A built-in platform is taken out everywhere.
	leave()
	patch(`{"platformIds":["fanbox"]}`, `"authorIds":[]`)
	mount()
	names("Custom")
	// An empty list leaves nothing behind, on either level.
	patch(all)
	leave()
	patch(`{"authorIds":[]}`)
	mount()
	names()
	patch(all)
	leave()
	patch(`{"platformIds":[]}`)
	mount()
	names()
	c.call(t, "GET mcp/keys", "", 200, `"platformIds":[]`)
}
