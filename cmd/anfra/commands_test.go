package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/holistics/anfra/internal/app"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/httpkit"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/spf13/pflag"
)

func registered(t *testing.T, name string) command.Command {
	t.Helper()
	c, ok := app.Find(name)
	if !ok {
		t.Fatalf("no command %s", name)
	}
	return c
}

// An answer carries its verdict: an invalid one is printed, then exits 1
// silently, since the answer says why.
func TestPresentExitsOneOnAnInvalidVerdict(t *testing.T) {
	var out bytes.Buffer
	err := presentTo(registered(t, "query.validate"), []byte(`{"valid":false,"diagnostics":[{"severity":"error","message":"no such field"}]}`), &out)
	var ec *exitCodeError
	if !errors.As(err, &ec) || ec.code != 1 {
		t.Errorf("an invalid verdict: got %v, want exit code 1", err)
	}
	if out.Len() == 0 {
		t.Error("the invalid answer was not printed")
	}
	if err := presentTo(registered(t, "query.validate"), []byte(`{"valid":true,"diagnostics":[]}`), &out); err != nil {
		t.Errorf("a valid verdict: got %v", err)
	}
}

func TestPresentUsesYAML(t *testing.T) {
	body := []byte(`{"version":"1.2.3"}`)
	var out bytes.Buffer

	if err := presentTo(registered(t, "version"), body, &out); err != nil {
		t.Fatalf("presentTo returned error: %v", err)
	}

	want := "version: 1.2.3\n"
	if out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
}

// A flag reaches the op as its arg's type: an int as a number, an object's JSON
// as the object; JSON that is not an object is refused before anything runs.
func TestFlagValues(t *testing.T) {
	c := registered(t, "query")
	cmd := buildCobraCommand(c)
	if err := cmd.ParseFlags([]string{"-d", "sales", "--page-size", "20", "--input", ` {"filters":[]} `}); err != nil {
		t.Fatal(err)
	}
	flagArg := map[string]string{}
	for _, a := range c.Args() {
		flagArg[a.Flag()] = a.Name
	}
	values, err := flagValues(cmd.Flags(), c.Args(), flagArg)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := jsonkit.Marshal(values)
	if want := `{"dataset":"sales","input":{"filters":[]},"page_size":20}`; string(got) != want {
		t.Errorf("input = %s, want %s", got, want)
	}

	for _, bad := range []string{"filters", "[1]", "null"} {
		cmd := buildCobraCommand(c)
		if err := cmd.ParseFlags([]string{"--input", bad}); err != nil {
			t.Fatal(err)
		}
		if _, err := flagValues(cmd.Flags(), c.Args(), flagArg); err == nil {
			t.Errorf("--input %s was accepted", bad)
		}
	}
}

type listedInput struct {
	Items []struct {
		Name string `json:"name"`
	} `json:"items,omitempty" doc:"the items"`
}

func (listedInput) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return command.ArgsSchema[listedInput](s)
}

var listed = command.Define(command.Def[listedInput, struct{}]{
	Name: "listed", Short: "Take a list of objects.",
	Run: func(context.Context, command.CommandContext, listedInput) (struct{}, error) { return struct{}{}, nil },
})

// An object array arg's flag is a JSON array of objects, and nothing else.
func TestObjectArrayFlag(t *testing.T) {
	flagArg := map[string]string{"items": "items"}
	cmd := buildCobraCommand(listed)
	if err := cmd.ParseFlags([]string{"--items", ` [{"name":"a"}] `}); err != nil {
		t.Fatal(err)
	}
	values, err := flagValues(cmd.Flags(), listed.Args(), flagArg)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := jsonkit.Marshal(values)
	if want := `{"items":[{"name":"a"}]}`; string(got) != want {
		t.Errorf("input = %s, want %s", got, want)
	}

	for _, bad := range []string{"a", `{"name":"a"}`, `["a"]`, "[null]", "null"} {
		cmd := buildCobraCommand(listed)
		if err := cmd.ParseFlags([]string{"--items", bad}); err != nil {
			t.Fatal(err)
		}
		if _, err := flagValues(cmd.Flags(), listed.Args(), flagArg); err == nil {
			t.Errorf("--items %s was accepted", bad)
		}
	}
}

