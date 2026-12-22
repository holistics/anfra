package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/sidecar/anfranode/anfranodetest"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/templates"
)

// The template the tests install: shared/templates' ecommerce fixture, served
// as its index and release tarball serve it.
const (
	templateID      = "acme/anfra-templates/ecommerce"
	templateInstall = "ecommerce"
	templateFolder  = "apps/" + templateInstall
)

// templateFields are what the index says of the fields the fixture's apps use.
var templateFields = map[string]templates.Field{
	"ecommerce_orders.status": {Kind: templates.Dimension, Type: "text", Datasets: []string{"ecommerce"}, Label: "Status",
		Values:   map[string]string{"completed": "Order paid and delivered"},
		Controls: []templates.Control{{App: "overview.html", Call: "createFilter", Value: "pending"}}},
	"ecommerce_orders.created_at": {Kind: templates.Dimension, Type: "datetime", Datasets: []string{"ecommerce"}, Label: "Created at",
		Synonyms: []string{"order date", "placed at"}},
	"ecommerce_orders.total": {Kind: templates.Dimension, Type: "number", Datasets: []string{"ecommerce"}, Label: "Total",
		Synonyms: []string{"amount", "order value"}},
	"revenue": {Kind: templates.Metric, Type: "number", Datasets: []string{"ecommerce"}, Label: "Revenue",
		Synonyms: []string{"net sales", "net revenue"}, Definition: "sum(ecommerce_orders.total)"},
	"total_orders": {Kind: templates.Metric, Type: "number", Datasets: []string{"ecommerce"}, Label: "Orders",
		Synonyms: []string{"order count"}, Definition: "count(ecommerce_orders.id)"},
	"aov": {Kind: templates.Metric, Type: "number", Datasets: []string{"ecommerce"}, Label: "AOV",
		Synonyms: []string{"average order value"}, Definition: "revenue / total_orders"},
	"ecommerce_returns.reason": {Kind: templates.Dimension, Type: "text", Datasets: []string{"ecommerce_refunds"}, Label: "Reason",
		Values: map[string]string{"damaged": "Arrived broken", "late": "Arrived after the promised date"}},
	"ecommerce_returns.id":     {Kind: templates.Dimension, Type: "number", Datasets: []string{"ecommerce_refunds"}, Label: "ID"},
	"ecommerce_returns.amount": {Kind: templates.Dimension, Type: "number", Datasets: []string{"ecommerce_refunds"}, Label: "Amount"},
}

// mappingFlags map both of the fixture's apps onto the test repo: its
// template datasets onto two datasets of the repo.
var mappingFlags = []string{
	"--dataset", "ecommerce=sales", "--dataset", "ecommerce_refunds=refunds",
	"--field", "ecommerce_orders.status=orders.status",
	"--field", "ecommerce_orders.created_at=orders.placed_at",
	"--field", "ecommerce_orders.total=orders.amount",
	"--field", "revenue=net_revenue",
	"--field", "total_orders=orders_count",
	"--field", "aov=net_revenue / orders_count",
	"--field", "ecommerce_returns.reason=returns.cause",
	"--field", "ecommerce_returns.id=returns.id",
	"--field", "ecommerce_returns.amount=returns.amount",
	"--value", "ecommerce_orders.status:completed=delivered",
	"--value", "ecommerce_returns.reason:late=overdue",
}

// templateRepo is a copy of testdata/templates/repo, the test's working
// directory, with the fixture template served from its index. Its tests need
// an anfra-node with the template calls.
func templateRepo(t *testing.T) string {
	t.Helper()
	return templateRepoServing(t, "testdata/templates/repo", map[string]map[string][]byte{templateID: fixtureFiles(t)})
}

// templateRepoServing is a copy of the repo at from, the test's working
// directory, with each template of served, its files by path, in its repo's
// index.
func templateRepoServing(t *testing.T, from string, served map[string]map[string][]byte) string {
	t.Helper()
	anfranodetest.Start(t)
	t.Setenv("ANFRA_HOME", t.TempDir())
	t.Setenv("ANFRA_SIDECAR_SKIP_VERSION_CHECK", "1")
	serveTemplates(t, served)
	dir := t.TempDir()
	if from != "" {
		if err := os.CopyFS(dir, os.DirFS(from)); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	return dir
}

// fixtureFiles are shared/templates' ecommerce fixture's files, by path.
func fixtureFiles(t *testing.T) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	root := os.DirFS("../../shared/templates/testdata/ecommerce")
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
	return files
}

