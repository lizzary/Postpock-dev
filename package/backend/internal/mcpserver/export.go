package mcpserver

import (
	"context"
	"io"
	"slices"
	"time"

	"postpock/internal/access"
	"postpock/internal/exporting"
	"postpock/internal/library"
	"postpock/internal/tasks"
)

type selection struct {
	Mode       string           `json:"mode,omitempty" jsonschema:"posts (default, Markdown and all attachments, requires post.read) or files (originals only)."`
	AuthorIDs  []string         `json:"authorIds" jsonschema:"One or more authors in the query scope."`
	From       string           `json:"from,omitempty" jsonschema:"First publication day, YYYY-MM-DD."`
	To         string           `json:"to,omitempty" jsonschema:"Last publication day, YYYY-MM-DD."`
	PostIDs    []string         `json:"postIds,omitempty" jsonschema:"Optional selection when from and to are the same day."`
	Extensions []string         `json:"extensions,omitempty" jsonschema:"File extensions without a dot. In posts mode only md applies."`
	Template   []exporting.Part `json:"template,omitempty" jsonschema:"Path parts, each with either text or a key. Defaults to authorName/postTitle for posts and authorName/postTitle/name for files."`
}

func exportPosts(ctx context.Context, o Scope, in selection) (any, error) {
	in.Mode = exporting.ResolveMode(in.Mode)
	if in.Mode == exporting.ModePosts && !o.Key.Can(access.PostRead) {
		return nil, library.ErrNotFound
	}
	for _, id := range in.AuthorIDs {
		if !slices.Contains(o.Key.AuthorIDs, id) {
			return nil, library.ErrNotFound
		}
	}
	if in.Template == nil {
		in.Template = []exporting.Part{{Key: "authorName"}, {Text: "/"}, {Key: "postTitle"}}
		if in.Mode != exporting.ModePosts {
			in.Template = append(in.Template, exporting.Part{Text: "/"}, exporting.Part{Key: "name"})
		}
	}
	req := exporting.Request{Mode: in.Mode, AuthorIDs: in.AuthorIDs, From: in.From, To: in.To,
		PostIDs: in.PostIDs, Extensions: in.Extensions, Template: in.Template}
	if len(o.Members) == 1 {
		return o.Exports.SubmitForKey(ctx, req, o.Language, o.Key.ID)
	}
	collection := make(exporting.Collection, len(o.Members))
	for i, m := range o.Members {
		collection[i] = m.Exports
	}
	return collection.SubmitForKey(ctx, req, o.Language, o.Key.ID)
}

type taskID struct {
	TaskID string `json:"taskId"`
}

type result struct {
	TaskID    string       `json:"taskId"`
	State     string       `json:"state"`
	Error     string       `json:"error,omitempty"`
	Result    tasks.Result `json:"result,omitempty"`
	URL       string       `json:"url,omitempty"`
	ExpiresAt *time.Time   `json:"expiresAt,omitempty"`
}

func exportStatus(_ context.Context, o Scope, in taskID) (any, error) {
	return o.export(in.TaskID, time.Now())
}

// Both polling and downloading recheck every author in the original plan.
// A key may have been restricted since the export was submitted.
func (o Scope) export(id string, now time.Time) (result, error) {
	if !o.Key.Can(access.Export) {
		return result{}, library.ErrNotFound
	}
	for _, v := range o.Tasks.List() {
		if v.Type != "export" || v.ID != id || v.OwnerID != o.Key.ID {
			continue
		}
		if v.ExportMode == exporting.ModePosts && !o.Key.Can(access.PostRead) {
			return result{}, library.ErrNotFound
		}
		if v.AuthorID != "" && !o.Key.AllowsAuthor(v.DatabaseID, v.AuthorID) {
			return result{}, library.ErrNotFound
		}
		for _, author := range v.Authors {
			if !slices.Contains(o.Key.AuthorIDs, author.ID) {
				return result{}, library.ErrNotFound
			}
		}
		r := result{TaskID: id, State: v.State, Error: v.Error, Result: v.Result}
		if v.State == tasks.Done {
			expires := v.Finished.Add(15 * time.Minute)
			if !now.Before(expires) {
				return result{}, library.ErrNotFound
			}
			r.ExpiresAt = &expires
			r.URL = o.BaseURL + "/mcp/exports/" + id
		}
		return r, nil
	}
	return result{}, library.ErrNotFound
}

func (o Scope) Download(ctx context.Context, id string) (io.ReadSeekCloser, error) {
	r, err := o.export(id, time.Now())
	if err != nil || r.URL == "" {
		return nil, library.ErrNotFound
	}
	reader, err := o.Tasks.Download(ctx, id)
	if err == tasks.ErrNotFound {
		return nil, library.ErrNotFound
	}
	return reader, err
}