type dottedOptions struct {
	Header string        `json:"header,omitempty" enum:"labels,names,none" doc:"the header row"`
	Rows   int           `json:"rows,omitempty" doc:"rows to write"`
	BOM    bool          `json:"bom,omitempty" doc:"start with a byte-order mark"`
	Tags   []string      `json:"tags,omitempty" doc:"tags"`
	Paging *dottedPaging `json:"paging,omitempty" doc:"a page"`
}

type dottedPaging struct {
	PageSize int `json:"pageSize" doc:"rows in a page"`
}

type dottedInput struct {
	Options *dottedOptions `json:"format_options,omitempty" doc:"the format's options"`
}

func (dottedInput) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return command.ArgsSchema[dottedInput](s)
}

var dotted = command.Define(command.Def[dottedInput, struct{}]{
	Name: "dotted", Short: "Take an object by its fields.",
	Run: func(context.Context, command.CommandContext, dottedInput) (struct{}, error) { return struct{}{}, nil },
})

// dottedValues parses argv as dotted's flags, into the op's input.
func dottedValues(t *testing.T, argv ...string) (map[string]any, error) {
	t.Helper()
	cmd := buildCobraCommand(dotted)
	cmd.SetGlobalNormalizationFunc(func(fs *pflag.FlagSet, name string) pflag.NormalizedName {
		return pflag.NormalizedName(flagNamed(fs, name))
	})
	if err := cmd.ParseFlags(argv); err != nil {
		t.Fatal(err)
	}
	flagArg := map[string]string{"format-options": "format_options"}
	var walk func(fields []command.Arg, flag, key string)
	walk = func(fields []command.Arg, flag, key string) {
		for _, f := range fields {
			if f.Type == command.ArgObject {
				walk(f.Fields, flag+"."+f.Flag(), key+"."+f.Name)
				continue
			}
			flagArg[flag+"."+f.Flag()] = key + "." + f.Name
		}
	}
	walk(dotted.Args()[0].Fields, "format-options", "format_options")
	return flagValues(cmd.Flags(), dotted.Args(), flagArg)
}

// An object arg's fields are flags of their own, named by their path, and make
// the object as its JSON would; the JSON still works alone, and the two forms
// together are refused rather than merged.
func TestDottedFlags(t *testing.T) {
	values, err := dottedValues(t, "--format-options.header", "names", "--format-options.rows", "5",
		"--format-options.bom", "--format-options.tags", "a,b")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := jsonkit.Marshal(values)
	if want := `{"format_options":{"bom":true,"header":"names","rows":5,"tags":["a","b"]}}`; string(got) != want {
		t.Errorf("input = %s, want %s", got, want)
	}

	values, err = dottedValues(t, "--format-options", `{"header":"none"}`)
	if got, _ := jsonkit.Marshal(values); err != nil || string(got) != `{"format_options":{"header":"none"}}` {
		t.Errorf("JSON alone = %s %v", got, err)
	}

	if _, err := dottedValues(t, "--format-options", `{"header":"none"}`, "--format-options.rows", "5"); err == nil ||
		!strings.Contains(err.Error(), "not both") {
		t.Errorf("both forms: %v, want refused", err)
	}

	// An object's object: its fields are flags too, a level deeper, a camelCase
	// name in hyphens; and a flag typed in another case, or with _, reaches it.
	for _, typed := range []string{"--format-options.paging.page-size", "--format-options.paging.pageSize", "--format_options.paging.page_size"} {
		values, err := dottedValues(t, typed, "50")
		if got, _ := jsonkit.Marshal(values); err != nil || string(got) != `{"format_options":{"paging":{"pageSize":50}}}` {
			t.Errorf("%s 50 = %s %v", typed, got, err)
		}
	}

	help := buildCobraCommand(dotted).Flags().FlagUsages()
	for _, want := range []string{"--format-options.header string", "(one of: labels, names, none)", "or set its fields with --format-options.<field>", "--format-options.paging.page-size int"} {
		if !strings.Contains(help, want) {
			t.Errorf("help does not say %q:\n%s", want, help)
		}
	}
}