// serveTemplates stands in for GitHub, for the CLI's fetcher: each repo of
// the templates serves an index.json at HEAD, listing each of its templates
// with its 1.2.0 release of the files given, a release asset.
func serveTemplates(t *testing.T, served map[string]map[string][]byte) {
	t.Helper()
	files := map[string][]byte{}
	indexes := map[string]map[string]any{}
	for _, id := range slices.Sorted(maps.Keys(served)) {
		parts := strings.SplitN(id, "/", 3)
		repo, folder := parts[0]+"/"+parts[1], parts[2]
		var b bytes.Buffer
		gz := gzip.NewWriter(&b)
		tw := tar.NewWriter(gz)
		for _, p := range slices.Sorted(maps.Keys(served[id])) {
			content := served[id][p]
			if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "anfra-templates-1.2.0/" + folder + "/" + p, Mode: 0o644, Size: int64(len(content))}); err != nil {
				t.Fatal(err)
			}
			if _, err := tw.Write(content); err != nil {
				t.Fatal(err)
			}
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		tarball := "/" + repo + "/releases/download/" + folder + "@1.2.0/" + folder + "_v1.2.0.tar.gz"
		files[tarball] = b.Bytes()
		sum := sha256.Sum256(b.Bytes())
		if indexes[repo] == nil {
			indexes[repo] = map[string]any{}
		}
		indexes[repo][id] = map[string]any{
			"latest": "1.2.0",
			"releases": []map[string]string{{
				"version": "1.2.0", "commit": "3f2a9c1", "tarball": "https://github.com" + tarball, "sha256": hex.EncodeToString(sum[:]),
			}},
			"fields": templateFields,
		}
	}
	for repo, entries := range indexes {
		index, err := jsonkit.Marshal(map[string]any{"templates": entries})
		if err != nil {
			t.Fatal(err)
		}
		files["/"+repo+"/HEAD/index.json"] = index
	}
	serveGitHub(t, func(p string) ([]byte, bool) {
		body, ok := files[p]
		return body, ok
	})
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

func readRecord(t *testing.T, dir string) templates.Record {
	t.Helper()
	r, err := templates.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// unmarked is an installed app without the anfra-template meta add wrote.
func unmarked(app, file string) string {
	return strings.Replace(app, `<meta name="anfra-template" content="`+templateInstall+"/"+file+`">`, "", 1)
}

func readFile(t *testing.T, dir, p string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTemplateAddMapsTheAppsWithFlags(t *testing.T) {
	dir := templateRepo(t)
	_, stderr, code := anfra(t, append([]string{"template", "add", templateID, "--json"}, mappingFlags...)...)
	if code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}

	overview := readFile(t, dir, templateFolder+"/overview.html")
	for _, want := range []string{
		"Anfra.dataset('sales')", `Anfra.dataset("refunds")`, "aql`orders.status`", "orders.placed_at | month()",
		"(net_revenue / orders_count)", "orders.status == 'delivered'", `returns.cause in ['damaged', "overdue"]`,
	} {
		if !strings.Contains(overview, want) {
			t.Errorf("overview.html has no %s:\n%s", want, overview)
		}
	}
	if refunds := readFile(t, dir, templateFolder+"/refunds.html"); !strings.Contains(refunds, "Anfra.dataset('refunds')") || !strings.Contains(refunds, "sum(returns.amount)") {
		t.Errorf("refunds.html isn't mapped:\n%s", refunds)
	}
	for app, want := range map[string][]string{"overview.html": {"refunds", "sales"}, "refunds.html": {"refunds"}} {
		if got := appDatasets(t, dir, templateFolder+"/"+app); !slices.Equal(got, want) {
			t.Errorf("%s lists %v, want %v", app, got, want)
		}
	}

	in, ok := readRecord(t, dir).Installs[templateInstall]
	if !ok {
		t.Fatalf("the record has no install %s", templateInstall)
	}
	if in.Template != templateID || in.Version != "1.2.0" || in.Commit != "3f2a9c1" || !slices.Equal(in.Parts.Apps, []string{"overview.html", "refunds.html"}) || in.Parts.Modeling || in.Parts.Data {
		t.Errorf("install %+v", in)
	}
	if want := map[string]string{"ecommerce": "sales", "ecommerce_refunds": "refunds"}; !maps.Equal(in.Mapping.Datasets, want) {
		t.Errorf("mapping.datasets %v, want %v", in.Mapping.Datasets, want)
	}
	if in.Mapping.Fields["aov"] != "net_revenue / orders_count" || len(in.Mapping.Fields) != 9 {
		t.Errorf("mapping.fields %v", in.Mapping.Fields)
	}
	if in.Mapping.Values["ecommerce_orders.status"]["completed"] != "delivered" || in.Mapping.Values["ecommerce_returns.reason"]["late"] != "overdue" {
		t.Errorf("mapping.values %v", in.Mapping.Values)
	}
	for _, p := range []string{templateFolder + "/overview.html", templateFolder + "/refunds.html"} {
		if in.Files[p].Hash != templates.Hash([]byte(readFile(t, dir, p))) {
			t.Errorf("the record's hash of %s isn't the file's", p)
		}
	}
}

func TestTemplateAddInstallsOnlyTheAppsPicked(t *testing.T) {
	dir := templateRepo(t)
	_, stderr, code := anfra(t, append([]string{"template", "add", templateID, "--apps", "overview.html"}, mappingFlags...)...)
	if code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, templateFolder, "refunds.html")); err == nil {
		t.Errorf("refunds.html was installed")
	}
	in := readRecord(t, dir).Installs[templateInstall]
	if !slices.Equal(in.Parts.Apps, []string{"overview.html"}) || len(in.Files) != 1 {
		t.Errorf("install %+v, want overview.html alone", in)
	}
	if _, ok := in.Mapping.Fields["ecommerce_returns.amount"]; ok {
		t.Errorf("recorded refunds.html's field ecommerce_returns.amount: %v", in.Mapping.Fields)
	}
}

