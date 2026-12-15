package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/cloudapi"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/jsonkit"
)

func TestCloudapiInput(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	input := write("in.yml", "name: warehouse\nconnection:\n  host: db\n")
	conn := write("conn.json", `{"host": "db", "port": 5432}`)
	for _, tc := range []struct {
		name         string
		input        string
		raw, typed   []string
		stdin        string
		want, refuse string
	}{
		{name: "none", want: `{}`},
		{name: "raw is a string", raw: []string{"name=42"}, want: `{"name":"42"}`},
		{name: "typed is JSON", typed: []string{"limit=10", "on=true", "tags=[\"a\"]", "gone=null"}, want: `{"gone":null,"limit":10,"on":true,"tags":["a"]}`},
		{name: "typed falls back to a string", typed: []string{"name=warehouse"}, want: `{"name":"warehouse"}`},
		{name: "paths add objects", raw: []string{"connection.host=db"}, typed: []string{"connection.port=5432"}, want: `{"connection":{"host":"db","port":5432}}`},
		{name: "a file", typed: []string{"connection=@" + conn}, want: `{"connection":{"host":"db","port":5432}}`},
		{name: "stdin", typed: []string{"connection=@-"}, stdin: "host: db\n", want: `{"connection":{"host":"db"}}`},
		{name: "fields over --input", input: input, raw: []string{"connection.user=me"}, want: `{"connection":{"host":"db","user":"me"},"name":"warehouse"}`},
		{name: "--input from stdin", input: "-", stdin: `{"name": "w"}`, want: `{"name":"w"}`},
		{name: "stdin twice", input: "-", typed: []string{"connection=@-"}, refuse: "Only one value can come from stdin"},
		{name: "no value", raw: []string{"name"}, refuse: "<path>=<value>"},
		{name: "twice", raw: []string{"name=a"}, typed: []string{"name=b"}, refuse: "given twice"},
		{name: "through a non-object", input: input, raw: []string{"name.first=a"}, refuse: "name isn't an object"},
		{name: "empty name", raw: []string{"a..b=1"}, refuse: "empty name"},
		{name: "input not an object", input: "-", stdin: "[1]", refuse: "must be an object"},
		{name: "missing file", typed: []string{"x=@" + filepath.Join(dir, "nope")}, refuse: "Can't read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := cloudapiInput(tc.input, tc.raw, tc.typed, strings.NewReader(tc.stdin))
			if tc.refuse != "" {
				if err == nil || !strings.Contains(err.Error(), tc.refuse) {
					t.Fatalf("want a refusal with %q, got %s, %v", tc.refuse, got, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

// cloudapiServer is an org's server answering each request by its route,
// "<method> <path>[?<query>]", and not_found otherwise, recording the requests.
type cloudapiServer struct {
	*httptest.Server
	routes map[string]cloudapiAnswer
	calls  []cloudapiCall
}

type cloudapiAnswer struct {
	status int
	body   string
}

type cloudapiCall struct{ route, auth, body string }

func newCloudapiServer(t *testing.T, routes map[string]cloudapiAnswer) *cloudapiServer {
	t.Helper()
	s := &cloudapiServer{routes: routes}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		route := r.Method + " " + r.URL.RequestURI()
		s.calls = append(s.calls, cloudapiCall{route: route, auth: r.Header.Get("Authorization"), body: string(body)})
		a, ok := s.routes[route]
		if !ok {
			a = cloudapiAnswer{http.StatusNotFound, `{"error":{"code":"not_found","message":"Not found."}}`}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(a.status)
		_, _ = io.WriteString(w, a.body)
	}))
	t.Cleanup(s.Close)
	signed := func(_ context.Context, org cloudapi.Org) (func(*http.Request) error, error) {
		return func(r *http.Request) error { r.Header.Set("Authorization", "Bearer for-"+org.Slug); return nil }, nil
	}
	previous := cloudCredential
	cloudCredential = signed
	t.Cleanup(func() { cloudCredential = previous })
	return s
}

// requests are the routes the server was sent, in order.
func (s *cloudapiServer) requests() []string {
	out := make([]string, len(s.calls))
	for i, c := range s.calls {
		out[i] = c.route
	}
	return out
}

func runCloudapi(t *testing.T, stdin string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	t.Cleanup(resetOutput) // a run leaves its --jq and format behind
	cmd := newRootCmd()
	cmd.SetArgs(append([]string{"cloudapi"}, args...))
	var out, errOut bytes.Buffer
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	err = cmd.Execute()
	return out.String(), errOut.String(), err
}

func cloudapiTempHome(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("ANFRA_HOME", t.TempDir())
}

func TestCloudapiCallsAnOp(t *testing.T) {
	cloudapiTempHome(t)
	answer := cloudapiAnswer{http.StatusOK, `{"files":[{"path":"orders.aml","oid":"ab"}]}`}
	s := newCloudapiServer(t, map[string]cloudapiAnswer{
		"POST /api/o/acme/repos.list_files": answer,
		"POST /api/o/acme/repos.status":     {http.StatusOK, `{"limits":{"upload_blobs":100}}`},
	})
	org := s.URL + "/o/acme"

	out, _, err := runCloudapi(t, "", "repos.list_files", "--org", org, "-f", "revision=acme@91b2e4f")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.calls) != 1 || s.calls[0] != (cloudapiCall{route: "POST /api/o/acme/repos.list_files", auth: "Bearer for-acme", body: `{"revision":"acme@91b2e4f"}`}) {
		t.Fatalf("calls: %+v", s.calls)
	}
	if !strings.Contains(out, "files:\n  - path: orders.aml\n    oid: ab\n") {
		t.Fatalf("not the answer as YAML, in the server's order:\n%s", out)
	}

	out, _, err = runCloudapi(t, "", "repos.status", "--org", org, "--jq", ".limits.upload_blobs")
	if err != nil || out != "100\n" {
		t.Fatalf("--jq: %q, %v", out, err)
	}
}

func TestCloudapiServersError(t *testing.T) {
	cloudapiTempHome(t)
	s := newCloudapiServer(t, map[string]cloudapiAnswer{
		"POST /api/o/acme/repos.list_files": {http.StatusNotFound, `{"error":{"code":"not_found","message":"No revision acme@0000000."}}`},
	})
	_, _, err := runCloudapi(t, "", "repos.list_files", "--org", s.URL+"/o/acme", "-f", "revision=acme@0000000")
	if !cloudapi.IsCode(err, "not_found") || !strings.Contains(err.Error(), "No revision") {
		t.Fatalf("want the server's not_found, got %v", err)
	}
}

func TestCloudapiRefusesBeforeCalling(t *testing.T) {
	cloudapiTempHome(t)
	s := newCloudapiServer(t, map[string]cloudapiAnswer{
		"POST /api/o/acme/data_sources.delete": {http.StatusOK, `{}`},
	})
	org := s.URL + "/o/acme"
	for _, tc := range []struct {
		args       []string
		code, says string
	}{
		{args: []string{"Data-Sources"}, code: "validation_failed", says: "isn't the name of an op or a group"},
		{args: []string{"sessions.create"}, code: "validation_failed", says: "only from a browser"},
		{args: []string{"sessions.create", "--schema"}, code: "validation_failed", says: "only from a browser"},
		{args: []string{"data_sources", "--schema"}, code: "validation_failed", says: "describes an op"},
		{args: []string{"data_sources.delete", "-f", "name=old"}, code: "confirmation_required", says: "Pass --yes"},
		{args: []string{"data_sources.list", "--org", "bi.example.com"}, code: "validation_failed", says: "doesn't name an org"},
	} {
		args := append(slices.Clone(tc.args), "--non-interactive")
		if !slices.Contains(args, "--org") {
			args = append(args, "--org", org)
		}
		_, _, err := runCloudapi(t, "", args...)
		if err == nil || apperr.From(err).Code.String() != tc.code || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%v: want %s saying %q, got %v", tc.args, tc.code, tc.says, err)
		}
	}
	if len(s.calls) != 0 {
		t.Fatalf("refused, yet called: %v", s.requests())
	}

	// --yes runs it.
	if _, _, err := runCloudapi(t, "", "data_sources.delete", "-f", "name=old", "--yes", "--non-interactive", "--org", org); err != nil {
		t.Fatal(err)
	}
	if got := s.requests(); !slices.Equal(got, []string{"POST /api/o/acme/data_sources.delete"}) {
		t.Fatalf("calls: %v", got)
	}
}

// Without an op, cloudapi lists what the server lists to the caller: the
// groups, or a group's ops.
func TestCloudapiLists(t *testing.T) {
	cloudapiTempHome(t)
	s := newCloudapiServer(t, map[string]cloudapiAnswer{
		"GET /api/o/acme/ops":                    {http.StatusOK, `{"groups":[{"name":"data_sources","summary":"The org's data sources."}]}`},
		"GET /api/o/acme/ops?group=data_sources": {http.StatusOK, `{"name":"data_sources","summary":"","ops":[{"name":"data_sources.list","summary":"List them.","read_only":true,"idempotent":true,"destructive":false}]}`},
	})
	org := s.URL + "/o/acme"
	out, _, err := runCloudapi(t, "", "--org", org)
	if err != nil || !strings.Contains(out, "groups:\n  - name: data_sources\n") {
		t.Fatalf("groups: %v\n%s", err, out)
	}
	out, _, err = runCloudapi(t, "", "data_sources", "--org", org, "--jq", ".ops[].name")
	if err != nil || out != "data_sources.list\n" {
		t.Fatalf("a group's ops: %v\n%s", err, out)
	}
	if _, _, err := runCloudapi(t, "", "jobs", "--org", org); !cloudapi.IsCode(err, "not_found") {
		t.Fatalf("a group the server doesn't list: %v", err)
	}
}

// An op the copy of the contract knows is described from it, with no request.
func TestCloudapiSchemaOfAKnownOp(t *testing.T) {
	cloudapiTempHome(t)
	out, _, err := runCloudapi(t, "", "data_sources.list", "--schema", "--json", "--org", "https://127.0.0.1:1/o/acme")
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Command string         `json:"command"`
		Input   map[string]any `json:"input"`
		Output  struct {
			Properties map[string]any `json:"properties"`
		} `json:"output"`
	}
	if err := jsonkit.Unmarshal([]byte(out), &s); err != nil {
		t.Fatal(err)
	}
	if s.Command != "anfra cloudapi data_sources.list" || s.Input["type"] != "object" || s.Output.Properties["data_sources"] == nil {
		t.Fatalf("%+v", s)
	}
	if strings.Contains(out, "$ref") {
		t.Fatalf("a reference left in:\n%s", out)
	}
}

// An op the copy lacks is described by the server: whether it needs
// confirming, and its schemas.
func TestCloudapiOpTheServerDescribes(t *testing.T) {
	cloudapiTempHome(t)
	usage := func(destructive bool) cloudapiAnswer {
		return cloudapiAnswer{http.StatusOK, fmt.Sprintf(`{"name":"x","summary":"New.","read_only":false,"destructive":%v,`+
			`"input":{"type":"object","properties":{"id":{"type":"string"}}},"output":{"type":"object"},"errors":[]}`, destructive)}
	}
	s := newCloudapiServer(t, map[string]cloudapiAnswer{
		"GET /api/o/acme/ops/widgets.add":    usage(false),
		"POST /api/o/acme/widgets.add":       {http.StatusOK, `{"id":"w1"}`},
		"GET /api/o/acme/ops/widgets.remove": usage(true),
		"POST /api/o/acme/widgets.remove":    {http.StatusOK, `{}`},
		"GET /api/o/acme/ops/widgets.old":    {http.StatusNotFound, `404 page not found`}, // a server older than discovery
		"POST /api/o/acme/widgets.old":       {http.StatusOK, `{}`},
	})
	org := s.URL + "/o/acme"
	run := func(args ...string) (string, error) {
		out, _, err := runCloudapi(t, "", append(args, "--org", org, "--non-interactive")...)
		return out, err
	}

	if out, err := run("widgets.add", "-f", "id=w1"); err != nil || out != "id: w1\n" {
		t.Fatalf("an op that only adds: %v\n%s", err, out)
	}
	if _, err := run("widgets.remove"); apperr.From(err).Code.String() != "confirmation_required" {
		t.Fatalf("an op the server says deletes: %v", err)
	}
	if _, err := run("widgets.old"); apperr.From(err).Code.String() != "confirmation_required" {
		t.Fatalf("an op the server can't describe is taken as one that deletes: %v", err)
	}
	if _, err := run("widgets.old", "--yes"); err != nil {
		t.Fatal(err)
	}
	if _, err := run("widgets.nope"); err == nil || !strings.Contains(err.Error(), "Neither this anfra nor") {
		t.Fatalf("an op neither knows: %v", err)
	}
	out, err := run("widgets.add", "--schema", "--jq", ".input.properties.id.type")
	if err != nil || out != "string\n" {
		t.Fatalf("--schema from the server: %v\n%s", err, out)
	}
	want := []string{
		"GET /api/o/acme/ops/widgets.add", "POST /api/o/acme/widgets.add",
		"GET /api/o/acme/ops/widgets.remove",
		"GET /api/o/acme/ops/widgets.old",
		"GET /api/o/acme/ops/widgets.old", "POST /api/o/acme/widgets.old",
		"GET /api/o/acme/ops/widgets.nope",
		"GET /api/o/acme/ops/widgets.add",
	}
	if got := s.requests(); !slices.Equal(got, want) {
		t.Fatalf("requests:\n%v\nwant:\n%v", got, want)
	}
}

func TestCloudapiOrg(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("ANFRA_HOME", t.TempDir())
	ctx := context.Background()
	if _, err := cloudapiOrg(ctx, ""); err == nil || !strings.Contains(err.Error(), "anfra auth login") {
		t.Fatalf("no login: %v", err)
	}
	seedLoginInventory(t, "https://bi.example.com/o/acme")
	if org, err := cloudapiOrg(ctx, ""); err != nil || org.String() != "https://bi.example.com/o/acme" {
		t.Fatalf("the one login: %v, %v", org, err)
	}
	if org, err := cloudapiOrg(ctx, "bi.example.com/o/beta/settings"); err != nil || org.String() != "https://bi.example.com/o/beta" {
		t.Fatalf("--org: %v, %v", org, err)
	}
	seedLoginInventory(t, "https://bi.example.com/o/acme", "https://bi.example.com/o/beta")
	if _, err := cloudapiOrg(ctx, ""); err == nil || !strings.Contains(err.Error(), "https://bi.example.com/o/beta") {
		t.Fatalf("several logins: %v", err)
	}
	// The repo's org wins over the logins.
	if err := os.MkdirAll(".anfra", 0o755); err != nil {
		t.Fatal(err)
	}
	raw, _ := jsonkit.Marshal(map[string]any{"org": map[string]any{"url": "https://bi.example.com/o/repo"}})
	if err := os.WriteFile(".anfra/config.yml", raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if org, err := cloudapiOrg(ctx, ""); err != nil || org.String() != "https://bi.example.com/o/repo" {
		t.Fatalf("the repo's org: %v, %v", org, err)
	}
}
