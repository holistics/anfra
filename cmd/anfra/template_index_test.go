package main

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/holistics/anfra/internal/sidecar/sidecartest"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/templates"
)

func TestTemplateIndexWritesTheDocumentedShape(t *testing.T) {
	schemaBody, err := os.ReadFile("../../shared/templates/index.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	sidecartest.NeedCanal(t)
	repo := publishedRepo(t)
	const nested = "more/" + explorer
	if err := os.CopyFS(nested, os.DirFS(explorer)); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-q", "-b", "main")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "templates")
	gitIn(t, repo, "tag", overview+"@1.0.0")
	gitIn(t, repo, "tag", explorer+"@0.3.0")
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
	manifest := filepath.Join(repo, overview, "anfra-template.json")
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
		explorerID  = "acme/anfra-templates/" + explorer
		nestedID    = "acme/anfra-templates/" + nested
	)
	if got := slices.Sorted(maps.Keys(idx.Templates)); !slices.Equal(got, []string{ecommerceID, explorerID, nestedID}) {
		t.Fatalf("indexed %v", got)
	}
	e := idx.Templates[ecommerceID]
	if e.Featured != 1 || idx.Templates[explorerID].Featured != 2 || e.Latest != "1.0.0" || len(e.Releases) != 1 || e.Title != "E-commerce Overview" || e.Category != "dashboard" || !e.Parts.Portable {
		t.Errorf("entry %+v", e)
	}
	if len(e.Parts.Apps) != 3 || len(e.Parts.Modeling) != 4 || len(e.Parts.Data) != 2 {
		t.Errorf("parts %+v", e.Parts)
	}
	if want := []string{"ecommerce_orders.created_at", "ecommerce_orders.status", "revenue", "total_orders"}; !slices.Equal(e.Datasets["ecommerce"], want) {
		t.Errorf("the ecommerce dataset's fields are %v, want %v", e.Datasets["ecommerce"], want)
	}
	if status := e.Fields["ecommerce_orders.status"]; status.Kind != templates.Dimension || status.Type != "text" ||
		status.Values["completed"] == "" || !slices.Equal(status.Samples, []string{"completed", "pending"}) {
		t.Errorf("ecommerce_orders.status is %+v", status)
	}
	if revenue := e.Fields["revenue"]; revenue.Kind != templates.Metric || revenue.Definition != "sum(ecommerce_orders.total)" ||
		revenue.Description != "Net of refunds, excluding tax" || !slices.Equal(revenue.Synonyms, []string{"net sales"}) {
		t.Errorf("revenue is %+v", revenue)
	}
	for _, a := range e.Parts.Apps {
		if a.Unmappable != (a.Path == "apps/returns.html") {
			t.Errorf("%s is unmappable: %v", a.Path, a.Unmappable)
		}
	}
	if reason := e.Fields["ecommerce_returns.reason"]; !slices.Equal(reason.Samples, []string{"damaged", "late"}) && !slices.Equal(reason.Samples, []string{"late", "damaged"}) || !slices.Equal(reason.Datasets, []string{"ecommerce_refunds"}) {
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
		if _, err := os.Stat(filepath.Join(tarballs, path.Base(want))); err != nil {
			t.Errorf("the tarball of %s isn't written: %v", id, err)
		}
	}
	if hash, err := tagged.FilesHash(); err != nil || e.Releases[0].Hash != hash {
		t.Errorf("the index gives %s the hash %s, and its files as tagged hash to %s (%v)", ecommerceID, e.Releases[0].Hash, hash, err)
	}

	// The index is the same each time it is built from the same tags.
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
	asset := filepath.Join(tarballs, "ecommerce-overview_v1.0.0.tar.gz")
	good, err := os.ReadFile(asset) //nolint:gosec // G304: the test's own tarball
	if err != nil {
		t.Fatal(err)
	}
	served := map[string][]byte{
		"/acme/anfra-templates/HEAD/index.json": body,
		"/acme/anfra-templates/releases/download/ecommerce-overview@1.0.0/ecommerce-overview_v1.0.0.tar.gz": good,
	}
	serveGitHub(t, served)
	data := t.TempDir()
	if _, err := initRepo(t.Context(), data, initOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Chdir(data)
	changed := maps.Clone(tagged.Files)
	changed["apps/overview.html"] = append(slices.Clone(changed["apps/overview.html"]), "<!-- changed -->"...)
	served["/acme/anfra-templates/releases/download/ecommerce-overview@1.0.0/ecommerce-overview_v1.0.0.tar.gz"] = templateTarball(t, overview, changed)
	if _, stderr, code := anfra(t, "template", "add", ecommerceID, "--untrusted", "--modeling", "--data", "--yes"); code == 0 || !strings.Contains(stderr, "doesn't hold the files") {
		t.Fatalf("add of a tarball with a changed app exited %d: %s", code, stderr)
	}
	served["/acme/anfra-templates/releases/download/ecommerce-overview@1.0.0/ecommerce-overview_v1.0.0.tar.gz"] = good
	if _, stderr, code := anfra(t, "template", "add", ecommerceID, "--untrusted", "--modeling", "--data", "--yes"); code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}
	block, issue := templates.ReadAppBlock([]byte(readFile(t, data, "apps/ecommerce-overview/overview.html")))
	if commit := gitOut(t, repo, "rev-parse", overview+"@1.0.0^{commit}"); issue != nil || block == nil || block.Version != "1.0.0" || block.Commit != commit {
		t.Errorf("installed %+v (%v), want 1.0.0 (%s)", block, issue, commit)
	}
	for p, content := range tagged.Files {
		if strings.HasPrefix(p, "models/") && readFile(t, data, p) != string(content) {
			t.Errorf("%s isn't the release's", p)
		}
	}
}

