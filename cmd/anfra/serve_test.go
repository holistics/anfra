package main

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/holistics/anfra/internal/app"
	"github.com/holistics/anfra/internal/appserve"
	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/command/status"
	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/internal/envflag"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/exports"
	"github.com/holistics/anfra/internal/meta"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/apikit"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/mcpapp"
	"github.com/holistics/anfra/shared/routine"
)

var serverAddr = &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 7878}

// handler is the server's handler for a repo, with no sidecars connected.
func handler(t *testing.T) (http.Handler, repo.Local) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	r := repo.Resolve(t.TempDir())
	cc := command.CommandContext{Repo: r.Repo(), AllowLocalRepo: true, DataPerms: dataperm.Ungoverned(),
		Server: &command.ServerInfo{URL: "http://127.0.0.1:7878", InstanceID: "i-1", Version: "dev"}}
	return serveHandler(serveConfig{logger: slog.New(slog.DiscardHandler), repo: r, context: cc, addr: serverAddr, serveMCP: true}), r
}

func do(h http.Handler, method, path, body string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "127.0.0.1:7878"
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		if headers[i] == "Host" {
			req.Host = headers[i+1]
			continue
		}
		req.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestServeRoutes(t *testing.T) {
	h, r := handler(t)
	for _, tc := range []struct {
		name, method, path, body string
		headers                  []string
		status                   int
		contains                 string
	}{
		{"an op", http.MethodPost, "/api/core.version", `{}`, nil, 200, `"version"`},
		{"an op's verdict, in its answer", http.MethodPost, "/api/core.status", `{}`, nil, 200, `"state":"not_running"`},
		{"an invalid input", http.MethodPost, "/api/core.query.compile", `{}`, nil, 400, `"invalid_request"`},
		{"no such op", http.MethodPost, "/api/core.nope", `{}`, nil, 404, `"not_found"`},
		{"not a POST", http.MethodGet, "/api/core.version", ``, nil, 400, `Every operation is a POST`},
		{"no /call", http.MethodPost, "/call", `{"command":"version"}`, nil, 404, ``},
		{"the contract", http.MethodGet, "/api/openapi.json", ``, nil, 200, `"/core.query"`},
		{"the index", http.MethodGet, "/api/ops", ``, nil, 200, `{"groups":[{"name":"core","summary":"anfra core's commands`},
		{"a group", http.MethodGet, "/api/ops?group=core", ``, nil, 200, `"name":"core.query.compile"`},
		{"an op's usage", http.MethodGet, "/api/ops/core.query", ``, nil, 200, `"input":{`},
		{"MCP", http.MethodPost, "/mcp",
			`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`,
			[]string{"Accept", "application/json, text/event-stream"}, 200, `"serverInfo":{"name":"anfra"`},
		{"health says who it is", http.MethodGet, "/health", ``, nil, 200, `"repo_id":"` + r.ID + `","instance_id":"i-1"`},
		// The guards.
		{"another host: DNS rebinding", http.MethodPost, "/api/core.version", `{}`, []string{"Host", "evil.example:7878"}, 400, `only accepts requests addressed to`},
		{"localhost is this host", http.MethodPost, "/api/core.version", `{}`, []string{"Host", "localhost:7878"}, 200, `"version"`},
		{"a cross-site page", http.MethodPost, "/api/core.version", `{}`, []string{"Sec-Fetch-Site", "cross-site"}, 400, `Cross-origin`},
		{"a form's body", http.MethodPost, "/api/core.version", `{}`, []string{"Content-Type", "text/plain"}, 400, `application/json`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := do(h, tc.method, tc.path, tc.body, tc.headers...)
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.contains) {
				t.Errorf("got %d %s, want %d containing %s", w.Code, w.Body, tc.status, tc.contains)
			}
		})
	}
}

// status reports where the server is, when it runs in one.
func TestStatusReportsTheRepoAndServer(t *testing.T) {
	h, r := handler(t)
	var got status.StatusResult
	if err := jsonkit.UnmarshalRead(do(h, http.MethodPost, "/api/core.status", `{}`).Body, &got); err != nil {
		t.Fatal(err)
	}
	if got.Server.URL != "http://127.0.0.1:7878" || got.Server.InstanceID != "i-1" || got.Server.Version != "dev" {
		t.Errorf("status = %+v, want the server's URL, instance and version", got)
	}
	if got.Repo.ID != r.ID || got.Repo.Logs != filepath.Join(r.LogsDir(), "anfra.log") {
		t.Errorf("status = %+v, want the repo's id and log file", got)
	}
}

