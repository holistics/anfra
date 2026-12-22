package main

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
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
	const nested = "more/" + catalog
	if err := os.CopyFS(nested, os.DirFS(catalog)); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-q", "-b", "main")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "templates")
	gitIn(t, repo, "tag", overview+"@1.0.0")
	gitIn(t, repo, "tag", catalog+"@0.3.0")
	gitIn(t, repo, "tag", nested+"@0.1.0")
	tagged, err := templates.ReadTemplate(os.DirFS(repo), overview)
	if err != nil {
		t.Fatal(err)
	}
	// A release tagged on a branch main never merged isn't one.
	gitIn(t, repo, "switch", "-q", "-c", "abandoned")
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "abandoned")
	gitIn(t, repo, "tag", overview+"@2.0.0")
	gitIn(t, repo, "switch", "-q", "main")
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

	tarballs := t.TempDir()
	if _, stderr, code := anfra(t, "template", "index", ".", "--id", "acme/anfra-templates", "--tarballs", tarballs, "--json"); code != 0 {
		t.Fatalf("index failed: %s", stderr)
	}
	body, err := os.ReadFile(filepath.Join(repo, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "releases")); !os.IsNotExist(err) {
		t.Errorf("index wrote releases/ into the repo (%v)", err)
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
		nestedID    = "acme/anfra-templates/" + nested
	)
	if got := slices.Sorted(maps.Keys(idx.Templates)); !slices.Equal(got, []string{ecommerceID, catalogID, nestedID}) {
		t.Fatalf("indexed %v", got)
	}
	e := idx.Templates[ecommerceID]
	if e.Featured != 1 || idx.Templates[catalogID].Featured != 2 || e.Latest != "1.0.0" || len(e.Releases) != 1 || e.Title != "E-commerce Overview" || e.Category != "dashboard" || !e.Parts.Portable {
		t.Errorf("entry %+v", e)
	}
	if len(e.Parts.Apps) != 2 || len(e.Parts.Modeling) != 4 || len(e.Parts.Data) != 2 {
		t.Errorf("parts %+v", e.Parts)
	}
	for i, want := range [][]string{{"ecommerce"}, {"ecommerce_refunds"}} {
		if a := e.Parts.Apps[i]; !slices.Equal(a.Datasets, want) {
			t.Errorf("%s lists %v, want %v", a.Path, a.Datasets, want)
		}
	}
	if a := idx.Templates[catalogID].Parts.Apps[0]; a.Datasets == nil || len(a.Datasets) != 0 {
		t.Errorf("the apps-only %s lists %#v, want an empty list", a.Path, a.Datasets)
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

	// Each release's tarball is an asset of its tag's GitHub Release, named
	// without a slash.
	for id, want := range map[string]string{
		ecommerceID: "https://github.com/acme/anfra-templates/releases/download/ecommerce-overview@1.0.0/ecommerce-overview_v1.0.0.tar.gz",
		nestedID:    "https://github.com/acme/anfra-templates/releases/download/more%2Fmetric-catalog@0.1.0/more_-metric-catalog_v0.1.0.tar.gz",
	} {
		rel := idx.Templates[id].Releases[0]
		if rel.Tarball != want {
			t.Errorf("%s's tarball is %s, want %s", id, rel.Tarball, want)
		}
		asset, err := os.ReadFile(filepath.Join(tarballs, path.Base(want)))
		if err != nil {
			t.Fatal(err)
		}
		if sum := sha256.Sum256(asset); hex.EncodeToString(sum[:]) != rel.SHA256 {
			t.Errorf("the tarball of %s isn't the index's SHA-256", id)
		}
	}

	// The tarballs are rebuilt from the tags, byte for byte.
	if _, stderr, code := anfra(t, "template", "index", ".", "--id", "acme/anfra-templates", "--json"); code != 0 {
		t.Fatalf("index again failed: %s", stderr)
	}
	again, err := os.ReadFile(filepath.Join(repo, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(body) {
		t.Errorf("index.json changed when indexed again from the same tags")
	}

	// A data repo adds the release from the repo as GitHub serves it: its
	// index.json committed at its root, the tarball a release asset.
	serveGitHub(t, func(p string) ([]byte, bool) {
		if p == "/acme/anfra-templates/HEAD/index.json" {
			return body, true
		}
		asset, ok := strings.CutPrefix(p, "/acme/anfra-templates/releases/download/ecommerce-overview@1.0.0/")
		if !ok {
			return nil, false
		}
		content, err := os.ReadFile(filepath.Join(tarballs, asset)) //nolint:gosec // G304: the test's own tarballs
		return content, err == nil
	})
	data := t.TempDir()
	if _, err := initRepo(t.Context(), data, initOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Chdir(data)
	asset := filepath.Join(tarballs, "ecommerce-overview_v1.0.0.tar.gz")
	good, err := os.ReadFile(asset) //nolint:gosec // G304: the test's own tarball
	if err != nil {
		t.Fatal(err)
	}
	changed := slices.Clone(good)
	changed[len(changed)/2] ^= 1
	write(t, asset, string(changed))
	if _, stderr, code := anfra(t, "template", "add", ecommerceID, "--modeling", "--data"); code == 0 || !strings.Contains(stderr, "checksum") {
		t.Fatalf("add of a changed tarball exited %d: %s", code, stderr)
	}
	write(t, asset, string(good))
	if _, stderr, code := anfra(t, "template", "add", ecommerceID, "--modeling", "--data"); code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}
	in := readRecord(t, data).Installs[path.Base(ecommerceID)]
	if in.Version != "1.0.0" || in.Commit != e.Releases[0].Commit {
		t.Errorf("installed %s (%s), want 1.0.0 (%s)", in.Version, in.Commit, e.Releases[0].Commit)
	}
	for p, content := range tagged.Files {
		if strings.HasPrefix(p, "models/") && readFile(t, data, p) != string(content) {
			t.Errorf("%s isn't the release's", p)
		}
	}
}

// serveGitHub stands in for GitHub, for the CLI's fetcher: files answers
// each path, as it is under raw.githubusercontent.com, codeload.github.com
// or github.com.
func serveGitHub(t *testing.T, files func(path string) ([]byte, bool)) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := files(r.URL.EscapedPath())
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	templateGitHubURL = srv.URL
	t.Cleanup(func() { templateGitHubURL = "" })
}

func TestReleaseAssetNamesAreSafeAndDistinct(t *testing.T) {
	alphabet := []string{"a", "0", ".", "-", "_", "/", "@", "+"}
	names := map[string]string{}
	tags := []string{""}
	for range 5 {
		var longer []string
		for _, tag := range tags {
			for _, c := range alphabet {
				longer = append(longer, tag+c)
			}
		}
		tags = longer
		for _, tag := range tags {
			name, err := releaseAsset(tag)
			if err != nil {
				t.Fatalf("%s: %v", tag, err)
			}
			if !regexp.MustCompile(`^[A-Za-z0-9._-]+$`).MatchString(name) {
				t.Fatalf("%s names the asset %s", tag, name)
			}
			if other, ok := names[name]; ok {
				t.Fatalf("%s and %s both name the asset %s", other, tag, name)
			}
			names[name] = tag
		}
	}
	if _, err := releaseAsset("café@1.0.0"); err == nil {
		t.Error("a tag GitHub would rename names an asset")
	}
}
