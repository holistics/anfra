package apikit_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/holistics/anfra/shared/apikit"
)

// A page the client shows may call only the ops the host names: every other
// tool says it is the model's alone, since one that says nothing is open to
// both. A host's own tools are served beside them, made for the caller.
func TestMCPAppsTools(t *testing.T) {
	for _, stateless := range []bool{false, true} {
		t.Run(fmt.Sprintf("stateless=%v", stateless), func(t *testing.T) {
			reg := newRegistry()
			for _, name := range []string{"greetings.create", "greetings.replace"} {
				g := greet(name)
				g.MCP = true
				apikit.Register(reg, admission, g)
			}
			m := apikit.MCP[request]{
				Name: "test", Version: "1", Codes: codes, Stateless: stateless,
				Request: func(r *http.Request) (request, error) { return request{user: r.Header.Get("User")}, nil },
				PageOps: []string{"greetings.create"},
				AddTools: func(s *mcp.Server, _ *http.Request, r request) {
					s.AddTool(&mcp.Tool{Name: "show_page", InputSchema: map[string]any{"type": "object"}},
						func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
							return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "a page for " + r.user}}}, nil
						})
				},
			}
			srv := httptest.NewServer(m.Handler(runtime(), reg))
			defer srv.Close()
			ctx := context.Background()
			session, err := mcp.NewClient(&mcp.Implementation{Name: "client"}, nil).Connect(ctx,
				&mcp.StreamableClientTransport{Endpoint: srv.URL, HTTPClient: &http.Client{Transport: userHeader("ann")}, DisableStandaloneSSE: true}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()

			tools, err := session.ListTools(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]string{}
			for _, tool := range tools.Tools {
				ui, _ := tool.Meta["ui"].(map[string]any)
				got[tool.Name] = fmt.Sprint(ui["visibility"])
			}
			want := map[string]string{
				"greetings.create": "[model app]", "greetings.replace": "[model]",
				"list_operations": "[model]", "describe_operation": "[model]",
				"show_page": "<nil>", // the host's own to say
			}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("who may call each tool = %v, want %v", got, want)
			}

			res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "show_page", Arguments: map[string]any{}})
			if err != nil || res.IsError || text(res) != "a page for ann" {
				t.Errorf("the host's tool: %v %+v", err, res)
			}
		})
	}
}