// The CLI uses a server only when the runtime file names one that answers as
// that server: after a crash, the port may be another's.
func TestFindServer(t *testing.T) {
	h, r := handler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()
	ctx := context.Background()

	if _, ok := findServer(ctx, r); ok {
		t.Fatal("found a server with no runtime file")
	}
	write := func(instance string) {
		t.Helper()
		if err := writeRuntime(r, runtimeFile{URL: srv.URL, RepoID: r.ID, RepoDir: r.Dir, InstanceID: instance}); err != nil {
			t.Fatal(err)
		}
	}
	write("i-1")
	if f, ok := findServer(ctx, r); !ok || f.URL != srv.URL {
		t.Errorf("did not find the server its runtime file names: %+v, %v", f, ok)
	}
	write("i-old") // a stale file: a new server holds the port
	if _, ok := findServer(ctx, r); ok {
		t.Error("used a server whose instance is not the one recorded")
	}
	srv.Close()
	write("i-1") // a dead server
	if _, ok := findServer(ctx, r); ok {
		t.Error("used a server that does not answer")
	}

	removeRuntime(r, "i-other")
	if _, ok := readRuntime(runtimePath(r)); !ok {
		t.Error("removed another instance's runtime file")
	}
	removeRuntime(r, "i-1")
	if _, ok := readRuntime(runtimePath(r)); ok {
		t.Error("did not remove its own runtime file")
	}
}

// Every repo's running server is listed, for `anfra update` to name: only those
// that answer.
func TestRunningServers(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	h, r := handler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()
	if err := writeRuntime(r, runtimeFile{URL: srv.URL, RepoID: r.ID, RepoDir: r.Dir, InstanceID: "i-1", Version: "0.1.0"}); err != nil {
		t.Fatal(err)
	}
	dead := repo.Resolve(t.TempDir())
	if err := writeRuntime(dead, runtimeFile{URL: "http://127.0.0.1:1", RepoID: dead.ID, RepoDir: dead.Dir, InstanceID: "i-2"}); err != nil {
		t.Fatal(err)
	}
	if got := runningServers(context.Background()); len(got) != 1 || got[0].RepoDir != r.Dir || got[0].Version != "0.1.0" {
		t.Errorf("running servers = %+v, want the one that answers", got)
	}
}

// A server of another version is warned of, saying whether the command runs on
// it; one of this version, not at all.
func TestWarnIfOtherVersion(t *testing.T) {
	var out strings.Builder
	warnIfOtherVersion(&out, runtimeFile{Version: meta.Version}, true)
	if out.Len() != 0 {
		t.Errorf("warned of a server of this version: %q", out.String())
	}
	for forwarded, want := range map[bool]string{
		true:  "This command runs on `anfra serve` 0.13.3, still running for this repo. Restart it to run " + meta.Version + ".",
		false: "`anfra serve` 0.13.3 is still running for this repo. Restart it to run " + meta.Version + ".",
	} {
		out.Reset()
		warnIfOtherVersion(&out, runtimeFile{Version: "0.13.3"}, forwarded)
		if got := out.String(); !strings.HasPrefix(got, "---\nwarning:\n  code: server_version_mismatch\n") ||
			!strings.Contains(got, want) {
			t.Errorf("forwarded=%v: warning =\n%s", forwarded, got)
		}
	}
}

// While the repo's server runs, a command is forwarded to it, except a CLI-local
// one, which the CLI answers itself; both warn of a server of another version.
func TestInvokeForwardsAllButCLILocal(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	h, r := handler(t)
	var mu sync.Mutex
	var ops []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/api/") {
			mu.Lock()
			ops = append(ops, strings.TrimPrefix(req.URL.Path, "/api/"))
			mu.Unlock()
		}
		h.ServeHTTP(w, req)
	}))
	defer srv.Close()
	if err := writeRuntime(r, runtimeFile{URL: srv.URL, RepoID: r.ID, RepoDir: r.Dir, InstanceID: "i-1", Version: "0.0.1"}); err != nil {
		t.Fatal(err)
	}
	t.Chdir(r.Dir)

	warned := map[string]string{}
	for _, name := range []string{"version", "status"} {
		c, ok := app.Find(name)
		if !ok {
			t.Fatalf("no command %s", name)
		}
		warned[name] = captureStderr(t, func() {
			if _, err := invoke(context.Background(), c, map[string]any{}); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		})
	}
	if len(ops) != 1 || ops[0] != "core.status" {
		t.Errorf("forwarded %v, want only core.status", ops)
	}
	if !strings.Contains(warned["version"], "`anfra serve` 0.0.1 is still running for this repo.") {
		t.Errorf("version warned:\n%s", warned["version"])
	}
	if !strings.Contains(warned["status"], "This command runs on `anfra serve` 0.0.1") {
		t.Errorf("status warned:\n%s", warned["status"])
	}
}

