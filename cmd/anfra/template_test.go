package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/sidecar/anfracanal"
	"github.com/holistics/anfra/internal/sidecar/sidecartest"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/repoformat"
	"github.com/holistics/anfra/shared/templates"
)

// The templates the tests install: shared/templates' ecommerce fixture, with
// a real DuckDB file as its data, released from a third party's repo and from
// the official one.
const (
	thirdParty     = "acme/anfra-templates/ecommerce"
	official       = templates.OfficialRepo + "/ecommerce"
	templateCommit = "3f2a9c1e5b7d4a6c8e0f1a2b3c4d5e6f7a8b9c0d"
)

// The fixtures' folders, absolute: the tests change the working directory.
var (
	templatesTestdata, _ = filepath.Abs("testdata/templates")
	sharedFixture, _     = filepath.Abs("../../shared/templates/testdata/ecommerce")
)

// templateFields are what the index says of the fields the fixture's apps use.
var templateFields = map[string]templates.Field{
	"ecommerce_orders.status":     {Kind: templates.Dimension, Type: "text", Datasets: []string{"ecommerce"}, Label: "Status", Values: map[string]string{"completed": "Paid and delivered"}},
	"ecommerce_orders.created_at": {Kind: templates.Dimension, Type: "datetime", Datasets: []string{"ecommerce"}, Label: "Created at", Synonyms: []string{"placed at"}},
	"ecommerce_orders.id":         {Kind: templates.Dimension, Type: "number", Datasets: []string{"ecommerce"}, Label: "Id"},
	"revenue":                     {Kind: templates.Metric, Type: "number", Datasets: []string{"ecommerce"}, Label: "Revenue", Synonyms: []string{"net revenue"}},
	"total_orders":                {Kind: templates.Metric, Type: "number", Datasets: []string{"ecommerce"}, Label: "Orders", Synonyms: []string{"orders count"}},
	"ecommerce_returns.reason":    {Kind: templates.Dimension, Type: "text", Datasets: []string{"ecommerce_refunds"}, Label: "Reason"},
	"ecommerce_returns.amount":    {Kind: templates.Dimension, Type: "number", Datasets: []string{"ecommerce_refunds"}, Label: "Amount"},
}

// overviewFlags map the fixture's overview app onto the test repo's sales
// dataset: a dataset, a model, fields, an expression and a value.
var overviewFlags = []string{
	"--apps", "overview.html",
	"--dataset", "ecommerce=sales",
	"--model", "ecommerce_orders=orders_fact",
	"--field", "ecommerce_orders.created_at=orders_fact.placed_at",
	"--field", "ecommerce_orders.status=orders_fact.order_status",
	"--field", "ecommerce_orders.id=orders_fact.order_id",
	"--field", "revenue=net_revenue",
	"--field", "total_orders=count(orders_fact.order_id)",
	"--value", "ecommerce_orders.status:completed=completed",
	"--value", "ecommerce_orders.status:pending=pending",
}

