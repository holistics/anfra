package mcpapp_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/holistics/anfra/shared/apikit"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/httpkit"
	"github.com/holistics/anfra/shared/mcpapp"
)

var hostNS = apperr.DefineNamespace("mcpapp_test")

const (
	page  = "<!doctype html><title>the page</title>"
	sales = `<html><head><title>Sales &amp; more</title><meta name="anfra-datasets" content="sales orders"></head></html>`
)

// source is the Data Apps one user may open, by path.
type source struct {
	user    string
	apps    map[string]string
	origins []string
	link    string
	err     error // what every call fails with, when set
}

func (s source) Read(_ context.Context, path string) (mcpapp.DataApp, error) {
	if s.err != nil {
		return mcpapp.DataApp{}, s.err
	}
	definition, ok := s.apps[path]
	if !ok {
		return mcpapp.DataApp{}, apperr.NotFound
	}
	app := mcpapp.DataApp{Definition: []byte(definition), Reader: mcpapp.Reader{ID: 1, Name: s.user}}
	if s.link != "" {
		app.Link = s.link + path
	}
	return app, nil
}

func (s source) Paths(context.Context) ([]string, error) {
	paths := []string{}
	for p := range s.apps {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	return paths, s.err
}

func (s source) AllowedOrigins(context.Context) ([]string, error) { return s.origins, s.err }

// connect is a client of a server that serves src's Data Apps to whoever the
// client says it is.
func connect(t *testing.T, stateless bool, src source) *mcp.ClientSession {
	t.Helper()
	reg := apikit.NewRegistry[string, string](apikit.RegistryConfig[string, string]{Namespace: hostNS})
	codes := httpkit.Codes{Namespaces: []apperr.Namespace{hostNS}}
	srv := httptest.NewServer(apikit.MCP[string]{
		Name: "test", Version: "1", Codes: codes, Stateless: stateless, PageOps: mcpapp.PageOps,
		Request: func(r *http.Request) (string, error) { return r.Header.Get("User"), nil },
		AddTools: func(s *mcp.Server, _ *http.Request, user string) {
			src := src
			src.user = user
			mcpapp.Tools{Codes: codes, Page: []byte(page), Source: src}.AddTo(s)
		},
	}.Handler(apikit.NewRuntime(), reg))
	t.Cleanup(srv.Close)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "client"}, nil).Connect(t.Context(),
		&mcp.StreamableClientTransport{Endpoint: srv.URL, HTTPClient: &http.Client{Transport: as("ann")}, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

type as string

func (u as) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("User", string(u))
	return http.DefaultTransport.RoundTrip(r)
}

func call(t *testing.T, s *mcp.ClientSession, tool string, args map[string]any) (text string, v map[string]any, failed bool) {
	t.Helper()
	res, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	v, _ = res.StructuredContent.(map[string]any)
	return res.Content[0].(*mcp.TextContent).Text, v, res.IsError
}

// Opening a Data App: the model gets a tool that names the page, the chat app
// reads that page, and the page gets what it needs to show the Data App, for the
// caller of each request.
func TestOpenADataApp(t *testing.T) {
	for _, stateless := range []bool{false, true} {
		t.Run(fmt.Sprintf("stateless=%v", stateless), func(t *testing.T) {
			s := connect(t, stateless, source{
				apps: map[string]string{"apps/sales.html": sales}, origins: []string{"https://cdn.acme.com"}, link: "http://localhost:7878/",
			})
			tools, err := s.ListTools(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			ui := map[string]any{}
			for _, tool := range tools.Tools {
				ui[tool.Name] = tool.Meta["ui"]
			}
			if want := (map[string]any{"visibility": []any{"model"}, "resourceUri": "ui://anfra/data-app.html"}); !reflect.DeepEqual(ui["open_data_app"], want) {
				t.Errorf("open_data_app's ui = %v, want %v", ui["open_data_app"], want)
			}

			text, v, failed := call(t, s, "open_data_app", map[string]any{"app": "apps/sales.html"})
			if want := `The Data App "Sales & more" (apps/sales.html) is ready. ` +
				"If the user can't see it in the chat, give them this link: http://localhost:7878/apps/sales.html\n" +
				"You can't see what it shows, but it may give you its filters and queries as context. If the user asks about what's on screen and you have no such context, ask which filters they set. To answer questions about its numbers, query its datasets: orders, sales."; failed || text != want {
				t.Errorf("open_data_app says %q, want %q", text, want)
			}
			if _, ok := v["definition"]; ok || v["app"] != "apps/sales.html" || v["title"] != "Sales & more" ||
				v["reader"].(map[string]any)["name"] != "ann" || !reflect.DeepEqual(v["allow_origins"], []any{"https://cdn.acme.com"}) {
				t.Errorf("open_data_app = %v", v)
			}

			res, err := s.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "ui://anfra/data-app.html"})
			if err != nil {
				t.Fatal(err)
			}
			got := res.Contents[0]
			if got.Text != page || got.MIMEType != "text/html;profile=mcp-app" {
				t.Errorf("the page = %s %q", got.MIMEType, got.Text)
			}
			csp := got.Meta["ui"].(map[string]any)["csp"].(map[string]any)
			for _, k := range []string{"resourceDomains", "connectDomains"} {
				if o := csp[k].([]any); !slices.Contains(o, any("https://cdn.acme.com")) || !slices.Contains(o, any("https://cdn.jsdelivr.net")) {
					t.Errorf("%s = %v, want the SDK's origins and the host's", k, o)
				}
			}
		})
	}
}