// A field's flag is its name in hyphens.
func TestFlagNames(t *testing.T) {
	for name, want := range map[string]string{"page_size": "page-size", "pageSize": "page-size", "input.pagination.pageSize": "input.pagination.page-size", "referenceTime": "reference-time", "dbType2": "db-type2", "header": "header"} {
		if got := command.FlagName(name); got != want {
			t.Errorf("FlagName(%q) = %q, want %q", name, got, want)
		}
	}
}

// query.export's flags: the query's, the format's options by their path, and the
// CLI's own, where the file goes or the link alone.
func TestExportFlags(t *testing.T) {
	cmd := buildCobraCommand(registered(t, "query.export"))
	for _, name := range []string{"dataset", "input", "format", "format-options", "format-options.header", "format-options.bom", "output", "link"} {
		if cmd.Flags().Lookup(name) == nil {
			t.Errorf("no --%s", name)
		}
	}
	if f := cmd.Flags().Lookup("output"); f == nil || f.Shorthand != "o" {
		t.Error("--output has no -o")
	}
	for _, name := range []string{"page", "page-size"} {
		if cmd.Flags().Lookup(name) != nil {
			t.Errorf("--%s on an export, which is the whole result", name)
		}
	}
	if buildCobraCommand(registered(t, "query")).Flags().Lookup("output") != nil {
		t.Error("--output on a command that answers no export")
	}
}

// An export's file is downloaded from its link, the CLI's own (file://) or a
// server's (http://), to stdout or --output; the CLI's own file, once written
// out, is removed, since it was made for that; a download that fails leaves no
// file behind, and a server's error is shown as any of its errors is.
func TestDownload(t *testing.T) {
	dir := t.TempDir()
	local := filepath.Join(dir, "local.csv")
	if err := os.WriteFile(local, []byte("a\n1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/exports/x" {
			httpkit.WriteError(w, r, apperr.New(apperr.NotFound, "This export's link is invalid or has expired. Run the export again for a new link."))
			return
		}
		_, _ = w.Write([]byte("b\n2\n"))
	}))
	defer srv.Close()

	for link, want := range map[string]string{
		(&url.URL{Scheme: "file", Path: local}).String(): "a\n1\n",
		srv.URL + "/exports/x":                           "b\n2\n",
	} {
		out := filepath.Join(dir, "out.csv")
		if err := download(context.Background(), link, out, io.Discard); err != nil {
			t.Fatalf("%s: %v", link, err)
		}
		if b, _ := os.ReadFile(out); string(b) != want {
			t.Errorf("%s: wrote %q, want %q", link, b, want)
		}
	}
	if _, err := os.Stat(local); !os.IsNotExist(err) {
		t.Error("the CLI's own export was left after it was written out")
	}

	gone := filepath.Join(dir, "gone.csv")
	var remote *remoteError
	if err := download(context.Background(), srv.URL+"/exports/gone", gone, io.Discard); !errors.As(err, &remote) || remote.resp.Code != "not_found" {
		t.Errorf("an expired link: %v, want the server's not_found", err)
	}
	if _, err := os.Stat(gone); !os.IsNotExist(err) {
		t.Error("a failed download left a file")
	}
}

// How the CLI shows an answer is decided by what the answer is.
func TestPresentationOf(t *testing.T) {
	for name, want := range map[string]presentation{
		"query.export": presentDownload,
		"search":       presentYAML,
		"query":        presentYAML,
		"version":      presentYAML,
	} {
		if got := presentationOf(registered(t, name)); got != want {
			t.Errorf("%s: %d, want %d", name, got, want)
		}
	}
}