func TestTemplateAddReadsEachTemplatesOwnRepoIndex(t *testing.T) {
	const otherID = "globex/shop-templates/ecommerce"
	dir := templateRepoServing(t, "testdata/templates/repo", map[string]map[string][]byte{templateID: fixtureFiles(t), otherID: fixtureFiles(t)})
	for _, add := range [][]string{{templateID}, {otherID, "--into", "apps/globex"}} {
		if _, stderr, code := anfra(t, append(append([]string{"template", "add"}, add...), mappingFlags...)...); code != 0 {
			t.Fatalf("add %s failed: %s", add[0], stderr)
		}
	}
	installs := readRecord(t, dir).Installs
	if installs[templateInstall].Template != templateID || installs[templateInstall+"-2"].Template != otherID {
		t.Errorf("installs %v", slices.Sorted(maps.Keys(installs)))
	}

	for ref, names := range map[string][]string{
		"globex/anfra-templates/ecommerce": {"no index.json in globex/anfra-templates", "public", "anfra template index"},
		templateID + "#wip":                {"no index.json in acme/anfra-templates#wip", "anfra template index"},
	} {
		_, stderr, code := anfra(t, append([]string{"template", "add", ref, "--into", "apps/elsewhere"}, mappingFlags...)...)
		for _, name := range names {
			if code == 0 || !strings.Contains(stderr, name) {
				t.Errorf("add %s = %d, %s; want an error saying %q", ref, code, stderr, name)
			}
		}
	}
}

// A second install of a template is refused its folder, and named apart
// from the first with --into.
func TestTemplateAddRefusesAnExistingFolder(t *testing.T) {
	dir := templateRepo(t)
	if _, stderr, code := anfra(t, append([]string{"template", "add", templateID}, mappingFlags...)...); code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}
	before := readFile(t, dir, templates.RecordFile)
	_, stderr, code := anfra(t, append([]string{"template", "add", templateID}, mappingFlags...)...)
	if code == 0 || !strings.Contains(stderr, "--into") {
		t.Fatalf("add into an existing folder: exit %d, %s", code, stderr)
	}
	if readFile(t, dir, templates.RecordFile) != before {
		t.Errorf("the refused add changed the record")
	}

	_, stderr, code = anfra(t, append([]string{"template", "add", templateID, "--into", "apps/shop"}, mappingFlags...)...)
	if code != 0 {
		t.Fatalf("add --into: %s", stderr)
	}
	in, ok := readRecord(t, dir).Installs[templateInstall+"-2"]
	if !ok {
		t.Fatalf("no install %s-2", templateInstall)
	}
	if _, ok := in.Files["apps/shop/overview.html"]; !ok {
		t.Errorf("the install's apps aren't in apps/shop: %+v", in.Files)
	}
}