// What the model is told when a Data App has no link, or lists no datasets.
func TestOpenedText(t *testing.T) {
	s := connect(t, false, source{apps: map[string]string{
		"apps/unlisted.html": "<title>Unlisted</title>",
		"apps/static.html":   `<title>Static</title><meta name="anfra-datasets" content="">`,
	}})
	text, _, _ := call(t, s, "open_data_app", map[string]any{"app": "apps/unlisted.html"})
	if strings.Contains(text, "link") || !strings.Contains(text, "Its queries will fail") || !strings.Contains(text, `<meta name="anfra-datasets"`) {
		t.Errorf("without a link or a list of datasets: %q", text)
	}
	text, _, _ = call(t, s, "open_data_app", map[string]any{"app": "apps/static.html"})
	if want := "The Data App \"Static\" (apps/static.html) is ready.\nYou can't see what it shows, but it may give you its filters and queries as context. If the user asks about what's on screen and you have no such context, ask which filters they set."; text != want {
		t.Errorf("that lists an empty one: %q, want %q", text, want)
	}
	// The page reads a list, never null.
	if _, v, _ := call(t, s, "open_data_app", map[string]any{"app": "apps/static.html"}); !reflect.DeepEqual(v["allow_origins"], []any{}) {
		t.Errorf("allow_origins = %v, want []", v["allow_origins"])
	}
}

// A path that is no Data App of the caller's is not_found, with those there
// are. Any other failure keeps its own code, and tells nothing of its cause.
func TestFailures(t *testing.T) {
	fails := func(src source, args map[string]any, code, message string) {
		t.Helper()
		text, v, failed := call(t, connect(t, false, src), "open_data_app", args)
		body, _ := v["error"].(map[string]any)
		if !failed || body["code"] != code || body["message"] != message {
			t.Errorf("%v = %v %v, want %s %q", args, failed, body, code, message)
		}
		if strings.Contains(text, "secret") {
			t.Errorf("the cause is in %q", text)
		}
	}
	two := source{apps: map[string]string{"apps/sales.html": sales, "apps/ops/usage.html": sales}}
	fails(two, map[string]any{"app": "sales"}, "not_found",
		`There's no Data App at "sales". Use one of these paths: apps/ops/usage.html, apps/sales.html.`)
	fails(source{}, map[string]any{"app": "apps/sales.html"}, "not_found",
		`There's no Data App at "apps/sales.html". There are no Data Apps to open.`)
	fails(two, map[string]any{"app": 1}, "invalid_request", "The arguments are not valid.")
	fails(source{err: errors.New("secret")}, map[string]any{"app": "apps/sales.html"},
		"internal_server_error", apperr.InternalServerError.Message())
	_, err := connect(t, false, source{err: errors.New("secret")}).ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "ui://anfra/data-app.html"})
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("the page, when the origins can't be read: %v", err)
	}
}

// The page declares the origins the SDK's own policy allows, which is defined
// in TypeScript.
func TestSDKOrigins(t *testing.T) {
	policy, err := os.ReadFile("../../web/sdk/src/host/policy.ts")
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, m := range regexp.MustCompile(`'(https://[^']+)'`).FindAllStringSubmatch(string(policy), -1) {
		want = append(want, m[1])
	}
	slices.Sort(want)
	res, err := connect(t, false, source{}).ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "ui://anfra/data-app.html"})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, o := range res.Contents[0].Meta["ui"].(map[string]any)["csp"].(map[string]any)["resourceDomains"].([]any) {
		got = append(got, o.(string))
	}
	slices.Sort(got)
	if !slices.Equal(got, slices.Compact(want)) {
		t.Errorf("the page declares %v, and the SDK allows %v", got, want)
	}
}