// A server that runs only governed queries would refuse the repo's owner their
// SQL, so the CLI runs every command itself; one without Data Apps doesn't serve
// the commands that list and read them, so it runs those.
func TestInvokeRunsHereWhatTheServerDoesNot(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	h, r := handler(t)
	var mu sync.Mutex
	var ops []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/api/") {
			mu.Lock()
			ops = append(ops, strings.TrimPrefix(req.URL.Path, "/api/"))
			mu.Unlock()
		}
		h.ServeHTTP(w, req)
	}))
	defer srv.Close()
	t.Chdir(r.Dir)

	for _, tc := range []struct {
		config  runtimeConfig
		command string
	}{
		{runtimeConfig{RestrictTo: usingDatasets}, "status"},
		{runtimeConfig{NoApps: true}, "apps.list"},
	} {
		f := runtimeFile{URL: srv.URL, RepoID: r.ID, RepoDir: r.Dir, InstanceID: "i-1", Version: meta.Version, Config: tc.config}
		if err := writeRuntime(r, f); err != nil {
			t.Fatal(err)
		}
		c, ok := app.Find(tc.command)
		if !ok {
			t.Fatalf("no command %s", tc.command)
		}
		if _, err := invoke(context.Background(), c, map[string]any{}); err != nil {
			t.Fatalf("%s: %v", tc.command, err)
		}
	}
	if len(ops) != 0 {
		t.Errorf("forwarded %v, want none", ops)
	}
}

// captureStderr is what fn writes to os.Stderr.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = stderr }()
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	fn()
	w.Close()
	return <-done
}

// The default address moves aside for another repo's server; an explicit one
// does not, and says whose server holds it.
func TestListen(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	other := repo.Resolve(t.TempDir())
	if err := writeRuntime(other, runtimeFile{URL: "http://" + taken.Addr().String(), RepoID: other.ID, RepoDir: other.Dir}); err != nil {
		t.Fatal(err)
	}
	me := repo.Resolve(t.TempDir())

	_, err = listen(me, taken.Addr().String())
	if err == nil || !strings.Contains(err.Error(), other.Dir) {
		t.Errorf("an explicit taken address: got %v, want an error naming %s", err, other.Dir)
	}
	ln, err := listen(me, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
}

func TestStopWhenIdle(t *testing.T) {
	g := routine.NewGroup("test", slog.New(slog.DiscardHandler))
	defer g.Stop(context.Background()) //nolint:errcheck // a test's cleanup
	stopped := make(chan struct{})
	var once sync.Once
	h := stopWhenIdle(g, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }),
		40*time.Millisecond, func() { once.Do(func() { close(stopped) }) })
	g.Start(context.Background())
	do(h, http.MethodGet, "/", "")
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("an idle server did not stop")
	}
}

// The Data Apps are served beside the core API, behind the same guards; with --no-apps, their
// routes do not exist.
func TestServeApps(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	r := repo.Resolve(t.TempDir())
	cc := command.CommandContext{Repo: r.Repo(), AllowLocalRepo: true, DataPerms: dataperm.Ungoverned()}
	apps := appserve.New(appserve.Options{RepoDir: r.Dir})
	h := serveHandler(serveConfig{logger: slog.New(slog.DiscardHandler), repo: r, context: cc, addr: serverAddr, apps: apps})

	if w := do(h, http.MethodGet, "/appserve/apps", ""); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Errorf("the Data App tree: %d %q", w.Code, w.Body)
	}
	if w := do(h, http.MethodGet, "/apps/sales", ""); w.Header().Get("Content-Security-Policy") != "frame-ancestors 'none'" {
		t.Errorf("a page, from appserve: %d %v", w.Code, w.Header())
	}
	if w := do(h, http.MethodPost, "/api/core.version", `{}`); w.Code != http.StatusOK {
		t.Errorf("the core API beside it: %d", w.Code)
	}
	if w := do(h, http.MethodPost, "/mcp", `{}`); w.Code != http.StatusNotFound {
		t.Errorf("with --no-mcp, /mcp: %d", w.Code)
	}
	if err := os.MkdirAll(filepath.Join(r.Dir, "apps"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, "apps", "sales.html"), []byte(`<meta name="anfra-datasets" content="sales">`), 0o600); err != nil {
		t.Fatal(err)
	}
	if w := do(h, http.MethodPost, "/api/core.query", `{"query": "x", "dataset": "hr", "call_origin": {"data_app": {"id": "apps/sales.html"}}}`); w.Code != http.StatusForbidden ||
		!strings.Contains(w.Body.String(), `"dataset_not_listed_in_app"`) {
		t.Errorf("a Data App's query on a dataset it doesn't list: %d %s", w.Code, w.Body)
	}
	if w := do(h, http.MethodGet, "/appserve/apps", "", "Host", "evil.example"); w.Code != http.StatusBadRequest {
		t.Errorf("another host: %d, want the guard's refusal", w.Code)
	}

	without := serveHandler(serveConfig{logger: slog.New(slog.DiscardHandler), repo: r, context: cc, addr: serverAddr})
	for _, path := range []string{"/apps/sales", "/appserve/apps"} {
		if w := do(without, http.MethodGet, path, ""); w.Code != http.StatusNotFound {
			t.Errorf("with --no-apps, %s: %d", path, w.Code)
		}
	}
	for _, name := range dataAppOps {
		path := "/api/" + command.OpName(name)
		if w := do(without, http.MethodPost, path, `{"app": "apps/sales.html"}`); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "anfra-datasets") {
			t.Errorf("with --no-apps, %s: %d %s", path, w.Code, w.Body)
		}
	}
}

