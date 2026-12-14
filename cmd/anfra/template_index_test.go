package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/templates"
)

// fillTemplateData writes the fixture's DuckDB file with a few orders and
// returns, through a repo of its own whose data source can write: it needs
// canal-query.
func fillTemplateData(t *testing.T, repo string) {
	t.Helper()
	if os.Getenv("ANFRA_CANAL_BIN") == "" && os.Getenv("ANFRA_CANAL_QUERY_BIN") == "" {
		t.Skip("set ANFRA_CANAL_BIN to read the template's data")
	}
	scratch := t.TempDir()
	write(t, filepath.Join(scratch, ".anfra", "data_sources.yml"), "data_sources:\n  ecommerce:\n    type: duckdb\n    connection:\n      path: "+filepath.ToSlash(scratch)+"/ecommerce.duckdb\n")
	t.Chdir(scratch)
	for _, sql := range []string{
		"create table orders as select * from (values (1, 'completed', timestamp '2024-01-02 10:00:00', 120.0), (2, 'pending', timestamp '2024-02-03 11:00:00', 40.0), (3, 'completed', timestamp '2024-02-05 09:00:00', 75.5)) t(id, status, created_at, total)",
		"create table returns as select * from (values (1, 'damaged', 20.0), (2, 'late', 15.0), (3, 'damaged', 5.0)) t(id, reason, amount)",
		"checkpoint",
	} {
		if _, stderr, code := anfra(t, "query", "--lang", "sql", "--data-source", "ecommerce", sql); code != 0 {
			t.Fatalf("fill the template's data: %s", stderr)
		}
	}
	content, err := os.ReadFile(filepath.Join(scratch, "ecommerce.duckdb"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(repo, overview, "example-data", "ecommerce.duckdb"), string(content))
	t.Chdir(repo)
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...) //nolint:gosec // G204: the test's own git commands
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func TestTemplateIndexWritesTheDocumentedShape(t *testing.T) {
	schemaBody, err := os.ReadFile("../../shared/templates/index.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	repo := publishedRepo(t)
	fillTemplateData(t, repo)
	gitIn(t, repo, "init", "-q")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "templates")
	gitIn(t, repo, "tag", overview+"@1.0.0")
	gitIn(t, repo, "tag", catalog+"@0.3.0")
	tagged, err := templates.ReadTemplate(os.DirFS(repo), overview)
	if err != nil {
		t.Fatal(err)
	}
	// main moves on after the release: the index still describes the
	// template as tagged, the one its tarball installs.
	manifest := filepath.Join(repo, overview, "manifest.json")
	content, err := os.ReadFile(manifest) //nolint:gosec // G304: the test's own fixture
	if err != nil {
		t.Fatal(err)
	}
	write(t, manifest, strings.Replace(string(content), "E-commerce Overview", "Shop Overview", 1))
	if err := os.Remove(filepath.Join(repo, overview, "apps", "refunds.html")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "commit", "-q", "-am", "unreleased change")

	out := repo
	if _, stderr, code := anfra(t, "template", "index", ".", "--id", "acme/anfra-templates", "--json"); code != 0 {
		t.Fatalf("index failed: %s", stderr)
	}
	body, err := os.ReadFile(filepath.Join(out, "index.json"))
	if err != nil {
		t.Fatal(err)
	}

	var schema jsonschema.Schema
	if err := jsonkit.Unmarshal(schemaBody, &schema); err != nil {
		t.Fatal(err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := jsonkit.Unmarshal(body, &doc); err != nil {
		t.Fatal(err)
	}
	if err := resolved.Validate(doc); err != nil {
		t.Fatalf("index.json doesn't follow its schema: %v\n%s", err, body)
	}

	var idx templates.Index
	if err := jsonkit.Unmarshal(body, &idx); err != nil {
		t.Fatal(err)
	}
	const (
		ecommerceID = "acme/anfra-templates/" + overview
		catalogID   = "acme/anfra-templates/" + catalog
	)
	if got := slices.Sorted(maps.Keys(idx.Templates)); !slices.Equal(got, []string{ecommerceID, catalogID}) {
		t.Fatalf("indexed %v", got)
	}
	e := idx.Templates[ecommerceID]
	if e.Featured != 1 || idx.Templates[catalogID].Featured != 2 || e.Latest != "1.0.0" || e.Title != "E-commerce Overview" || e.Category != "dashboard" || !e.Parts.Portable {
		t.Errorf("entry %+v", e)
	}
	if len(e.Parts.Apps) != 2 || len(e.Parts.Modeling) != 4 || len(e.Parts.Data) != 2 {
		t.Errorf("parts %+v", e.Parts)
	}
	if want := []string{"ecommerce_orders.created_at", "ecommerce_orders.status", "revenue", "total_orders"}; !slices.Equal(e.Datasets["ecommerce"], want) {
		t.Errorf("the ecommerce dataset's fields are %v, want %v", e.Datasets["ecommerce"], want)
	}
	status := e.Fields["ecommerce_orders.status"]
	if status.Kind != templates.Dimension || status.Type != "text" || !slices.Equal(status.Literals, []string{"completed"}) ||
		status.Values["completed"] == "" || len(status.Controls) != 1 || status.Controls[0].Value != "pending" ||
		!slices.Equal(status.Samples, []string{"completed", "pending"}) || len(status.Queries) != 2 {
		t.Errorf("ecommerce_orders.status is %+v", status)
	}
	if created := e.Fields["ecommerce_orders.created_at"]; created.Type != "datetime" || !slices.Equal(created.Grains, []string{"month"}) {
		t.Errorf("ecommerce_orders.created_at is %+v", created)
	}
	if revenue := e.Fields["revenue"]; revenue.Kind != templates.Metric || revenue.Definition != "sum(ecommerce_orders.total)" ||
		revenue.Description != "Net of refunds, excluding tax" || !slices.Equal(revenue.Synonyms, []string{"net sales"}) {
		t.Errorf("revenue is %+v", revenue)
	}
	if reason := e.Fields["ecommerce_returns.reason"]; !slices.Equal(reason.Samples, []string{"damaged", "late"}) || !slices.Equal(reason.Datasets, []string{"ecommerce_refunds"}) {
		t.Errorf("ecommerce_returns.reason is %+v", reason)
	}

	// A client installs the release the index lists: its tarball matches its
	// checksum and holds the template as it was tagged.
	tarball, err := os.ReadFile(filepath.Join(out, "releases", overview+"@1.0.0.tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(tarball); hex.EncodeToString(sum[:]) != e.Releases[0].SHA256 {
		t.Errorf("the tarball's SHA-256 isn't the index's")
	}
	// The repo commits index.json and the tarballs at its root, which GitHub
	// serves at raw.githubusercontent.com.
	srv := httptest.NewServer(http.StripPrefix("/acme/anfra-templates/HEAD", http.FileServer(http.Dir(out))))
	t.Cleanup(srv.Close)
	github := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "raw.githubusercontent.com" {
			return nil, fmt.Errorf("fetched %s, not from GitHub", r.URL)
		}
		r.URL.Scheme, r.URL.Host = "http", strings.TrimPrefix(srv.URL, "http://")
		return http.DefaultTransport.RoundTrip(r)
	})}
	fetched, err := (&templates.IndexFetcher{Client: github}).Fetch(t.Context(), templates.Ref{ID: ecommerceID})
	if err != nil {
		t.Fatal(err)
	}
	if !maps.EqualFunc(fetched.Files, tagged.Files, func(a, b []byte) bool { return string(a) == string(b) }) || fetched.Commit != e.Releases[0].Commit {
		t.Errorf("the release fetched holds %v at %s, want the template's %v at %s", slices.Sorted(maps.Keys(fetched.Files)), fetched.Commit, slices.Sorted(maps.Keys(tagged.Files)), e.Releases[0].Commit)
	}
}

func TestTemplateIndexBaseURLIsOutsFolderOnGitHub(t *testing.T) {
	repo := t.TempDir()
	for out, want := range map[string]string{
		repo:                                     "https://raw.githubusercontent.com/acme/anfra-templates/HEAD",
		filepath.Join(repo, "site", "templates"): "https://raw.githubusercontent.com/acme/anfra-templates/HEAD/site/templates",
	} {
		if got, err := githubBaseURL(repo, "acme/anfra-templates", out); err != nil || got != want {
			t.Errorf("--out %s is published at %q (%v), want %q", out, got, err, want)
		}
	}
}

func TestTemplateIndexOutsideTheRepoNeedsABaseURL(t *testing.T) {
	t.Chdir(t.TempDir())
	_, stderr, code := anfra(t, "template", "index", ".", "--id", "acme/anfra-templates", "--out", t.TempDir())
	if code == 0 || !strings.Contains(stderr, "Pass --base-url") {
		t.Fatalf("index with --out outside the repo exited %d: %s", code, stderr)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
