package mcpserver

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"postpock/internal/access"
	"postpock/internal/content"
	"postpock/internal/library"
)

type postList struct {
	AuthorID string `json:"authorId,omitempty"`
	Page     int    `json:"page,omitempty"`
	PageSize int    `json:"pageSize,omitempty" jsonschema:"1 to 200, default 50."`
	Sort     string `json:"sort,omitempty" jsonschema:"publishedAt, archivedAt or title."`
	Order    string `json:"order,omitempty" jsonschema:"asc or desc."`
}

type newPost struct {
	AuthorID    string       `json:"authorId"`
	Title       string       `json:"title"`
	Subtitle    string       `json:"subtitle,omitempty"`
	PublishedAt *time.Time   `json:"publishedAt,omitempty"`
	ArchivedAt  *time.Time   `json:"archivedAt,omitempty"`
	Body        content.Body `json:"body,omitempty"`
}

type postInfo struct {
	ID          string     `json:"id"`
	Revision    int64      `json:"revision"`
	PublishedAt *time.Time `json:"publishedAt,omitempty"`
	ArchivedAt  *time.Time `json:"archivedAt,omitempty"`
	CoverID     *string    `json:"coverId,omitempty" jsonschema:"Existing image in this post, or an empty string to remove."`
}

type postContent struct {
	ID       string        `json:"id"`
	Revision int64         `json:"revision"`
	Title    *string       `json:"title,omitempty"`
	Subtitle *string       `json:"subtitle,omitempty"`
	Body     *content.Body `json:"body,omitempty"`
}

// A block can contain a nested body. Keep the same field definitions as
// HTTP while breaking the cycle for the SDK's schema inference.
func bodySchema[T any]() *jsonschema.Schema {
	options := &jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[content.Body](): {Type: "array", Items: &jsonschema.Schema{Ref: "#/$defs/block"}},
	}}
	block, err := jsonschema.For[content.Block](options)
	if err != nil {
		panic(err)
	}
	schema, err := jsonschema.For[T](options)
	if err != nil {
		panic(err)
	}
	schema.Defs = map[string]*jsonschema.Schema{"block": block}
	return schema
}

var (
	createSchema  = bodySchema[newPost]()
	contentSchema = bodySchema[postContent]()
)

func (s *server) posts() {
	add(s, "list_posts", "List accessible posts, optionally from one author.", access.PostRead, func(ctx context.Context, o Scope, in postList) (any, error) {
		q := library.PostQuery{Page: in.Page, PageSize: in.PageSize, Sort: in.Sort, Order: in.Order}
		if in.AuthorID == "" {
			return o.libraries().PostsForKey(ctx, o.Key.Filter, q)
		}
		return o.Library.Posts(ctx, in.AuthorID, q)
	})
	add(s, "get_post", "Read an accessible post, its structured body and file list.", access.PostRead, readPost)
	add(s, "create_post", "Submit a post without files. Paragraphs use runs containing text. Returns postId and taskId.", access.PostCreate, func(ctx context.Context, o Scope, in newPost) (any, error) {
		for _, block := range in.Body {
			if block.FileID != "" || block.PosterID != "" {
				return nil, library.InvalidField("body")
			}
		}
		if err := o.checkLinks(ctx, in.Body); err != nil {
			return nil, err
		}
		return o.Files.Create(ctx, in.AuthorID, library.NewPost{Title: in.Title, Subtitle: in.Subtitle, PublishedAt: in.PublishedAt, ArchivedAt: in.ArchivedAt, Body: in.Body})
	})
	add(s, "update_post_info", "Update dates or cover using the current revision.", access.PostEditInfo, func(ctx context.Context, o Scope, in postInfo) (any, error) {
		return editPost(ctx, o, in.ID, library.PostPatch{Revision: in.Revision, PublishedAt: in.PublishedAt, ArchivedAt: in.ArchivedAt, CoverID: in.CoverID})
	})
	add(s, "update_post_content", "Update title, subtitle or body using the current revision. Reuse existing file IDs only.", access.PostEditContent, func(ctx context.Context, o Scope, in postContent) (any, error) {
		return editPost(ctx, o, in.ID, library.PostPatch{Revision: in.Revision, Title: in.Title, Subtitle: in.Subtitle, Body: in.Body})
	})
	add(s, "delete_post", "Delete one accessible post.", access.PostDelete, func(ctx context.Context, o Scope, in byID) (any, error) {
		if err := o.checkPost(ctx, in.ID); err != nil {
			return nil, err
		}
		_, err := o.Library.DeletePosts(ctx, []string{in.ID})
		return in, err
	})
}