func TestTemplateAddFailsNamingTheFieldsWithNoTarget(t *testing.T) {
	templateRepo(t)
	_, stderr, code := anfra(t, "template", "add", templateID, "--dataset", "ecommerce=sales", "--dataset", "ecommerce_refunds=refunds")
	if code == 0 || !strings.Contains(stderr, "ecommerce_orders.status") {
		t.Fatalf("add without fields: exit %d, %s", code, stderr)
	}
}

// A re-map merges into the user's edits, and remove keeps an edited file.
func TestTemplateMapMergesEditsAndRemoveKeepsThem(t *testing.T) {
	dir := templateRepo(t)
	if _, stderr, code := anfra(t, append([]string{"template", "add", templateID}, mappingFlags...)...); code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}
	overview := filepath.Join(dir, templateFolder, "overview.html")
	edited := strings.Replace(readFile(t, dir, templateFolder+"/overview.html"), "<h1>Overview</h1>", "<h1>Our shop</h1>", 1)
	if err := os.WriteFile(overview, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}

	_, stderr, code := anfra(t, "template", "map", templateInstall, "--field", "revenue=sum(orders.amount)")
	if code != 0 {
		t.Fatalf("map failed: %s", stderr)
	}
	got := readFile(t, dir, templateFolder+"/overview.html")
	if !strings.Contains(got, "<h1>Our shop</h1>") || !strings.Contains(got, "(sum(orders.amount))") || strings.Contains(got, "<<<<<<<") {
		t.Errorf("overview.html after map:\n%s", got)
	}
	if in := readRecord(t, dir).Installs[templateInstall]; in.Mapping.Fields["revenue"] != "sum(orders.amount)" || in.Mapping.Fields["aov"] != "net_revenue / orders_count" {
		t.Errorf("mapping after map: %v", in.Mapping.Fields)
	}

	_, stderr, code = anfra(t, "template", "remove", templateInstall)
	if code != 0 {
		t.Fatalf("remove failed: %s", stderr)
	}
	if _, err := os.Stat(overview); err != nil || !strings.Contains(stderr, "overview.html") {
		t.Errorf("the edited overview.html wasn't kept with a warning: %v, %s", err, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, templateFolder, "refunds.html")); err == nil {
		t.Errorf("the unedited refunds.html wasn't deleted")
	}
	if len(readRecord(t, dir).Installs) != 0 {
		t.Errorf("the entry is still recorded")
	}
}

// map --apps drops an app by remove's rules, and maps one added.
func TestTemplateMapChangesTheApps(t *testing.T) {
	dir := templateRepo(t)
	if _, stderr, code := anfra(t, append([]string{"template", "add", templateID, "--apps", "overview.html"}, mappingFlags...)...); code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}
	_, stderr, code := anfra(t, "template", "map", templateInstall, "--apps", "refunds.html", "--field", "ecommerce_returns.amount=returns.amount")
	if code != 0 {
		t.Fatalf("map failed: %s", stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, templateFolder, "overview.html")); err == nil {
		t.Errorf("the unedited overview.html, dropped, wasn't deleted")
	}
	if !strings.Contains(readFile(t, dir, templateFolder+"/refunds.html"), "sum(returns.amount)") {
		t.Errorf("refunds.html wasn't added mapped")
	}
	if in := readRecord(t, dir).Installs[templateInstall]; !slices.Equal(in.Parts.Apps, []string{"refunds.html"}) {
		t.Errorf("parts after map: %+v", in.Parts)
	}
}

// map with --plan and --yes plans the apps kept: a template dataset only a
// dropped app used is no longer the install's, unless --dataset names it.
func TestTemplateMapPlansTheAppsKept(t *testing.T) {
	dir := templateRepo(t)
	templateData(t)
	if _, stderr, code := anfra(t, append([]string{"template", "add", templateID, "--apps", "overview.html"}, mappingFlags...)...); code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}

	stdout, stderr, code := anfra(t, "template", "map", templateInstall, "--apps", "refunds.html", "--plan", "--json")
	if code != 0 {
		t.Fatalf("map --plan failed: %s", stderr)
	}
	var plan templates.Plan
	if err := jsonkit.Unmarshal([]byte(stdout), &plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Datasets) != 1 || plan.Datasets[0].Dataset != "ecommerce_refunds" || plan.Datasets[0].Chosen != "refunds" {
		t.Errorf("map --plan datasets %+v", plan.Datasets)
	}

	_, stderr, code = anfra(t, "template", "map", templateInstall, "--apps", "refunds.html", "--dataset", "ecommerce=sales", "--plan")
	if code == 0 || !strings.Contains(stderr, "use no template dataset ecommerce") {
		t.Errorf("map --plan with --dataset for a dropped app's dataset: exit %d, %s", code, stderr)
	}

	_, stderr, code = anfra(t, "template", "map", templateInstall, "--apps", "refunds.html", "--yes")
	if code != 0 {
		t.Fatalf("map --yes failed: %s", stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, templateFolder, "overview.html")); err == nil {
		t.Errorf("the unedited overview.html, dropped, wasn't deleted")
	}
	if in := readRecord(t, dir).Installs[templateInstall]; !maps.Equal(in.Mapping.Datasets, map[string]string{"ecommerce_refunds": "refunds"}) {
		t.Errorf("datasets after map: %v", in.Mapping.Datasets)
	}
}