// Over MCP, the Data Apps' tools are served beside the ops, unless there are no Data Apps to
// open or no page to show them in. A restricted server serves them too, and holds the page's
// calls to the same limits.
func TestServeChatApps(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	r := repo.Resolve(t.TempDir())
	if err := os.MkdirAll(filepath.Join(r.Dir, "apps"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, "apps", "sales.html"), []byte(`<title>Sales</title><meta name="anfra-datasets" content="sales finance">`), 0o600); err != nil {
		t.Fatal(err)
	}
	page := fstest.MapFS{"mcp-app.html": {Data: []byte("the page")}}
	served := newDataAppDatasets(anfranode.ShowRepo{Datasets: []anfranode.ShowDataset{{Fqn: "sales", Name: "sales"}, {Fqn: "finance", Name: "finance"}}},
		anfranode.ShowRepo{}, [][]string{{"sales"}})
	for _, tc := range []struct {
		name       string
		apps       *appserve.Server
		restrictTo restriction
		served     *dataAppDatasets
		tools      bool
		// refused is the code a query from the page fails with.
		query, refused string
	}{
		{name: "everything", apps: appserve.New(appserve.Options{RepoDir: r.Dir, Frontend: page}), tools: true,
			query: `{"query": "x", "dataset": "hr"`, refused: "dataset_not_listed_in_app"},
		{name: "--no-apps"},
		{name: "no page built", apps: appserve.New(appserve.Options{RepoDir: r.Dir, Frontend: fstest.MapFS{}})},
		{name: "using-datasets", apps: appserve.New(appserve.Options{RepoDir: r.Dir, Frontend: page}), restrictTo: usingDatasets, tools: true,
			query: `{"query": "select 1", "lang": "sql", "data_source": "db"`, refused: "dataset_not_listed_in_app"},
		{name: "using-data-app-datasets", apps: appserve.New(appserve.Options{RepoDir: r.Dir, Frontend: page}), restrictTo: usingDataAppDatasets, served: served, tools: true,
			query: `{"query": "x", "dataset": "finance"`, refused: "dataset_not_served"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cc := command.CommandContext{Repo: r.Repo(), DataApps: appserve.DataApps{RepoDir: r.Dir}, AllowLocalRepo: true, DataPerms: dataperm.Ungoverned()}
			srv := httptest.NewServer(serveHandler(serveConfig{logger: slog.New(slog.DiscardHandler), repo: r, context: cc, addr: serverAddr,
				serveMCP: true, siteURL: "https://anfra.example.com", apps: tc.apps, restrictTo: tc.restrictTo, served: tc.served}))
			defer srv.Close()
			s, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).
				Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			call := func(tool, input string) (string, bool) {
				t.Helper()
				res, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: jsontext.Value(input)})
				if err != nil {
					t.Fatalf("%s: %v", tool, err)
				}
				return res.Content[0].(*mcp.TextContent).Text, res.IsError
			}

			list, err := s.ListTools(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			has := func(name string) bool {
				return slices.ContainsFunc(list.Tools, func(tool *mcp.Tool) bool { return tool.Name == name })
			}
			if has("open_data_app") != tc.tools {
				t.Fatalf("the Data App tool: served %v, want %v", !tc.tools, tc.tools)
			}
			for _, name := range dataAppOps {
				if has(command.OpName(name)) != (tc.apps != nil) {
					t.Errorf("%s: served %v, want %v", name, tc.apps == nil, tc.apps != nil)
				}
			}
			if !tc.tools {
				return
			}
			for _, op := range mcpapp.PageOps {
				if !has(op) {
					t.Errorf("the page can't call %s", op)
				}
			}
			if text, failed := call("core.apps.get", `{"app": "apps/sales.html"}`); failed || !strings.Contains(text, `"title":"Sales"`) {
				t.Errorf("the model can't read the Data App: %s", text)
			}
			if text, failed := call("core.apps.list", `{}`); failed || !strings.Contains(text, `"path":"apps/sales.html"`) {
				t.Errorf("the model can't find the Data App: %s", text)
			}
			if text, failed := call("open_data_app", `{"app": "apps/sales.html"}`); failed || !strings.Contains(text, "https://anfra.example.com/apps/sales\n") {
				t.Errorf("the link isn't where callers reach the server: %s", text)
			}
			if text, failed := call("core.query", tc.query+`, "call_origin": {"data_app": {"id": "apps/sales.html"}}}`); !failed || !strings.Contains(text, tc.refused) {
				t.Errorf("a query the page may not run: %s, want %s", text, tc.refused)
			}
		})
	}
}