func TestTemplateIndexKeepsThePublishedReleases(t *testing.T) {
	sidecartest.NeedCanal(t)
	repo := publishedRepo(t)
	gitIn(t, repo, "init", "-q", "-b", "main")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "templates")
	gitIn(t, repo, "tag", overview+"@1.0.0")
	indexed := func(tarballs string) templates.Index {
		t.Helper()
		if _, stderr, code := anfra(t, "template", "index", ".", "--id", "acme/anfra-templates", "--tarballs", tarballs, "--json"); code != 0 {
			t.Fatalf("index failed: %s", stderr)
		}
		var idx templates.Index
		if err := jsonkit.Unmarshal([]byte(readFile(t, repo, "index.json")), &idx); err != nil {
			t.Fatal(err)
		}
		return idx
	}
	const id = "acme/anfra-templates/" + overview
	idx := indexed(t.TempDir())

	// A release's line is written once: the committed index.json lists
	// 1.0.0 with a hash, and indexing again mustn't replace it.
	const listed = "h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	entry := idx.Templates[id]
	entry.Releases[0].Hash = listed
	idx.Templates[id] = entry
	body, err := jsonkit.MarshalIndent(idx)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(repo, "index.json"), string(body)+"\n")
	gitIn(t, repo, "add", "index.json")
	gitIn(t, repo, "commit", "-q", "-m", "index.json for "+overview+"@1.0.0")
	manifest := filepath.Join(repo, overview, "anfra-template.json")
	write(t, manifest, strings.Replace(readFile(t, repo, overview+"/anfra-template.json"), "E-commerce Overview", "Shop Overview", 1))
	gitIn(t, repo, "commit", "-q", "-am", "1.1.0")
	gitIn(t, repo, "tag", overview+"@1.1.0")

	tarballs := t.TempDir()
	releases := indexed(tarballs).Templates[id].Releases
	if len(releases) != 2 || releases[0].Hash != listed {
		t.Fatalf("releases %+v, want 1.0.0 kept as committed", releases)
	}
	for _, asset := range []string{"ecommerce-overview_v1.0.0.tar.gz", "ecommerce-overview_v1.1.0.tar.gz"} {
		if _, err := os.Stat(filepath.Join(tarballs, asset)); err != nil {
			t.Errorf("index didn't write %s to upload: %v", asset, err)
		}
	}

	// A machine whose git converts line endings reads the same files.
	gitIn(t, repo, "config", "core.autocrlf", "true")
	if again := indexed(t.TempDir()).Templates[id].Releases[1].Hash; again != releases[1].Hash {
		t.Errorf("with core.autocrlf=true, 1.1.0's hash is %s, want %s", again, releases[1].Hash)
	}

	// The latest release's tag moves after index.json listed it: the entry
	// would describe other files than its line's hash lets add install.
	gitIn(t, repo, "add", "index.json")
	gitIn(t, repo, "commit", "-q", "-m", "index.json for "+overview+"@1.1.0")
	write(t, manifest, strings.Replace(readFile(t, repo, overview+"/anfra-template.json"), "Shop Overview", "Store Overview", 1))
	gitIn(t, repo, "commit", "-q", "-am", "retitle")
	gitIn(t, repo, "tag", "--force", overview+"@1.1.0")
	if _, stderr, code := anfra(t, "template", "index", ".", "--id", "acme/anfra-templates"); code == 0 || !strings.Contains(stderr, "the tag moved") {
		t.Errorf("index of a moved tag exited %d: %s", code, stderr)
	}
}

// serveGitHub stands in for GitHub over TLS, for the CLI's fetcher: files
// answers each path, as it is under raw.githubusercontent.com,
// codeload.github.com or github.com.
func serveGitHub(t *testing.T, files map[string][]byte) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[r.URL.EscapedPath()]
		if !ok {
			body, ok = files[r.URL.Path]
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	saved := newTemplateFetcher
	t.Cleanup(func() { newTemplateFetcher = saved })
	cache := t.TempDir()
	newTemplateFetcher = func() templates.Fetcher {
		return &templates.IndexFetcher{RawURL: srv.URL, GitHubURL: srv.URL, ReleaseURL: srv.URL, Client: srv.Client(), CacheDir: cache}
	}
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