// map re-maps a field whose recorded target the user's modeling no longer
// has: the recorded install is replayed for the merge, not checked.
func TestTemplateMapFixesATargetThatNoLongerReads(t *testing.T) {
	dir := templateRepo(t)
	if _, stderr, code := anfra(t, append([]string{"template", "add", templateID}, mappingFlags...)...); code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}
	sales := filepath.Join(dir, "datasets", "sales.dataset.aml")
	aml := strings.Replace(readFile(t, dir, "datasets/sales.dataset.aml"), "metric net_revenue {", "metric revenue_net {", 1)
	if err := os.WriteFile(sales, []byte(aml), 0o600); err != nil {
		t.Fatal(err)
	}

	_, stderr, code := anfra(t, "template", "map", templateInstall, "--field", "revenue=revenue_net", "--field", "aov=revenue_net / orders_count")
	if code != 0 {
		t.Fatalf("map failed: %s", stderr)
	}
	if got := readFile(t, dir, templateFolder+"/overview.html"); strings.Contains(got, "net_revenue") || !strings.Contains(got, "revenue_net") {
		t.Errorf("overview.html after map:\n%s", got)
	}
}

// templateData fills the test repo's DuckDB file, which the mapper reads
// values from: it needs canal-query.
func templateData(t *testing.T) {
	t.Helper()
	if os.Getenv("ANFRA_CANAL_BIN") == "" && os.Getenv("ANFRA_CANAL_QUERY_BIN") == "" {
		t.Skip("set ANFRA_CANAL_BIN to read the repo's values")
	}
	if err := os.Mkdir("data", 0o755); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"create table orders as select * from (values (1, 'delivered', timestamp '2024-01-02 10:00:00', 120.0), (2, 'cancelled', timestamp '2024-02-03 11:00:00', 40.0), (3, 'delivered', timestamp '2024-02-05 09:00:00', 75.5)) t(id, status, placed_at, amount)",
		"create table returns as select * from (values (1, 'damaged', 20.0), (2, 'overdue', 15.0)) t(id, cause, amount)",
	} {
		if _, stderr, code := anfra(t, "query", "--lang", "sql", "--data-source", "shop", sql); code != 0 {
			t.Fatalf("fill the repo's data: %s", stderr)
		}
	}
}

func TestTemplateAddPlanWritesNothing(t *testing.T) {
	dir := templateRepo(t)
	templateData(t)
	stdout, stderr, code := anfra(t, "template", "add", templateID, "--plan", "--json")
	if code != 0 {
		t.Fatalf("add --plan failed: %s", stderr)
	}
	var plan templates.Plan
	if err := jsonkit.Unmarshal([]byte(stdout), &plan); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"apps", templates.RecordFile} {
		if _, err := os.Stat(filepath.Join(dir, p)); err == nil {
			t.Errorf("--plan wrote %s", p)
		}
	}
	var chosen []string
	for _, d := range plan.Datasets {
		chosen = append(chosen, d.Dataset+": "+d.Chosen)
	}
	if want := []string{"ecommerce: sales", "ecommerce_refunds: refunds"}; !slices.Equal(chosen, want) {
		t.Errorf("chose %v, want %v", chosen, want)
	}
	var reason templates.FieldPlan
	for _, f := range plan.Fields {
		if f.Field == "ecommerce_returns.reason" {
			reason = f
		}
	}
	if len(reason.Candidates) == 0 || reason.Candidates[0].Target != "returns.cause" || len(reason.Values) != 2 || reason.Values[0].Match != "damaged" {
		t.Errorf("ecommerce_returns.reason planned %+v", reason)
	}
	if len(plan.Parts) != 8 || len(plan.CheckAfterInstall) != 1 || plan.Unmatched == nil {
		t.Errorf("plan %+v", plan)
	}
	for _, f := range plan.Parts {
		want := map[string][]string{"apps/overview.html": {"refunds", "sales"}, "apps/refunds.html": {"refunds"}}[f.Path]
		if !slices.Equal(f.Datasets, want) {
			t.Errorf("the plan says %s lists %v, want %v", f.Path, f.Datasets, want)
		}
	}

	// The documented shape, as an agent reads it.
	var shape map[string]any
	if err := jsonkit.Unmarshal([]byte(stdout), &shape); err != nil {
		t.Fatal(err)
	}
	if keys := slices.Sorted(maps.Keys(shape)); !slices.Equal(keys, []string{"check_after_install", "datasets", "fields", "parts", "unmatched"}) {
		t.Errorf("the plan's keys are %v", keys)
	}
}