// Everything is served unless turned off.
func TestServeFlags(t *testing.T) {
	cases := []struct {
		args []string
		want serveOptions
	}{
		{nil, serveOptions{}},
		{[]string{"--no-mcp", "--no-apps", "--no-watch"}, serveOptions{noMCP: true, noApps: true, noWatch: true}},
		{[]string{"--restrict-to", "using-datasets"}, serveOptions{restrictTo: usingDatasets}},
	}
	for _, c := range cases {
		cmd := newServeCmd()
		if err := cmd.ParseFlags(c.args); err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		var got serveOptions
		got.noMCP, _ = cmd.Flags().GetBool("no-mcp")
		got.noApps, _ = cmd.Flags().GetBool("no-apps")
		got.noWatch, _ = cmd.Flags().GetBool("no-watch")
		var err error
		if got.restrictTo, err = restrictTo(cmd.Flags()); err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		if got != c.want {
			t.Errorf("%v: %+v, want %+v", c.args, got, c.want)
		}
	}
}

// --restrict-to, given, wins over ANFRA_RESTRICT_TO, even empty; without it,
// the variable decides. A value neither knows is refused, naming where it came
// from.
func TestRestrictTo(t *testing.T) {
	for _, c := range []struct {
		env     string
		args    []string
		want    restriction
		refused string
	}{
		{"", nil, "", ""},
		{"using-datasets", nil, usingDatasets, ""},
		{"", []string{"--restrict-to=using-datasets"}, usingDatasets, ""},
		{"", []string{"--restrict-to=using-data-app-datasets"}, usingDataAppDatasets, ""},
		{"using-datasets", []string{"--restrict-to="}, "", ""},
		{"datasets", nil, "", `ANFRA_RESTRICT_TO must be using-datasets or using-data-app-datasets, not "datasets".`},
		{"", []string{"--restrict-to=datasets"}, "", `--restrict-to must be using-datasets or using-data-app-datasets, not "datasets".`},
	} {
		t.Setenv(restrictToEnv, c.env)
		cmd := newServeCmd()
		if err := cmd.ParseFlags(c.args); err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		got, err := restrictTo(cmd.Flags())
		if msg := errMessage(err); got != c.want || msg != c.refused {
			t.Errorf("%s=%q %v: %q, %q, want %q, %q", restrictToEnv, c.env, c.args, got, msg, c.want, c.refused)
		}
	}
}

