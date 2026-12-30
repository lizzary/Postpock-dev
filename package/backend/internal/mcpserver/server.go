// Package mcpserver adapts library operations to the MCP HTTP transport.
// A stateless session never carries one caller's tool list into another request.
package mcpserver

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"postpock/internal/access"
	"postpock/internal/exporting"
	"postpock/internal/ingest"
	"postpock/internal/library"
	"postpock/internal/store"
	"postpock/internal/tasks"
	"postpock/internal/workspace"
)

type Member struct {
	Library *library.Service
	Files   *ingest.Service
	Exports *exporting.Service
}

// Scope is valid until the workspace lease returned by Acquire is released.
type Scope struct {
	Member
	Members           []Member
	Owner             func(context.Context, string, string) (string, error)
	Key               access.Key
	Tasks             *tasks.Scheduler
	Language, BaseURL string
}

type Acquire func(context.Context) (Scope, func(), error)

type server struct {
	*mcp.Server
	key     access.Key
	acquire Acquire
	log     *slog.Logger
}

var schemas = mcp.NewSchemaCache()

func Handler(version string, key access.Key, acquire Acquire, log *slog.Logger, maxBody int64) http.Handler {
	impl := &mcp.Implementation{Name: "PostPock", Version: version}
	s := &server{
		Server: mcp.NewServer(impl, &mcp.ServerOptions{SchemaCache: schemas}),
		key:    key, acquire: acquire, log: log,
	}
	s.catalog()
	s.posts()
	add(s, "import_posts", "Import one or more local Markdown files and their referenced files as new posts. Use absolute paths on the PostPock computer. Poll get_import with the returned taskId.", access.PostCreate, importPosts)
	add(s, "get_import", "Check your Markdown import. Results follow the input order and contain a new postId or a failure reason.", access.PostCreate, importStatus)
	add(s, "search", "Search permitted platforms, authors and posts by keyword. Quotes group a phrase.", "search", searchLibrary)
	add(s, "export_posts", "Export files or Markdown posts with attachments in a ZIP. Poll get_export for the download URL.", access.Export, exportPosts)
	add(s, "get_export", "Check a ZIP export. Download the archive using the same Bearer key within 15 minutes of completion.", access.Export, exportStatus)
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s.Server },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, MaxRequestBodyBytes: maxBody, PropagateRequestCancellation: true})
}

func permitted(key access.Key, permission string) bool {
	if permission == "search" {
		return key.Can(access.PlatformRead) || key.Can(access.AuthorRead) || key.Can(access.PostRead)
	}
	return key.Can(permission)
}

func add[T any](s *server, name, description, permission string, run func(context.Context, Scope, T) (any, error)) {
	if !permitted(s.key, permission) {
		return
	}
	read := strings.HasSuffix(permission, ".read") || name == "search" || name == "get_export" || name == "get_import"
	tool := &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{
		ReadOnlyHint: read, DestructiveHint: new(strings.HasSuffix(permission, ".delete")), OpenWorldHint: new(name == "import_posts"),
	}}
	switch name {
	case "create_post":
		tool.InputSchema = createSchema
	case "update_post_content":
		tool.InputSchema = contentSchema
	}
	mcp.AddTool(s.Server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in T) (*mcp.CallToolResult, any, error) {
		// The caller may have spent time sending the body. Reacquire the
		// workspace and revalidate the key before touching the library.
		scope, release, err := s.acquire(ctx)
		if err != nil {
			return nil, nil, s.toolError(err)
		}
		defer release()
		if scope.Key.ID != s.key.ID || !permitted(scope.Key, permission) {
			return nil, nil, library.ErrNotFound
		}
		if err := scope.route(ctx, permission, in); err != nil {
			return nil, nil, s.toolError(err)
		}
		out, err := run(ctx, scope, in)
		if err != nil {
			return nil, nil, s.toolError(err)
		}
		return nil, out, nil
	})
}

// Never send SQLite, filesystem, credentials or raw request data over MCP.
func (s *server) toolError(err error) error {
	var field library.InvalidField
	var problems exporting.Problems
	switch {
	case errors.As(err, &field):
		return field
	case errors.Is(err, library.ErrNotFound), errors.Is(err, access.ErrUnauthorized):
		return library.ErrNotFound
	case errors.Is(err, store.ErrAuthorGrant):
		return store.ErrAuthorGrant
	case errors.Is(err, library.ErrConflict):
		return library.ErrConflict
	case errors.Is(err, library.ErrTooLarge):
		return library.ErrTooLarge
	case errors.Is(err, workspace.ErrSwitching), errors.Is(err, workspace.ErrBusy):
		return workspace.ErrBusy
	case errors.As(err, &problems):
		return library.InvalidField("template")
	case errors.Is(err, context.Canceled):
		return context.Canceled
	default:
		s.log.Error("MCP tool failed", "error", err)
		return errors.New("internal error")
	}
}