// A sidecar that doesn't start says which one in its context, as a public
// step, and is sidecar_unavailable, so the CLI adds its help; its message is
// its cause's, not one glued from it.
func TestStartNeededSidecarsFailsInItsStep(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close() // nothing listens there now
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, _, err := startNeededSidecars(ctx, hostContext{nodeCfg: anfranode.Config{URL: srv.URL}}, registered(t, "search"), []byte(`{"query":["orders"]}`))
	if !errors.Is(err, errcode.SidecarUnavailable) {
		t.Fatalf("got %v, want sidecar_unavailable", err)
	}
	r := apperr.From(err).Response("")
	if len(r.Context) != 1 || r.Context[0].Step != "anfra_cli.start_sidecar" || !strings.Contains(r.Context[0].Text, "anfra-node") {
		t.Errorf("context %+v, want the start_sidecar step", r.Context)
	}
	if strings.Contains(err.Error(), "start anfra-node sidecar") {
		t.Errorf("a glued prefix: %v", err)
	}
}

// anfra status hints at publish status in a repo with an org: advice the CLI
// adds, which the same command served over HTTP can't give.
func TestStatusHintsPublishStatus(t *testing.T) {
	t.Chdir(t.TempDir())
	body := []byte(`{"repo":{"id":"r"},"server":{"state":"not_running"}}`)
	var out bytes.Buffer
	// A server not running exits 1: only the output matters here.
	_ = presentTo(registered(t, "status"), body, &out)
	if strings.Contains(out.String(), "publish status") {
		t.Fatalf("no org: %q", out.String())
	}
	if err := os.MkdirAll(".anfra", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".anfra/config.yml", []byte("org:\n  url: https://bi.example.com/o/acme\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	_ = presentTo(registered(t, "status"), body, &out)
	if !strings.Contains(out.String(), "run `anfra publish status`") {
		t.Errorf("with an org: %q", out.String())
	}
}

// An answer's warnings go to stderr where the answer isn't shown as YAML or
// JSON: in the pretty format, and for an export's file, downloaded. Shown as
// YAML, the answer holds them.
func TestAnswerWarningsOnStderr(t *testing.T) {
	t.Cleanup(resetOutput)
	t.Setenv("NO_COLOR", "1")
	warning := `"cache":{"key":"k1:abc","hit":false,"warning":{"code":"cache_unavailable","message":"The query ran without the cache, because the cache isn't working. Run ` + "`anfra logs`" + ` to see what failed."}}`
	queryBody := []byte(`{"sql":"select 1","columns":[],"result":{"fields":[],"records":[]},"has_more":false,"timings":{"steps":[],"end_ms":1},` + warning + `}`)
	file := filepath.Join(t.TempDir(), "x.csv")
	if err := os.WriteFile(file, []byte("a\n1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	exportBody := []byte(`{"url":"file://` + file + `","filename":"x.csv","format":"csv","row_count":1,"expires_at":"2026-11-16T12:00:00Z",` + warning + `}`)

	for _, tc := range []struct {
		name   string
		pretty bool
		cmd    string
		body   []byte
		d      delivery
		warns  bool
	}{
		{"a query, as YAML", false, "query", queryBody, delivery{}, false},
		{"a query, pretty", true, "query", queryBody, delivery{}, true},
		{"an export, downloaded", false, "query.export", exportBody, delivery{output: filepath.Join(t.TempDir(), "out.csv")}, true},
		{"an export's link, as YAML", false, "query.export", exportBody, delivery{link: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetOutput()
			output.pretty = tc.pretty
			var stdout, stderr bytes.Buffer
			tc.d.stdout, tc.d.stderr = &stdout, &stderr
			if err := deliver(t.Context(), registered(t, tc.cmd), tc.body, tc.d); err != nil {
				t.Fatal(err)
			}
			got := stderr.String()
			if warned := strings.Contains(got, "cache_unavailable"); warned != tc.warns {
				t.Fatalf("warned %v, want %v: %q", warned, tc.warns, got)
			}
			if tc.warns && !strings.Contains(got, "isn't working. Run `anfra logs` to see what failed.") {
				t.Errorf("not its message: %q", got)
			}
		})
	}
}