// errMessage is err's message, as the reader sees it, "" for none.
func errMessage(err error) string {
	if e, ok := errors.AsType[*apperr.Error](err); ok {
		return e.Message
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

// A restricted server serves the ops its level's list names, those that
// exist, and none that deletes or overwrites: the unrestricted one serves them
// all.
func TestRestrictedOps(t *testing.T) {
	all := app.NewRegistry()
	served := &dataAppDatasets{models: map[string]bool{}, files: map[string]bool{}}
	for _, c := range []struct {
		to     restriction
		served *dataAppDatasets
		ops    []string
	}{
		{usingDatasets, nil, usingDatasetsOps},
		{usingDataAppDatasets, served, usingDataAppDatasetsOps},
	} {
		var want []string
		for _, name := range c.ops {
			o, ok := all.Lookup(command.OpName(name))
			if !ok {
				t.Errorf("%s lists %s, which isn't an op", c.to, name)
				continue
			}
			if o.Meta().Destructive {
				t.Errorf("%s lists %s, which may delete or overwrite", c.to, name)
				continue
			}
			want = append(want, command.OpName(name))
		}
		var got []string
		for _, o := range servedRegistry(all, c.to, false, c.served).Ops() {
			got = append(got, o.Meta().Name)
		}
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s serves %v, want %v", c.to, got, want)
		}
	}
	if slices.Contains(usingDataAppDatasetsOps, "validate") {
		t.Error("using-data-app-datasets serves validate, which shows problems in every file")
	}
	if slices.Contains(usingDatasetsOps, "search") || slices.Contains(usingDataAppDatasetsOps, "search") {
		t.Error("a restricted server serves search, which finds warehouse tables no dataset uses")
	}
}

// A server restricted to the Data Apps' datasets refuses a call naming another
// before the op runs, and lets one naming theirs through to the op.
func TestRestrictedToDataAppDatasets(t *testing.T) {
	served := newDataAppDatasets(anfranode.ShowRepo{Datasets: []anfranode.ShowDataset{
		{Fqn: "sales", Name: "sales", Models: []anfranode.ShowModel{{Fqn: "orders"}}},
		{Fqn: "finance", Name: "finance"},
	}}, anfranode.ShowRepo{}, [][]string{{"sales"}})
	reg := servedRegistry(app.NewRegistry(), usingDataAppDatasets, false, served)
	rt := app.NewRuntime()
	cc := command.CommandContext{DataPerms: dataperm.Governed(nil), AllowLocalRepo: true}
	for _, c := range []struct {
		op, input string
		refused   bool
	}{
		{"core.query", `{"query": "finance | count()", "dataset": "finance"}`, true},
		{"core.query", `{"query": "orders | count()", "dataset": "sales"}`, false},
		{"core.query.compile", `{"query": "x", "dataset": "finance"}`, true},
		{"core.query.export", `{"query": "x", "dataset": "finance"}`, true},
		{"core.query.validate", `{"query": "x", "dataset": "finance"}`, true},
		{"core.query.validate", `{"query": "select 1", "lang": "sql", "data_source": "db"}`, false},
		{"core.show", `{"fqn": "finance"}`, true},
		{"core.show", `{"fqn": "sales"}`, false},
		{"core.lineage", `{"targets": [{"parent": "finance"}]}`, true},
		{"core.lineage", `{"targets": [{"parent": "orders", "child": "amount"}]}`, false},
	} {
		o, ok := reg.Lookup(c.op)
		if !ok {
			t.Fatalf("%s: not served", c.op)
		}
		_, err := o.Invoke(context.Background(), rt, cc, []byte(c.input))
		if got := errors.Is(err, clierr.DatasetNotServed); got != c.refused {
			t.Errorf("%s %s: refused %v (%v), want %v", c.op, c.input, got, err, c.refused)
		}
	}
}

// show answers only the Data Apps' datasets, their models, and the problems in
// the files that define them.
func TestDataAppDatasetsTrim(t *testing.T) {
	full := anfranode.ShowRepo{Datasets: []anfranode.ShowDataset{
		{Fqn: "sales", Name: "sales", Location: &anfranode.ShowLocation{File: "datasets/sales.dataset.aml"},
			Models: []anfranode.ShowModel{{Fqn: "orders"}}},
		{Fqn: "finance", Name: "finance", Location: &anfranode.ShowLocation{File: "datasets/finance.dataset.aml"},
			Models: []anfranode.ShowModel{{Fqn: "ledger"}}},
	}}
	index := anfranode.ShowRepo{Models: []anfranode.ShowIndexEntry{
		{Fqn: "orders", Location: anfranode.ShowLocation{File: "models/orders.model.aml"}},
		{Fqn: "ledger", Location: anfranode.ShowLocation{File: "models/ledger.model.aml"}},
	}}
	d := newDataAppDatasets(full, index, [][]string{{"sales"}, {"nowhere"}})
	if d.apps != 1 || d.summary() != "sales (the datasets 1 Data App uses)" {
		t.Errorf("apps %d, summary %q", d.apps, d.summary())
	}
	got := d.trim(anfranode.ShowResult{
		Object: anfranode.ShowObject{Repo: &anfranode.ShowRepo{Datasets: full.Datasets, Models: index.Models, Digests: &anfranode.ShowDigests{Version: "1"}}},
		Diagnostics: []anfranode.CompileError{
			{FilePath: "models/orders.model.aml", Message: "kept"},
			{FilePath: "models/ledger.model.aml", Message: "dropped"},
			{Message: "dropped too"},
		},
	})
	if r := got.Object.Repo; len(r.Datasets) != 1 || r.Datasets[0].Fqn != "sales" || len(r.Models) != 1 || r.Models[0].Fqn != "orders" {
		t.Errorf("trimmed repo: %+v", r)
	}
	if got.Object.Repo.Digests != nil {
		t.Errorf("trimmed digests: %+v, want none", got.Object.Repo.Digests)
	}
	if len(got.Diagnostics) != 1 || got.Diagnostics[0].Message != "kept" {
		t.Errorf("trimmed diagnostics: %+v", got.Diagnostics)
	}
}

// The server holds a call from a Data App to the datasets its file lists, whatever the server is
// restricted to (internal/app's TestACallFromADataApp has the rule's cases).
func TestServeHoldsADataAppToItsFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "apps"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "apps", "board.html"), []byte(`<meta name="anfra-datasets" content="sales">`), 0o600); err != nil {
		t.Fatal(err)
	}
	served := newDataAppDatasets(anfranode.ShowRepo{Datasets: []anfranode.ShowDataset{{Fqn: "sales", Name: "sales"}, {Fqn: "hr", Name: "hr"}}},
		anfranode.ShowRepo{}, [][]string{{"sales", "hr"}})
	cc := command.CommandContext{DataPerms: dataperm.Ungoverned(), AllowLocalRepo: true, Repo: repo.Local{Dir: dir, ID: "r", ConfigDir: filepath.Join(dir, ".anfra")}.Repo()}
	for name, reg := range map[string]*apikit.Registry[command.CommandContext, command.CommandContext]{
		"unrestricted": servedRegistry(app.NewRegistry(), "", false, nil),
		"restricted":   servedRegistry(app.NewRegistry(), usingDataAppDatasets, false, served),
	} {
		for input, want := range map[string]error{
			`{"query": "x", "dataset": "hr", "call_origin": {"data_app": {"id": "apps/board.html"}}}`:    errcode.DatasetNotListedInApp,
			`{"query": "x", "dataset": "sales", "call_origin": {"data_app": {"id": "apps/board.html"}}}`: errcode.SidecarUnavailable, // let through, to an engine with no sidecar
			`{"query": "x", "dataset": "sales", "call_origin": {"data_app": {"id": "apps/gone.html"}}}`:  apperr.NotFound,
		} {
			o, _ := reg.Lookup("core.query")
			if _, err := o.Invoke(context.Background(), app.NewRuntime(), cc, []byte(input)); !errors.Is(err, want) {
				t.Errorf("%s: %s: %v, want %v", name, input, err, want)
			}
		}
	}
}

