package app

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestFederatedIndexRoutes(t *testing.T) {
	c := client(t)
	first, second := c.dbs.active.dir.Path, filepath.Join(c.ProgramDir, "b")
	create := func() (string, string) {
		p := field(t, c.call(t, "POST platforms", `{"name":"Shared"}`, 200), "id")
		author := field(t, c.call(t, "POST authors", fmt.Sprintf(`{"name":"Artist","platformId":%q}`, p), 200), "id")
		id := field(t, c.saved(t, "POST authors/"+author+"/posts", `{"title":"Article"}`), "id")
		return p, id
	}
	p1, post1 := create()
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, second), 200)
	b := field(t, c.call(t, "GET database", "", 200), "primaryId")
	p2, post2 := create()
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q,"attachments":[%q]}`, first, second), 200)
	c.call(t, "GET index", "", 200, `"total":2`, `"unindexed":2`, b)
	c.call(t, "GET index/posts?platformId="+p1, "", 200, post1, post2, `"databaseId":"`+b+`"`, `"localPlatformId":"`+p2+`"`)
	c.call(t, "GET index/posts?databaseId="+b+"&platformId="+p1, "", 200, post2, `"localPlatformId":"`+p2+`"`)
	c.call(t, "GET index/posts/"+post2+"/files", "", 200, `[]`)
	c.call(t, "GET index?databaseId="+b, "", 200, `"total":1`)
	// The fixture has no models, so each selected post is unavailable once.
	c.call(t, "POST index/runs", fmt.Sprintf(`{"postIds":[%q,%q]}`, post1, post2), 202, `"unavailable":2`)
	c.call(t, "PATCH index/settings?databaseId="+b, `{"count":{"every":47}}`, 200)
	c.call(t, "GET index", "", 200, `"every":47`)
	c.call(t, "PUT database/primary", fmt.Sprintf(`{"id":%q}`, b), 200)
	c.call(t, "GET index", "", 200, `"every":10`)
}