func checkPost(ctx context.Context, tx *sql.Tx, keyID, id string) error {
	var allowed bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM posts WHERE id=? AND author_id IN (`+library.KeyScopeSQL(keyID)+"))", id, keyID).Scan(&allowed)
	if err == nil && !allowed {
		return library.ErrNotFound
	}
	return err
}

func (o Scope) checkPost(ctx context.Context, id string) error {
	return o.Library.Read(ctx, func(tx *sql.Tx) error { return checkPost(ctx, tx, o.filter(), id) })
}

func editPost(ctx context.Context, o Scope, id string, patch library.PostPatch) (any, error) {
	if err := o.checkPost(ctx, id); err != nil {
		return nil, err
	}
	if patch.Body != nil {
		if err := o.checkLinks(ctx, *patch.Body); err != nil {
			return nil, err
		}
	}
	// No staging claims from another client are allowed. This is the same
	// no-upload path as ingest.Update, with no file additions.
	edit, err := o.Library.PreparePost(ctx, id, "", patch, nil)
	if err != nil {
		return nil, err
	}
	p, err := o.Library.SavePost(ctx, edit, "")
	return map[string]any{"id": p.ID, "revision": p.Revision}, err
}

func readPost(ctx context.Context, o Scope, in byID) (any, error) {
	var p library.Post
	err := o.Library.Read(ctx, func(tx *sql.Tx) error {
		if err := checkPost(ctx, tx, o.filter(), in.ID); err != nil {
			return err
		}
		var err error
		// Do not resolve cards into other authors' titles, excerpts or covers.
		p, err = library.ReadPost(ctx, tx, in.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	allowed, err := o.linkTargets(ctx, p.Body)
	if err != nil {
		return nil, err
	}
	maskLinks(p.Body, allowed)
	return p, nil
}

func (o Scope) linkTargets(ctx context.Context, body content.Body) (map[string]bool, error) {
	var targets []string
	for _, link := range body.Links() {
		if link.PostID != "" {
			targets = append(targets, link.PostID)
		}
	}
	if len(targets) == 0 {
		return nil, nil
	}
	data, err := json.Marshal(targets)
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{}
	for _, m := range o.Members {
		filter := o.Key.Filter(m.Library.DatabaseID())
		err := m.Library.Read(ctx, func(tx *sql.Tx) error {
			rows, err := tx.QueryContext(ctx, `SELECT id,author_id IN (`+library.KeyScopeSQL(filter)+`)
               FROM posts WHERE id IN (SELECT value FROM json_each(?))`, filter, string(data))
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id string
				var visible bool
				if err := rows.Scan(&id, &visible); err != nil {
					return err
				}
				_, ambiguous := allowed[id]
				allowed[id] = visible && !ambiguous
			}
			return rows.Err()
		})
		if err != nil {
			return nil, err
		}
	}
	return allowed, nil
}

func (o Scope) checkLinks(ctx context.Context, body content.Body) error {
	allowed, err := o.linkTargets(ctx, body)
	if err != nil {
		return err
	}
	for _, link := range body.Links() {
		if link.PostID != "" && (!o.Key.Can(access.PostRead) || !allowed[link.PostID]) {
			return library.ErrNotFound
		}
	}
	return nil
}

func maskLinks(body content.Body, allowed map[string]bool) {
	for i := range body {
		b := &body[i]
		if l := b.Link; l != nil && l.PostID != "" && !allowed[l.PostID] {
			*b = content.Block{Type: "paragraph"}
			continue
		}
		for j, r := range b.Runs {
			if l := r.Link; l != nil && l.PostID != "" && !allowed[l.PostID] {
				b.Runs[j].Link = nil
			}
		}
		maskLinks(b.Children, allowed)
	}
}
