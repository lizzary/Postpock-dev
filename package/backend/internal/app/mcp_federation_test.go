package app

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"postpock/internal/tasks"
)

func TestMCPFederatedAuthorsAndPrimary(t *testing.T) {
	c := client(t)
	a, b := c.dbs.active.dir.Path, filepath.Join(c.ProgramDir, "other")
	c.call(t, "PUT access/mcp", `{"enabled":true}`, 200)
	live := issueKey(t, c, `{"name":"live","permissions":["author.read","author.create","post.read","post.create","post.editContent","export"],"includeFutureAuthors":true}`)
	author := field(t, c.call(t, "POST authors", `{"platformId":"x","name":"Writer"}`, 200), "id")
	post := field(t, c.saved(t, "POST authors/"+author+"/posts", `{"title":"Topic 10"}`), "id")
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, b), 200)
	bid := c.dbs.active.db.ID
	// This author is newer than the primary key. Mounting must still skip it.
	existing := field(t, c.call(t, "POST authors", `{"platformId":"x","name":"Already here"}`, 200), "id")
	hidden := field(t, c.saved(t, "POST authors/"+existing+"/posts", `{"title":"Topic secret"}`), "id")
	dormant := issueKey(t, c, `{"name":"dormant","permissions":["author.read"],"includeFutureAuthors":true}`)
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
	creator := issueKey(t, c, `{"name":"creator","permissions":["author.create","author.read"]}`)
	added := field(t, creator.tool(t, "create_author", fmt.Sprintf(`{"databaseId":%q,"platformId":"x","name":"Another"}`, bid), false), "id")
	check(creator.tool(t, "list_authors", "{}", false), []string{added}, []string{second, author, existing})
	check(live.tool(t, "list_authors", "{}", false), []string{added}, nil)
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
	check(c.call(t, "GET mcp/keys", "", 200), []string{dormant.keyID, `"authorIds":[]`}, []string{added, second, live.keyID})
	c.call(t, "PUT access/mcp", `{"enabled":true}`, 200)
	live.rpc(t, "tools/list", "{}", 401)
	check(dormant.tool(t, "list_authors", "{}", false), []string{`"total":0`}, nil)
}

// The only second write is an optional authorization in the primary. Simulate
// its failure after an attached library has accepted the article owner's files.
func TestMCPGrantFailurePreservesAuthorMedia(t *testing.T) {
	c := client(t)
	a, b := c.dbs.active.dir.Path, filepath.Join(c.ProgramDir, "other")
	issueKey(t, c, `{"name":"observer","includeFutureAuthors":true}`)
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, b), 200)
	id := c.dbs.active.db.ID
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q,"attachments":[%q]}`, a, b), 200)
	if err := c.dbs.active.db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`CREATE TRIGGER refuse_grants BEFORE INSERT ON library_refs WHEN NEW.kind='mcp'
          BEGIN SELECT RAISE(ABORT,'grant unavailable'); END`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	pic := uploadPNG(t)
	upload := field(t, c.call(t, "POST uploads?name=avatar.png&databaseId="+id, pic, 200), "id")
	c.call(t, "POST authors?databaseId="+id, fmt.Sprintf(`{"platformId":"x","name":"Saved","avatar":%q}`, upload), 503, "mcpGrantFailed")
	var list []struct{ ID, Avatar string }
	raw := c.call(t, "GET authors?databaseId="+id, "", 200, "Saved")
	if err := json.Unmarshal([]byte(raw), &list); err != nil || len(list) != 1 {
		t.Fatal(err, raw)
	}
	if c.fetch(t, "/media/"+list[0].Avatar, "", 200).Body.String() != pic {
		t.Fatal("lost committed avatar")
	}
	if strings.Contains(c.call(t, "GET mcp/keys", "", 200), list[0].ID) {
		t.Fatal("unexpected grant")
	}
}