// templateData is the fixture's data: a DuckDB file with its orders and
// returns.
func templateData(t *testing.T) []byte {
	t.Helper()
	f, err := os.Open(filepath.Join(templatesTestdata, "ecommerce.duckdb.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// fixtureFiles are the template's files, by path: shared/templates' ecommerce
// fixture, with real data.
func fixtureFiles(t *testing.T) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	root := os.DirFS(sharedFixture)
	err := fs.WalkDir(root, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files[p], err = fs.ReadFile(root, p)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	files["example-data/ecommerce.duckdb"] = templateData(t)
	return files
}

// templateRepo is a copy of testdata/templates/repo, the test's working
// directory, with its warehouse's data, and GitHub serving served, each
// template's files by its ID. Its tests need the real sidecars.
func templateRepo(t *testing.T, served map[string]map[string][]byte) string {
	t.Helper()
	sidecartest.NeedNode(t)
	sidecartest.NeedCanal(t, anfracanal.Query)
	t.Setenv("ANFRA_HOME", t.TempDir())
	serveTemplates(t, served)
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(templatesTestdata, "repo"))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "warehouse.duckdb"), templateData(t), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	return dir
}

// bothServed serves the fixture from the official repo and a third party's.
func bothServed(t *testing.T) map[string]map[string][]byte {
	t.Helper()
	return map[string]map[string][]byte{official: fixtureFiles(t), thirdParty: fixtureFiles(t)}
}

// serveTemplates stands in for GitHub over TLS, for the CLI's fetcher: each
// repo of served has an index.json listing its templates' 1.2.0 release, at
// HEAD and at the release's commit, the release asset, and the commit's
// archive.
func serveTemplates(t *testing.T, served map[string]map[string][]byte) {
	t.Helper()
	files := map[string][]byte{}
	indexes := map[string]map[string]any{}
	for _, id := range slices.Sorted(maps.Keys(served)) {
		parts := strings.SplitN(id, "/", 3)
		repo, folder := parts[0]+"/"+parts[1], parts[2]
		tarball := templateTarball(t, folder, served[id])
		asset := "/" + repo + "/releases/download/" + folder + "@1.2.0/" + folder + ".tar.gz"
		files[asset] = tarball
		files["/"+repo+"/tar.gz/"+templateCommit] = tarball
		hash, err := templates.Template{Files: served[id]}.FilesHash()
		if err != nil {
			t.Fatal(err)
		}
		if indexes[repo] == nil {
			indexes[repo] = map[string]any{}
		}
		indexes[repo][id] = map[string]any{
			"latest":   "1.2.0",
			"releases": []map[string]string{{"version": "1.2.0", "hash": hash, "tarball": "https://github.com" + asset}},
			"fields":   templateFields,
			"models":   []string{"ecommerce_orders", "ecommerce_returns"},
		}
	}
	for repo, entries := range indexes {
		index, err := jsonkit.Marshal(map[string]any{"templates": entries})
		if err != nil {
			t.Fatal(err)
		}
		files["/"+repo+"/HEAD/index.json"] = index
		files["/"+repo+"/"+templateCommit+"/index.json"] = index
	}
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(s.Close)
	saved := newTemplateFetcher
	t.Cleanup(func() { newTemplateFetcher = saved })
	cache := t.TempDir()
	newTemplateFetcher = func() templates.Fetcher {
		return &templates.IndexFetcher{RawURL: s.URL, GitHubURL: s.URL, ReleaseURL: s.URL, Client: s.Client(), CacheDir: cache}
	}
}

// templateTarball is a repo's archive holding files under folder, as GitHub
// writes one: under one top folder, with the commit in a global header.
func templateTarball(t *testing.T, folder string, files map[string][]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	write := func(h *tar.Header, body []byte) {
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	write(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": templateCommit}, Format: tar.FormatPAX}, nil)
	for _, p := range slices.Sorted(maps.Keys(files)) {
		write(&tar.Header{Typeflag: tar.TypeReg, Name: "anfra-templates-1.2.0/" + folder + "/" + p, Mode: 0o644, Size: int64(len(files[p]))}, files[p])
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// anfra runs the CLI with args, and is its stdout, its stderr and its exit
// code.
func anfra(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(t.Context(), args, &stdout, &stderr, runOptions{})
	t.Cleanup(resetOutput)
	return stdout.String(), stderr.String(), code
}

// added runs add with args, which must succeed, and is its result.
func added(t *testing.T, args ...string) templateAddResult {
	t.Helper()
	stdout, stderr, code := anfra(t, append([]string{"template", "add", "--json"}, args...)...)
	if code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}
	var res templateAddResult
	if err := jsonkit.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("add's result %s: %v", stdout, err)
	}
	return res
}

func readFile(t *testing.T, dir, p string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// appReports are anfra validate's warnings about the repo's apps.
func appReports(t *testing.T) []string {
	t.Helper()
	stdout, stderr, code := anfra(t, "validate", "--json")
	if code != 0 {
		t.Fatalf("validate failed: %s %s", stdout, stderr)
	}
	var res struct {
		Reports []struct {
			FilePath string `json:"filePath"`
			Message  string `json:"message"`
		} `json:"reports"`
	}
	if err := jsonkit.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range res.Reports {
		out = append(out, r.FilePath+": "+r.Message)
	}
	return out
}

// runQueries runs each query of the app at p as the app declares it, on its
// dataset, and fails on any that doesn't run.
func runQueries(t *testing.T, dir, p string) {
	t.Helper()
	d, issues := repoformat.ReadAppDeclaration([]byte(readFile(t, dir, p)))
	if d == nil {
		t.Fatalf("%s has no app declaration: %v", p, issues)
	}
	for name, q := range d.Queries {
		if stdout, stderr, code := anfra(t, "query", "--dataset", q.Dataset, q.AQL); code != 0 {
			t.Errorf("%s's query %s doesn't run: %s %s", p, name, stdout, stderr)
		}
	}
}

func TestTemplateAddMapsTheAppsAndTheirQueriesRun(t *testing.T) {
	dir := templateRepo(t, bothServed(t))
	res := added(t, append([]string{official}, overviewFlags...)...)
	if !res.Ready || len(res.ToFix) != 0 || res.Install == "" || !slices.Equal(res.Files, []string{"apps/ecommerce/overview.html"}) {
		t.Fatalf("add: %+v", res)
	}
	app := readFile(t, dir, "apps/ecommerce/overview.html")
	for _, want := range []string{
		`content="sales"`, "orders_fact.placed_at | month()", "measures { revenue: net_revenue, orders: (count(orders_fact.order_id)) }",
		"orders_fact | count(orders_fact.order_id)", `"field": "orders_fact.order_status"`,
	} {
		if !strings.Contains(app, want) {
			t.Errorf("the app has no %s:\n%s", want, app)
		}
	}
	b, issue := templates.ReadAppBlock([]byte(app))
	if b == nil || b.Install != res.Install || b.Template != official || b.Version != "1.2.0" || b.Commit != templateCommit || b.Mapping.Datasets["ecommerce"] != "sales" {
		t.Errorf("the app's block %+v, %v", b, issue)
	}
	runQueries(t, dir, "apps/ecommerce/overview.html")
	if reports := appReports(t); len(reports) != 0 {
		t.Errorf("validate: %v", reports)
	}
}

func TestTemplateAddYesLeavesAnUnmatchedFieldToFix(t *testing.T) {
	dir := templateRepo(t, bothServed(t))
	res := added(t, append([]string{official, "--yes"}, withoutField(overviewFlags, "ecommerce_orders.id")...)...)
	if res.Ready || len(res.ToFix) != 1 || res.ToFix[0].App != "apps/ecommerce/overview.html" || !strings.Contains(res.ToFix[0].Problem, "ecommerce_orders.id") {
		t.Fatalf("to fix: %+v", res.ToFix)
	}
	app := readFile(t, dir, "apps/ecommerce/overview.html")
	line := strings.Split(app, "\n")[res.ToFix[0].Line-1]
	if !strings.Contains(line, "count(ecommerce_orders.id)") {
		t.Errorf("line %d isn't the field's: %s", res.ToFix[0].Line, line)
	}
	if reports := appReports(t); len(reports) == 0 || !strings.Contains(strings.Join(reports, "\n"), fmt.Sprintf("line %d", res.ToFix[0].Line)) {
		t.Errorf("validate doesn't list it: %v", reports)
	}
	edited := strings.Replace(app, "count(ecommerce_orders.id)", "count(orders_fact.order_id)", 1)
	if err := os.WriteFile(filepath.Join(dir, "apps/ecommerce/overview.html"), []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	if reports := appReports(t); len(reports) != 0 {
		t.Errorf("validate after the edit: %v", reports)
	}
}

// withoutField is flags without the --field of the template field key.
func withoutField(flags []string, key string) []string {
	var out []string
	for i := 0; i < len(flags); i++ {
		if flags[i] == "--field" && strings.HasPrefix(flags[i+1], key+"=") {
			i++
			continue
		}
		out = append(out, flags[i])
	}
	return out
}

func TestTemplateAddListsAnUnmatchedFilterFieldFirst(t *testing.T) {
	templateRepo(t, bothServed(t))
	res := added(t, append([]string{official, "--yes"}, withoutField(withoutField(overviewFlags, "ecommerce_orders.status"), "revenue")...)...)
	if len(res.ToFix) < 2 || !strings.Contains(res.ToFix[0].Problem, "ecommerce_orders.status") || !strings.Contains(res.ToFix[0].Problem, "doesn't open") {
		t.Errorf("to fix: %+v", res.ToFix)
	}
	last := res.ToFix[len(res.ToFix)-1]
	if strings.Contains(last.Problem, "doesn't open") {
		t.Errorf("a query's problem comes before an app's that doesn't open: %+v", res.ToFix)
	}
}

func TestTemplateAddWritesNothingWhenADatasetOrANameIsntMapped(t *testing.T) {
	dir := templateRepo(t, bothServed(t))
	for name, args := range map[string][]string{
		"a dataset with no target, with --yes": {official, "--apps", "returns.html", "--yes"},
		"names left out, without a terminal":   append([]string{official}, withoutField(overviewFlags, "revenue")...),
	} {
		_, stderr, code := anfra(t, append([]string{"template", "add"}, args...)...)
		if code == 0 {
			t.Errorf("%s: installed", name)
		}
		if name == "names left out, without a terminal" && !strings.Contains(stderr, "field revenue (--field), recommended: net_revenue") {
			t.Errorf("%s: %s", name, stderr)
		}
		if _, err := os.Stat(filepath.Join(dir, "apps/ecommerce")); err == nil {
			t.Errorf("%s: apps/ecommerce was written", name)
		}
	}
}

func TestTemplateAddListsANameAQueryDefinesThatYourDatasetHas(t *testing.T) {
	files := fixtureFiles(t)
	files["apps/clash.html"] = []byte("<!doctype html>\n<html>\n<head><meta name=\"anfra-datasets\" content=\"ecommerce\"><title>Clash</title>\n" +
		"<script type=\"application/anfra-app\">\n{\n  \"queries\": {\n" +
		"    \"kpis\": { \"dataset\": \"ecommerce\", \"aql\": `explore {\n      measures { net_revenue: total_orders, aov: revenue / total_orders }\n    }` },\n" +
		"    \"scaled\": { \"dataset\": \"ecommerce\", \"aql\": `const revenue = 5;\nexplore { measures { n: total_orders * revenue } }` }\n" +
		"  }\n}\n</script>\n</head>\n<body><script>const app = Anfra.loadApp();</script></body>\n</html>\n")
	dir := templateRepo(t, map[string]map[string][]byte{official: files})
	res := added(t, official, "--apps", "clash.html", "--dataset", "ecommerce=finance", "--field", "revenue=net_revenue", "--field", "total_orders=orders_count")
	app := strings.Split(readFile(t, dir, "apps/ecommerce/clash.html"), "\n")
	var found []string
	for _, f := range res.ToFix {
		found = append(found, strings.TrimSpace(app[f.Line-1])+" | "+f.Problem)
	}
	got := strings.Join(found, "\n")
	if !strings.Contains(got, "net_revenue: orders_count, aov: net_revenue / orders_count } | queries.kpis defines net_revenue") ||
		!strings.Contains(got, "const revenue = 5; | queries.scaled defines revenue") || !strings.Contains(got, "your dataset finance") {
		t.Errorf("to fix:\n%s", got)
	}
}

func TestTemplateAddPlanWritesNothing(t *testing.T) {
	dir := templateRepo(t, bothServed(t))
	stdout, stderr, code := anfra(t, "template", "add", official, "--apps", "overview.html", "--plan", "--json", "--dataset", "ecommerce=sales")
	if code != 0 {
		t.Fatalf("plan failed: %s", stderr)
	}
	var plan templates.Plan
	if err := jsonkit.Unmarshal([]byte(stdout), &plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Datasets) != 1 || len(plan.Datasets[0].Candidates) == 0 || len(plan.Fields) == 0 || len(plan.Models) != 1 || len(plan.Values) != 2 {
		t.Errorf("plan: %s", stdout)
	}
	var revenue templates.FieldPlan
	for _, f := range plan.Fields {
		if f.Field == "revenue" {
			revenue = f
		}
	}
	if revenue.Target != "net_revenue" || len(revenue.Candidates) == 0 {
		t.Errorf("revenue: %+v", revenue)
	}
	if !slices.ContainsFunc(plan.Unmatched, func(n templates.Name) bool { return n.Kind == templates.ValueName }) {
		t.Errorf("unmatched: %+v", plan.Unmatched)
	}
	if _, err := os.Stat(filepath.Join(dir, "apps/ecommerce")); err == nil {
		t.Error("--plan wrote apps/ecommerce")
	}
}

func TestTemplateAddInstallsTheModelingAndDataTheAppsRunOn(t *testing.T) {
	dir := templateRepo(t, bothServed(t))
	res := added(t, official, "--modeling", "--data", "--apps", "overview.html")
	if !slices.Contains(res.Files, "example-data/ecommerce.duckdb") || !slices.Equal(res.DataSources, []string{"ecommerce"}) || !res.Ready {
		t.Fatalf("add: %+v", res)
	}
	tpl := fixtureFiles(t)
	if app, _ := templates.ReadAppBlock([]byte(readFile(t, dir, "apps/ecommerce/overview.html"))); app == nil ||
		templates.Hash([]byte(readFile(t, dir, "apps/ecommerce/overview.html"))) != templates.Hash(tpl["apps/overview.html"]) {
		t.Error("the app isn't copied as it is")
	}
	runQueries(t, dir, "apps/ecommerce/overview.html")
}

func TestTemplateAddFromAFolderWritesItsNameAlone(t *testing.T) {
	dir := templateRepo(t, nil)
	folder := templateFolder(t)
	parent := filepath.Dir(folder)
	if _, stderr, code := anfra(t, append([]string{"template", "add", folder}, overviewFlags...)...); code == 0 || !strings.Contains(stderr, "--untrusted") {
		t.Errorf("a folder installed without --untrusted: %s", stderr)
	}
	relative, err := filepath.Rel(dir, folder)
	if err != nil {
		t.Fatal(err)
	}
	for i, arg := range []string{folder, relative} {
		into := fmt.Sprintf("apps/local-%d", i)
		_, stderr, code := anfra(t, append([]string{"template", "add", arg, "--untrusted", "--into", into}, overviewFlags...)...)
		if code != 0 || !strings.Contains(stderr, "Be careful installing third-party templates") {
			t.Fatalf("add %s: %d %s", arg, code, stderr)
		}
		app := readFile(t, dir, into+"/overview.html")
		b, _ := templates.ReadAppBlock([]byte(app))
		if b == nil || b.Template != "local:shop-overview" || b.Version != "" || b.Commit != "" || strings.Contains(app, parent) {
			t.Errorf("%s's block %+v", arg, b)
		}
	}
}

func TestTemplateAddFromAFolderRecommendsFromItsOwnModeling(t *testing.T) {
	templateRepo(t, nil)
	stdout, stderr, code := anfra(t, "template", "add", templateFolder(t), "--untrusted", "--apps", "overview.html", "--plan", "--json", "--dataset", "ecommerce=finance")
	if code != 0 {
		t.Fatalf("plan failed: %s", stderr)
	}
	var plan templates.Plan
	if err := jsonkit.Unmarshal([]byte(stdout), &plan); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(plan.Fields, func(f templates.FieldPlan) bool { return f.Field == "revenue" })
	if i < 0 || plan.Fields[i].Kind != templates.Metric || plan.Fields[i].Type != "number" || plan.Fields[i].Target != "revenue" {
		t.Errorf("plan: %s", stdout)
	}
}

func TestTemplateAddFromAnUnfinishedFolder(t *testing.T) {
	templateRepo(t, nil)
	folder := templateFolder(t)
	plan := func() (string, string, int) {
		return anfra(t, "template", "add", folder, "--untrusted", "--apps", "overview.html", "--plan", "--json", "--dataset", "ecommerce=finance")
	}

	// An app the install doesn't pick may be half-written.
	write(t, filepath.Join(folder, "apps", "draft.html"), `<script type="application/anfra-app">{ "queries": {{ }</script>`)
	if _, stderr, code := plan(); code != 0 {
		t.Errorf("a broken app the install didn't pick failed the plan: %s", stderr)
	}
	if _, stderr, code := anfra(t, "template", "add", folder, "--untrusted", "--apps", "draft.html", "--plan", "--json", "--dataset", "ecommerce=finance"); code == 0 || !strings.Contains(stderr, "draft.html") {
		t.Errorf("planning the broken app exited %d: %s", code, stderr)
	}

	// A manifest that doesn't read leaves the fields without meaning, and says so.
	manifest := filepath.Join(folder, "anfra-template.json")
	write(t, manifest, strings.Replace(readFile(t, folder, "anfra-template.json"), `"title"`, `"colour": "x", "title"`, 1))
	if _, stderr, code := plan(); code != 0 || !strings.Contains(stderr, "template_manifest_unread") {
		t.Errorf("a manifest that doesn't read exited %d: %s", code, stderr)
	}

	// A data source the template can't ship says why.
	sources := filepath.Join(folder, ".anfra", "data_sources.yml")
	write(t, sources, strings.Replace(readFile(t, folder, ".anfra/data_sources.yml"), "?access_mode=read_only&enable_external_access=false", "", 1))
	if _, stderr, code := plan(); code == 0 || !strings.Contains(stderr, "read-only") {
		t.Errorf("a data source that isn't read-only exited %d: %s", code, stderr)
	}
}

// A commit that is no release's is described from its own files: the index
// at that commit describes its latest release, whose fields may be others.
func TestTemplateAddOfACommitThatIsNoReleaseRecommendsFromItsOwnModeling(t *testing.T) {
	templateRepo(t, nil)
	released := fixtureFiles(t)
	hash, err := templates.Template{Files: released}.FilesHash()
	if err != nil {
		t.Fatal(err)
	}
	index, err := jsonkit.Marshal(map[string]any{"templates": map[string]any{thirdParty: map[string]any{
		"latest":   "1.2.0",
		"releases": []map[string]string{{"version": "1.2.0", "hash": hash, "tarball": "https://github.com/x/y/releases/download/t/t.tar.gz"}},
		"fields":   map[string]templates.Field{"revenue": {Kind: templates.Dimension, Type: "text", Datasets: []string{"ecommerce"}}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.SplitN(thirdParty, "/", 3)
	repo, folder := parts[0]+"/"+parts[1], parts[2]
	since := maps.Clone(released)
	since["apps/overview.html"] = append(slices.Clone(since["apps/overview.html"]), "<!-- since the release -->"...)
	serveGitHub(t, map[string][]byte{
		"/" + repo + "/tar.gz/" + templateCommit:          templateTarball(t, folder, since),
		"/" + repo + "/" + templateCommit + "/index.json": index,
	})
	stdout, stderr, code := anfra(t, "template", "add", thirdParty+"#"+templateCommit, "--untrusted", "--apps", "overview.html", "--plan", "--json", "--dataset", "ecommerce=finance")
	if code != 0 {
		t.Fatalf("plan failed: %s", stderr)
	}
	var plan templates.Plan
	if err := jsonkit.Unmarshal([]byte(stdout), &plan); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(plan.Fields, func(f templates.FieldPlan) bool { return f.Field == "revenue" })
	if i < 0 || plan.Fields[i].Kind != templates.Metric || plan.Fields[i].Type != "number" {
		t.Errorf("the plan takes revenue for what the index at the commit says of another release, not for the metric the commit's own modeling has: %s", stdout)
	}
}

// templateFolder is the fixture template written to a folder named
// shop-overview.
func templateFolder(t *testing.T) string {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "shop-overview")
	for p, content := range fixtureFiles(t) {
		f := filepath.Join(folder, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(f), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return folder
}

func TestTemplateAddWithNoAppHintsAtAWayToTakeItBack(t *testing.T) {
	templateRepo(t, bothServed(t))
	hinted := func(res templateAddResult) []string {
		var out []string
		for _, h := range res.Hints {
			for i, part := range strings.Split(h, "`") {
				if i%2 == 1 && strings.HasPrefix(part, "anfra template remove ") {
					out = append(out, part)
				}
			}
		}
		return out
	}

	res := added(t, official, "--modeling", "--data", "--apps", "none")
	commands := hinted(res)
	if len(commands) != 1 {
		t.Fatalf("hints %q name no remove", res.Hints)
	}
	if got := removedResult(t, append(strings.Fields(commands[0])[3:], "--modeling")...); !slices.Contains(got.Deleted, "models/ecommerce/orders.model.aml") {
		t.Errorf("%s: %+v", commands[0], got)
	}

	res = added(t, templateFolder(t), "--untrusted", "--modeling", "--data", "--apps", "none")
	if commands := hinted(res); len(commands) > 0 || !strings.Contains(strings.Join(res.Hints, " "), "yourself") {
		t.Errorf("a folder's hints %q", res.Hints)
	}
}

func TestTemplateAddRefusesAThirdPartysTemplateWithoutUntrusted(t *testing.T) {
	dir := templateRepo(t, bothServed(t))
	for _, ref := range []string{thirdParty, official + "#" + templateCommit} {
		if _, stderr, code := anfra(t, append([]string{"template", "add", ref}, overviewFlags...)...); code == 0 || !strings.Contains(stderr, "--untrusted") {
			t.Errorf("%s installed without --untrusted: %s", ref, stderr)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "apps/ecommerce")); err == nil {
		t.Fatal("apps/ecommerce was written")
	}
	if res := added(t, append([]string{thirdParty, "--untrusted"}, overviewFlags...)...); res.Template != thirdParty {
		t.Errorf("add: %+v", res)
	}
}

func TestTemplateAddWritesNothingThroughALinkOutOfTheRepo(t *testing.T) {
	dir := templateRepo(t, bothServed(t))
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "apps", "linked")); err != nil {
		t.Fatal(err)
	}
	if _, _, code := anfra(t, append([]string{"template", "add", official, "--into", "apps/linked/shop"}, overviewFlags...)...); code == 0 {
		t.Error("installed through a link")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("written outside the repo: %v", entries)
	}
}

func TestTemplateHelpDescribesItsCommands(t *testing.T) {
	stdout, _, code := anfra(t, "template", "--help")
	if code != 0 || strings.Contains(stdout, "map ") {
		t.Errorf("help: %s", stdout)
	}
	for _, c := range []string{"add", "remove", "init", "new", "check", "index", "release"} {
		if !strings.Contains(stdout, "anfra template "+c) {
			t.Errorf("help doesn't describe %s: %s", c, stdout)
		}
	}
}

// The CLI reads app declarations as text: it links no JavaScript runtime to
// run the SDK's declaration reader.
func TestTheCLILinksNoDeclarationReader(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, dep := range strings.Fields(string(out)) {
		if strings.Contains(dep, "sdkscript") || strings.Contains(dep, "wazero") || strings.Contains(dep, "quickjs") {
			t.Errorf("the CLI links %s", dep)
		}
	}
}

// removedResult runs remove with args, which must succeed, and is its result.
func removedResult(t *testing.T, args ...string) templateRemoveResult {
	t.Helper()
	stdout, stderr, code := anfra(t, append([]string{"template", "remove", "--json"}, args...)...)
	if code != 0 {
		t.Fatalf("remove failed: %s", stderr)
	}
	var res templateRemoveResult
	if err := jsonkit.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("remove's result %s: %v", stdout, err)
	}
	return res
}

func keptPaths(res templateRemoveResult) []string {
	var out []string
	for _, k := range res.Kept {
		out = append(out, k.Path)
	}
	return out
}

func writeRepoFile(t *testing.T, dir, p, content string) {
	t.Helper()
	f := filepath.Join(dir, filepath.FromSlash(p))
	if err := os.MkdirAll(filepath.Dir(f), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTemplateRemoveDeletesTheAppsYouDidntEdit(t *testing.T) {
	dir := templateRepo(t, bothServed(t))
	res := added(t, official, "--modeling", "--data")
	overview := readFile(t, dir, "apps/ecommerce/overview.html")
	writeRepoFile(t, dir, "apps/moved/renamed.html", overview)
	if err := os.Remove(filepath.Join(dir, "apps/ecommerce/overview.html")); err != nil {
		t.Fatal(err)
	}
	writeRepoFile(t, dir, "apps/ecommerce/refunds.html", readFile(t, dir, "apps/ecommerce/refunds.html")+"<!-- mine -->\n")
	writeRepoFile(t, dir, "apps/copy.html", readFile(t, dir, "apps/ecommerce/returns.html"))

	removed := removedResult(t, res.Install)
	if want := []string{"apps/ecommerce/mixed.html", "apps/moved/renamed.html"}; !slices.Equal(removed.Deleted, want) {
		t.Errorf("deleted %v, want %v", removed.Deleted, want)
	}
	kept := keptPaths(removed)
	for _, p := range []string{"apps/copy.html", "apps/ecommerce/refunds.html", "apps/ecommerce/returns.html", "models/ecommerce/orders.model.aml", "example-data/ecommerce.duckdb"} {
		if !slices.Contains(kept, p) {
			t.Errorf("%s isn't kept: %+v", p, removed.Kept)
		}
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("%s is gone", p)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "apps/moved")); err == nil {
		t.Error("the folder the moved app left empty is still there")
	}
}

func TestTemplateRemoveDeletesTheModelingAndDataNothingUses(t *testing.T) {
	dir := templateRepo(t, bothServed(t))
	res := added(t, official, "--modeling", "--data", "--apps", "overview.html")
	tpl := fixtureFiles(t)
	writeRepoFile(t, dir, "models/ecommerce/returns.model.aml", string(tpl["models/ecommerce/returns.model.aml"])+"\n")

	removed := removedResult(t, res.Install, "--modeling")
	for _, p := range []string{"apps/ecommerce/overview.html", "datasets/ecommerce/ecommerce.dataset.aml", "datasets/ecommerce/returns.dataset.aml", "models/ecommerce/orders.model.aml", "example-data/ecommerce.duckdb"} {
		if !slices.Contains(removed.Deleted, p) {
			t.Errorf("%s isn't deleted: %+v", p, removed)
		}
	}
	if !slices.Equal(keptPaths(removed), []string{"models/ecommerce/returns.model.aml"}) || !slices.Equal(removed.DataSources, []string{"ecommerce"}) {
		t.Errorf("remove: %+v", removed)
	}
	if strings.Contains(readFile(t, dir, ".anfra/data_sources.yml"), "ecommerce") {
		t.Error("the data source is still there")
	}
}

func TestTemplateRemoveKeepsModelingThatIsUsedOrUnconfirmed(t *testing.T) {
	dir := templateRepo(t, bothServed(t))
	res := added(t, official, "--modeling", "--data", "--apps", "overview.html")
	unconfirmed := removedResult(t, res.Install)
	if !slices.Contains(keptPaths(unconfirmed), "models/ecommerce/orders.model.aml") || slices.Contains(unconfirmed.Deleted, "example-data/ecommerce.duckdb") {
		t.Errorf("deleted without --modeling: %+v", unconfirmed)
	}

	writeRepoFile(t, dir, "datasets/mine.dataset.aml", "Dataset mine {\n  data_source_name: 'ecommerce'\n  models: [ecommerce_orders]\n  relationships: []\n}\n")
	used := removedResult(t, official+"@1.2.0", "--modeling")
	if len(used.Deleted) != 0 || !slices.Contains(keptPaths(used), "models/ecommerce/orders.model.aml") {
		t.Errorf("deleted what your dataset uses: %+v", used)
	}

	serveTemplates(t, nil)
	if err := os.Remove(filepath.Join(dir, "datasets/mine.dataset.aml")); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := anfra(t, "template", "remove", official+"@1.2.0", "--modeling")
	if code != 0 || !strings.Contains(stderr, "fetched") {
		t.Errorf("with the template unreachable: %d %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "models/ecommerce/orders.model.aml")); err != nil {
		t.Error("deleted with the template unreachable")
	}
}

func TestTemplateRemoveRefusesAFolderOfSeveralInstalls(t *testing.T) {
	dir := templateRepo(t, bothServed(t))
	added(t, append([]string{official, "--into", "apps/shop/a"}, overviewFlags...)...)
	added(t, append([]string{official, "--into", "apps/shop/b"}, overviewFlags...)...)
	if _, stderr, code := anfra(t, "template", "remove", "apps/shop"); code == 0 || !strings.Contains(stderr, "2 installs") {
		t.Errorf("remove a folder of two installs: %d %s", code, stderr)
	}
	if res := removedResult(t, "apps/shop/a"); !slices.Equal(res.Deleted, []string{"apps/shop/a/overview.html"}) {
		t.Errorf("remove a folder of one: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(dir, "apps/shop/b/overview.html")); err != nil {
		t.Error("the other install's app is gone")
	}
}

func TestTemplateRemoveByTemplateLeavesTheAppsOfOtherInstalls(t *testing.T) {
	dir := templateRepo(t, bothServed(t))
	added(t, official, "--modeling", "--data", "--apps", "none")
	added(t, append([]string{official, "--into", "apps/mine"}, overviewFlags...)...)

	res := removedResult(t, official+"@1.2.0", "--modeling")
	if res.Install != "" || slices.Contains(res.Deleted, "apps/mine/overview.html") || !slices.Contains(res.Deleted, "models/ecommerce/orders.model.aml") {
		t.Errorf("remove by template: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(dir, "apps/mine/overview.html")); err != nil {
		t.Error("the mapped install's app is gone")
	}
	if _, stderr, code := anfra(t, "template", "remove", official); code == 0 || !strings.Contains(stderr, "@<version>") {
		t.Errorf("remove by template without a version: %d %s", code, stderr)
	}
}

func TestTemplateRemoveByTemplateRefusesWhileAppsOfItsModelingStay(t *testing.T) {
	dir := templateRepo(t, bothServed(t))
	res := added(t, official, "--modeling", "--data", "--apps", "overview.html")
	// An app of an older template, which listed no dataset, says nothing of what it uses.
	overview := readFile(t, dir, "apps/ecommerce/overview.html")
	writeRepoFile(t, dir, "apps/ecommerce/overview.html", regexp.MustCompile(`<meta name="anfra-datasets"[^>]*>`).ReplaceAllString(overview, ""))

	_, stderr, code := anfra(t, "template", "remove", official+"@1.2.0", "--modeling")
	if code == 0 || !strings.Contains(stderr, res.Install) {
		t.Errorf("remove by template with the install's app left: %d %s", code, stderr)
	}
	for _, p := range []string{"apps/ecommerce/overview.html", "models/ecommerce/orders.model.aml", "example-data/ecommerce.duckdb"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("%s is gone", p)
		}
	}
}

func TestTemplateAddWithNoAppIgnoresTheAppFolder(t *testing.T) {
	templateRepo(t, bothServed(t))
	added(t, append([]string{official, "--into", "apps/ecommerce"}, overviewFlags...)...)
	added(t, official, "--modeling", "--data", "--apps", "none")
	added(t, official, "--modeling", "--data", "--apps", "none")
}

func TestTemplateAddGivesAnExplorerTheDatasetsPicked(t *testing.T) {
	catalog := templates.OfficialRepo + "/catalog"
	dir := templateRepo(t, map[string]map[string][]byte{catalog: {
		"anfra-template.json": []byte(`{"title": "Catalog", "version": "1.2.0"}`),
		"apps/catalog.html":   []byte("<!doctype html>\n<html>\n<head><meta name=\"anfra-datasets\" content=\"\"><title>Catalog</title></head>\n<body><script>Anfra.createApp();</script></body>\n</html>\n"),
	}})
	if _, stderr, code := anfra(t, "template", "add", catalog); code == 0 || !strings.Contains(stderr, "--datasets") {
		t.Errorf("an explorer installed without --datasets: %s", stderr)
	}
	added(t, catalog, "--datasets", "sales")
	if got := repoformat.AppDatasets([]byte(readFile(t, dir, "apps/catalog/catalog.html"))); !slices.Equal(got, []string{"sales"}) {
		t.Errorf("the explorer lists %v", got)
	}
	if reports := strings.Join(appReports(t), "\n"); !strings.Contains(reports, "dataset finance, so it can't use it") {
		t.Errorf("validate: %s", reports)
	}
}