// --yes takes the confident matches, and fails listing a field whose best
// match scores under the threshold, and a value with no match.
func TestTemplateAddYesFailsListingWhatsLeft(t *testing.T) {
	dir := templateRepo(t)
	templateData(t)
	returns := filepath.Join(dir, "models", "returns.model.aml")
	aml := strings.Replace(readFile(t, dir, "models/returns.model.aml"), "dimension amount { label: 'Amount'", "dimension amount_due { label: 'Amount due'", 1)
	if err := os.WriteFile(returns, []byte(aml), 0o600); err != nil {
		t.Fatal(err)
	}

	_, stderr, code := anfra(t, "template", "add", templateID, "--yes")
	if code == 0 || !strings.Contains(stderr, "ecommerce_returns.amount") || !strings.Contains(stderr, "ecommerce_returns.reason: late") {
		t.Fatalf("add --yes: exit %d, %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, templates.RecordFile)); err == nil {
		t.Errorf("the failed add wrote the record")
	}

	// completed matches delivered among orders.status's values, the top
	// candidate's, but not among those of the target given.
	_, stderr, code = anfra(t, "template", "add", templateID, "--yes", "--field", "ecommerce_returns.amount=returns.amount_due", "--value", "ecommerce_returns.reason:late=overdue",
		"--field", "ecommerce_orders.status=upper(orders.status)")
	if code == 0 || !strings.Contains(stderr, "ecommerce_orders.status: completed") {
		t.Fatalf("add --yes with another status target: exit %d, %s", code, stderr)
	}

	_, stderr, code = anfra(t, "template", "add", templateID, "--yes", "--field", "ecommerce_returns.amount=returns.amount_due", "--value", "ecommerce_returns.reason:late=overdue")
	if code != 0 {
		t.Fatalf("add --yes with the rest mapped: %s", stderr)
	}
	in := readRecord(t, dir).Installs[templateInstall]
	if in.Mapping.Fields["ecommerce_orders.status"] != "orders.status" || in.Mapping.Fields["aov"] != "(net_revenue) / (orders_count)" || in.Mapping.Values["ecommerce_orders.status"]["completed"] != "delivered" {
		t.Errorf("mapping %+v", in.Mapping)
	}
}

func TestTemplateAddRefusesATargetThatDoesntRead(t *testing.T) {
	dir := templateRepo(t)
	_, stderr, code := anfra(t, append(append([]string{"template", "add", templateID}, mappingFlags...), "--field", "revenue=net_revenu")...)
	if code == 0 || !strings.Contains(stderr, "revenue maps to net_revenu") || !strings.Contains(stderr, "sales") {
		t.Fatalf("add with a target that doesn't read: exit %d, %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "apps")); err == nil {
		t.Errorf("the refused add wrote apps")
	}
}

func TestTemplateAddRefusesARefThatIsntATemplate(t *testing.T) {
	templateRepo(t)
	_, stderr, code := anfra(t, "template", "add", "not a ref")
	if code == 0 || !strings.Contains(stderr, `message: '"not a ref" isn''t a template`) {
		t.Fatalf("add with a bad ref: exit %d, %s", code, stderr)
	}
}

func TestTemplateAddRefusesNoApps(t *testing.T) {
	templateRepo(t)
	_, stderr, code := anfra(t, "template", "add", templateID, "--apps", "none")
	if code == 0 || !strings.Contains(stderr, "at least one app") {
		t.Fatalf("add --apps none: exit %d, %s", code, stderr)
	}
}
