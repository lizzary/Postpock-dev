package mcpserver

import (
	"context"

	"postpock/internal/ingest"
	"postpock/internal/library"
	"postpock/internal/tasks"
)

func importPosts(ctx context.Context, o Scope, in ingest.ImportRequest) (any, error) {
	if err := o.localPlatform(ctx, &in.PlatformID); err != nil {
		return nil, err
	}
	return o.Files.Import(ctx, in, o.Key.ID)
}

func importStatus(_ context.Context, o Scope, in taskID) (any, error) {
	for _, v := range o.Tasks.List() {
		if v.ID == in.TaskID && v.Type == "import" && v.OwnerID == o.Key.ID && o.Key.AllowsAuthor(v.DatabaseID, v.AuthorID) {
			return struct {
				TaskID  string               `json:"taskId"`
				State   string               `json:"state"`
				Done    int64                `json:"done"`
				Total   int64                `json:"total"`
				Result  tasks.Result         `json:"result,omitempty"`
				Imports []tasks.ImportResult `json:"imports,omitempty"`
				Error   string               `json:"error,omitempty"`
			}{v.ID, v.State, v.Done, v.Total, v.Result, v.Imports, v.Error}, nil
		}
	}
	return nil, library.ErrNotFound
}
