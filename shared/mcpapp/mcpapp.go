// Package mcpapp opens Data Apps inside a chat app, over MCP Apps
// (io.modelcontextprotocol/ui): a tool that opens one, and the page the chat
// app then shows, which reads the Data App with the server's ops.
//
// The page is anfra's own and trusted. The Data App isn't, so it never runs as
// the page: whatever does can call the server's tools. The page mounts it in
// the SDK's sandboxed frame.
//
// The package knows nothing of where Data Apps are kept or of who may open
// them: a host supplies both, as a Source.
package mcpapp

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/holistics/anfra/shared/apikit"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/appstep"
	"github.com/holistics/anfra/shared/apptracing"
	"github.com/holistics/anfra/shared/httpkit"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/repoformat"
	"github.com/holistics/anfra/shared/requestid"
)

const (
	pageURI      = "ui://anfra/data-app.html"
	pageMIMEType = "text/html;profile=mcp-app"
)

// PageOps are the ops the page calls, which the host lets it
// (apikit.MCP.PageOps).
var PageOps = []string{"core.apps.get", "core.show", "core.query"}

// sdkOrigins are where the SDK lets any Data App load from
// (web/sdk/src/host/policy.ts). The chat app's own policy applies around the
// page, so the page has to declare them there too.
var sdkOrigins = []string{
	"https://cdnjs.cloudflare.com", "https://cdn.jsdelivr.net",
	"https://fonts.googleapis.com", "https://fonts.gstatic.com",
}

var (
	ns           = apperr.DefineNamespace("mcpapp")
	openStep     = appstep.Define(ns, "open_data_app")
	readPageStep = appstep.Define(ns, "read_page")
)

// Source is the Data Apps one caller may open. A path is a definition's path
// in its repo, such as apps/sales.html.
type Source interface {
	// Read is the Data App at path. It fails with apperr.NotFound when there is
	// none, and also when the caller may not open it, so that they can't tell.
	Read(ctx context.Context, path string) (DataApp, error)
	// Paths are the Data Apps the caller may open.
	Paths(ctx context.Context) ([]string, error)
	// AllowedOrigins are the origins Data Apps may load from beside the SDK's own.
	AllowedOrigins(ctx context.Context) ([]string, error)
}

// DataApp is a Data App as its reader gets it.
type DataApp struct {
	Definition []byte
	Reader     Reader
	// Link opens it in a browser. Empty when it has none.
	Link string
}

// Reader is who reads a Data App, in the shape the SDK provisions one with
// (User in web/sdk).
type Reader struct {
	ID          int         `json:"id"`
	Name        string      `json:"name"`
	Email       string      `json:"email"`
	Role        string      `json:"role"`
	Timezone    string      `json:"timezone"`
	Permissions Permissions `json:"permissions"`
}

type Permissions struct {
	CanViewGeneratedSQL bool `json:"canViewGeneratedSql"`
	CanExportData       bool `json:"canExportData"`
}

// Tools are the Data App tool and its page, for one caller.
type Tools struct {
	// Codes are what the server serves, for a tool that fails.
	Codes httpkit.Codes
	// Page is the page's HTML, one self-contained file. It must be of the same
	// release as this package.
	Page   []byte
	Source Source
}

// opened is what the page starts from. It is in the result's structured content,
// since chat apps drop or filter a result's _meta. A chat app may show it to
// the model, so no definition is in it.
type opened struct {
	App          string   `json:"app"`
	Title        string   `json:"title"`
	Reader       Reader   `json:"reader"`
	AllowOrigins []string `json:"allow_origins"`
}

// AddTo adds the tool and the page to s. It reads no Data App: a stateless
// host calls it for every request.
func (t Tools) AddTo(s *mcp.Server) {
	s.AddResource(&mcp.Resource{URI: pageURI, Name: "data_app", MIMEType: pageMIMEType}, t.readPage)

	input := map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"app"},
		"properties": map[string]any{"app": map[string]any{
			"type": "string", "description": "the Data App's path in the repo, such as apps/sales.html",
		}},
	}
	s.AddTool(&mcp.Tool{
		Name: "open_data_app",
		Description: "Show the user a Data App, which is an interactive dashboard or report from the repo, in the chat. " +
			"Use it when they ask to see or open one. " +
			"If you don't know its path, call core.apps.list first.",
		InputSchema: input,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
		Meta:        mcp.Meta{"ui": map[string]any{"resourceUri": pageURI, "visibility": []string{"model"}}},
	}, t.tool(openStep, t.open))
}