// Restricting to the Data Apps' datasets needs them served.
func TestCheckRestriction(t *testing.T) {
	err := serveOptions{restrictTo: usingDataAppDatasets, noApps: true}.checkRestriction()
	if want := "--restrict-to=using-data-app-datasets and --no-apps can't be used together, because with no Data Apps " +
		"served, the server would serve no datasets either."; errMessage(err) != want {
		t.Errorf("got %q", errMessage(err))
	}
	if err := (serveOptions{restrictTo: usingDatasets, noApps: true}).checkRestriction(); err != nil {
		t.Errorf("using-datasets with --no-apps: %v", err)
	}
}

// A request's base URL is the server's root as its caller reached it: the Host
// it sent, or ANFRA_SITE_URL behind a proxy.
func TestBaseURLOf(t *testing.T) {
	for _, tc := range []struct{ name, site, host, want string }{
		{"the Host the caller sent", "", "anfra.lan:7878", "http://anfra.lan:7878"},
		{"behind a proxy", "https://data.example.com/anfra", "10.0.0.5:7878", "https://data.example.com/anfra"},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/core.query.export", nil)
		req.Host = tc.host
		if got := baseURLOf(req, tc.site); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// An export's link, as a request's CommandContext makes it, is a plain GET on
// the server, past its guard, while it lives: a download saved under its name,
// in any script; resumable; never cached. One unknown here is not_found, as
// this server answers any error.
func TestExportLinks(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TMPDIR", t.TempDir())
	files := exports.New(time.Hour)
	defer files.Close()
	r := repo.Resolve(t.TempDir())
	cc := command.CommandContext{Repo: r.Repo(), AllowLocalRepo: true, DataPerms: dataperm.Ungoverned()}
	h := serveHandler(serveConfig{logger: slog.New(slog.DiscardHandler), repo: r, context: cc, addr: serverAddr, exportFiles: files})

	req := httptest.NewRequest(http.MethodPost, "/api/core.query.export", nil)
	req.Host = "127.0.0.1:7878"
	store := exports.Store{Files: files, ServedAt: baseURLOf(req, "") + exportsDownloadPath} // as serveHandler builds it
	e, err := store.Create(context.Background(), "Báo cáo.csv", "text/csv; charset=utf-8; header=present")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(e, "a,b\n1,2\n")
	link, _, err := e.Done(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rest, ok := strings.CutPrefix(link, "http://127.0.0.1:7878/exports/download/")
	token, name, _ := strings.Cut(rest, "/")
	if !ok || name != "B%C3%A1o%20c%C3%A1o.csv" {
		t.Fatalf("link = %s, want /exports/download/<token>/<the name, escaped>", link)
	}
	path := "/exports/download/" + token + "/" + name

	// The name after the token decides nothing: none, or another, serves the same file.
	for _, other := range []string{"/exports/download/" + token, "/exports/download/" + token + "/whatever.csv"} {
		if w := do(h, http.MethodGet, other, ""); w.Code != 200 || w.Body.String() != "a,b\n1,2\n" {
			t.Errorf("GET %s: %d %q", other, w.Code, w.Body)
		}
	}

	w := do(h, http.MethodGet, path, "")
	hd := w.Header()
	if w.Code != 200 || w.Body.String() != "a,b\n1,2\n" || hd.Get("Content-Type") != "text/csv; charset=utf-8; header=present" ||
		hd.Get("Content-Disposition") != `attachment; filename*=utf-8''B%C3%A1o%20c%C3%A1o.csv` || hd.Get("Cache-Control") != "no-store" {
		t.Errorf("GET the link: %d %q %v", w.Code, w.Body, hd)
	}
	if w := do(h, http.MethodGet, path, "", "Range", "bytes=4-"); w.Code != http.StatusPartialContent || w.Body.String() != "1,2\n" {
		t.Errorf("a resumed download: %d %q", w.Code, w.Body)
	}

	w = do(h, http.MethodGet, "/exports/download/nosuch/sales.csv", "")
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := jsonkit.Unmarshal(w.Body.Bytes(), &body); w.Code != http.StatusNotFound || err != nil || body.Error.Code != "not_found" {
		t.Errorf("an unknown link: %d %s, want 404 not_found", w.Code, w.Body)
	}
}

// ANFRA_SITE_URL is a URL a link can start with, or anfra serve refuses to
// start.
func TestSiteURL(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"", ""},
		{"https://data.example.com/", "https://data.example.com"},
		{" http://anfra.lan:7878/anfra ", "http://anfra.lan:7878/anfra"},
	} {
		t.Setenv("ANFRA_SITE_URL", tc.raw)
		if got, err := siteURL(); err != nil || got != tc.want {
			t.Errorf("%q: %q %v, want %q", tc.raw, got, err, tc.want)
		}
	}
	for _, bad := range []string{"data.example.com", "ftp://x", "https://", "https://x/?a=1"} {
		t.Setenv("ANFRA_SITE_URL", bad)
		if _, err := siteURL(); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestPoolSettingsFromEnv(t *testing.T) {
	t.Setenv(overridePoolEnvPrefix+"MAX_IDLE", " 2 ")
	if got, err := poolSettingsFromEnv(defaultPoolEnvPrefix); err != nil || got != (canalquery.PoolSettings{}) {
		t.Errorf("defaults: %+v %v, want none: only an override is set", got, err)
	}
	if got, err := poolSettingsFromEnv(overridePoolEnvPrefix); err != nil || got != (canalquery.PoolSettings{MaxIdle: 2}) {
		t.Errorf("overrides: %+v %v, want max idle 2", got, err)
	}
	t.Setenv(overridePoolEnvPrefix+"MAX_IDLE", "many")
	if _, err := poolSettingsFromEnv(overridePoolEnvPrefix); err == nil || !strings.Contains(err.Error(), overridePoolEnvPrefix+"MAX_IDLE must be") {
		t.Errorf("error %v, want one naming the variable", err)
	}
}

// A variable only 0.30.0 read is warned of, with what replaces it.
func TestWarnsOfRemovedPoolEnvs(t *testing.T) {
	t.Setenv("ANFRA_CONNECTION_POOL_IDLE_TIMEOUT", "10m")
	t.Setenv("ANFRA_CONNECTION_POOL_EVICTION_INTERVAL", "")
	var log strings.Builder
	warnRemovedPoolEnvs(slog.New(slog.NewTextHandler(&log, nil)))
	if got := log.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "ANFRA_CONNECTION_POOL_DEFAULT_IDLE_TIMEOUT_S") {
		t.Errorf("log %q, want one warning, naming the replacement", got)
	}
}

func TestRestartPolicyFromEnv(t *testing.T) {
	envs := []string{restartMaxAttemptsEnv, restartMaxDelayEnv, restartMaxWaitEnv}
	for _, env := range append(envs, envflag.SidecarRestartEnabled) {
		t.Setenv(env, "")
	}
	if got, err := restartPolicy(); err != nil || got != sidecar.DefaultRestartPolicy {
		t.Errorf("unset: %+v %v, want the defaults", got, err)
	}
	t.Setenv(restartMaxAttemptsEnv, "0")
	t.Setenv(restartMaxWaitEnv, " 0s ")
	want := sidecar.RestartPolicy{MaxDelay: sidecar.DefaultRestartPolicy.MaxDelay}
	if got, err := restartPolicy(); err != nil || got != want {
		t.Errorf("got %+v %v, want %+v", got, err, want)
	}
	t.Setenv(restartMaxAttemptsEnv, "5")
	t.Setenv(envflag.SidecarRestartEnabled, "0")
	if got, err := restartPolicy(); err != nil || got != (sidecar.RestartPolicy{}) {
		t.Errorf("turned off: %+v %v, want no restarts", got, err)
	}
	for _, env := range envs {
		t.Run(env, func(t *testing.T) {
			t.Setenv(env, "unlimited")
			if _, err := restartPolicy(); err == nil || !strings.Contains(err.Error(), env) {
				t.Errorf("error %v, want one naming %s", err, env)
			}
		})
	}
}

// An export is over before its file could look abandoned: the sweep removes
// any other process's file last written more than a link's life ago, and an
// export with a header row writes its file only at its end.
func TestExportsEndBeforeTheirLinksCouldLapse(t *testing.T) {
	o, ok := app.NewRegistry().Lookup("core.query.export")
	if !ok {
		t.Fatal("no core.query.export")
	}
	if timeout := o.Meta().Timeout; timeout >= exportLinkLife {
		t.Errorf("an export may run %s, as long as a link lives (%s): the sweep could remove one still being written", timeout, exportLinkLife)
	}
}
