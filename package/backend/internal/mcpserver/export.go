package mcpserver

import (
	"context"
	"io"
	"time"

	"postpock/internal/access"
	"postpock/internal/exporting"
	"postpock/internal/library"
	"postpock/internal/tasks"
)

type selection struct {
	AuthorIDs  []string `json:"authorIds" jsonschema:"One or more accessible authors."`
	From       string   `json:"from,omitempty" jsonschema:"First publication day, YYYY-MM-DD."`
	To         string   `json:"to,omitempty" jsonschema:"Last publication day, YYYY-MM-DD."`
	PostIDs    []string `json:"postIds,omitempty" jsonschema:"Optional selection when from and to are the same day."`
	Extensions []string `json:"extensions,omitempty"`
}

func exportPosts(ctx context.Context, o Scope, in selection) (any, error) {
	for _, id := range in.AuthorIDs {
		if !o.Key.Allows(id) {
			return nil, library.ErrNotFound
		}
	}
	req := exporting.Request{AuthorIDs: in.AuthorIDs, From: in.From, To: in.To, PostIDs: in.PostIDs, Extensions: in.Extensions,
		Template: []exporting.Part{{Key: "authorName"}, {Text: "/"}, {Key: "postTitle"}, {Text: "/"}, {Key: "name"}}}
	return o.Exports.SubmitForKey(ctx, req, o.Language, o.Key.ID)
}

type exportID struct {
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

func exportStatus(_ context.Context, o Scope, in exportID) (any, error) {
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
		if v.AuthorID != "" && !o.Key.Allows(v.AuthorID) {
			return result{}, library.ErrNotFound
		}
		for _, author := range v.Authors {
			if !o.Key.Allows(author.ID) {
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