// tool is a tool that takes a Data App's path, and answers text for the model
// and a value for the page. The two differ, so that no definition is put in
// the model's context.
func (t Tools) tool(step appstep.Def, answer func(ctx context.Context, path string) (string, any, error)) mcp.ToolHandler {
	run := func(ctx context.Context, arguments []byte) (_ *mcp.CallToolResult, err error) {
		ctx, span := apptracing.Start(ctx, step)
		defer span.End(&err)
		var in struct {
			App string `json:"app"`
		}
		if err := jsonkit.Unmarshal(arguments, &in); err != nil {
			return nil, apperr.Encapsulate(err, apperr.InvalidRequest, "The arguments are not valid.")
		}
		text, v, err := answer(ctx, in.App)
		if err != nil {
			return nil, err
		}
		b, err := jsonkit.Marshal(v)
		if err != nil {
			return nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}, StructuredContent: jsontext.Value(b)}, nil
	}
	return func(ctx context.Context, call *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		res, err := run(ctx, call.Params.Arguments)
		if err != nil {
			return apikit.ToolError(ctx, t.Codes, err)
		}
		return res, nil
	}
}

func (t Tools) open(ctx context.Context, path string) (string, any, error) {
	app, err := t.dataApp(ctx, path)
	if err != nil {
		return "", nil, err
	}
	origins, err := t.Source.AllowedOrigins(ctx)
	if err != nil {
		return "", nil, err
	}
	title := repoformat.AppLabel(path, app.Definition)
	return openedText(path, title, app), opened{App: path, Title: title, Reader: app.Reader, AllowOrigins: origins}, nil
}

// openedText is what the model is told. It doesn't say that the Data App is
// open: a chat app may show nothing, and the server can't know.
func openedText(path, title string, app DataApp) string {
	text := fmt.Sprintf("The Data App %q (%s) is ready.", title, path)
	if app.Link != "" {
		text += " If the user can't see it in the chat, give them this link: " + app.Link
	}
	// The page sends the context, and not every chat app passes it on.
	text += "\nYou can't see what it shows, but it may give you its filters and queries as context. If the user asks about what's on screen and you have no such context, ask which filters they set."
	datasets, listed := repoformat.AppDatasetList(app.Definition)
	switch {
	case len(datasets) > 0:
		text += " To answer questions about its numbers, query its datasets: " + strings.Join(datasets, ", ") + "."
	case !listed:
		text += ` Its queries will fail, because it doesn't list the datasets it uses. ` +
			`To fix that, add <meta name="anfra-datasets" content="..."> to its <head>, with the datasets' names separated by spaces.`
	}
	return text
}

// dataApp is the Data App at path. When there is none, the error lists those
// there are, so the model can correct itself.
func (t Tools) dataApp(ctx context.Context, path string) (DataApp, error) {
	app, err := t.Source.Read(ctx, path)
	if !errors.Is(err, apperr.NotFound) {
		return app, err
	}
	paths, listErr := t.Source.Paths(ctx)
	if listErr != nil {
		return DataApp{}, listErr
	}
	return DataApp{}, NotFound(err, path, paths)
}

// NotFound is err, a not_found for path, saying which Data Apps the caller may
// open instead.
func NotFound(err error, path string, paths []string) error {
	message := fmt.Sprintf("There's no Data App at %q.", path)
	if len(paths) == 0 {
		message += " There are no Data Apps to open."
	} else {
		message += " Use one of these paths: " + strings.Join(paths, ", ") + "."
	}
	return apperr.Encapsulate(err, apperr.NotFound, message)
}

func (t Tools) readPage(ctx context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	origins, err := t.pageOrigins(ctx)
	if err != nil {
		return nil, &jsonrpc.Error{
			Code: jsonrpc.CodeInternalError, Message: t.Codes.Render(err, requestid.From(ctx)).Message,
		}
	}
	return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
		URI: pageURI, MIMEType: pageMIMEType, Text: string(t.Page),
		Meta: mcp.Meta{"ui": map[string]any{
			"csp":           map[string]any{"resourceDomains": origins, "connectDomains": origins},
			"prefersBorder": true,
		}},
	}}}, nil
}

func (t Tools) pageOrigins(ctx context.Context) (_ []string, err error) {
	ctx, span := apptracing.Start(ctx, readPageStep)
	defer span.End(&err)
	allowed, err := t.Source.AllowedOrigins(ctx)
	if err != nil {
		return nil, err
	}
	return slices.Concat(sdkOrigins, allowed), nil
}
