package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/command"
	querycmd "github.com/holistics/anfra/internal/command/query"
	"github.com/holistics/anfra/internal/sdkscript/sdkscripttest"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/templates"
)

// stackFiles are the fixture's modeling and data, at their paths in a repo.
var stackFiles = []string{
	"datasets/ecommerce/ecommerce.dataset.aml",
	"datasets/ecommerce/returns.dataset.aml",
	"example-data/ecommerce.duckdb",
	"models/ecommerce/orders.model.aml",
	"models/ecommerce/returns.model.aml",
}

// newRepo is a repo anfra init sets up, with no datasets, serving the
// templates as templateRepoServing does.
func newRepo(t *testing.T, served map[string]map[string][]byte) string {
	t.Helper()
	dir := templateRepoServing(t, "", served)
	if _, err := initRepo(t.Context(), dir, initOptions{}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestTemplateAddWritesTheStackAndItsDataSource(t *testing.T) {
	files := fixtureFiles(t)
	dir := newRepo(t, map[string]map[string][]byte{templateID: files})

	_, stderr, code := anfra(t, "template", "add", templateID, "--modeling", "--data")
	if code != 0 {
		t.Fatalf("add --modeling --data failed: %s", stderr)
	}
	for _, p := range stackFiles {
		if readFile(t, dir, p) != string(files[p]) {
			t.Errorf("%s isn't the template's", p)
		}
	}
	if unmarked(readFile(t, dir, templateFolder+"/overview.html"), "apps/overview.html") != string(files["apps/overview.html"]) {
		t.Errorf("overview.html isn't the template's, unmapped")
	}
	for _, p := range []string{".anfra/data_sources.yml", ".anfra/data_sources.yml.example"} {
		got := readFile(t, dir, p)
		if !strings.Contains(got, "  warehouse:") || !strings.Contains(got, "  ecommerce:\n    connection:\n      path: example-data/ecommerce.duckdb?access_mode=read_only&enable_external_access=false\n") {
			t.Errorf("%s:\n%s", p, got)
		}
	}
	in := readRecord(t, dir).Installs[templateInstall]
	if !in.Parts.Modeling || !in.Parts.Data || len(in.Mapping.Datasets)+len(in.Mapping.Fields) != 0 {
		t.Errorf("install %+v", in)
	}
	want := append([]string{templateFolder + "/overview.html", templateFolder + "/refunds.html"}, stackFiles...)
	if got := slices.Sorted(maps.Keys(in.Files)); !slices.Equal(got, slices.Sorted(slices.Values(want))) {
		t.Errorf("the record lists %v", got)
	}
}

func TestTemplateAddRefusesSelectionsOutOfPhase1(t *testing.T) {
	newRepo(t, map[string]map[string][]byte{templateID: fixtureFiles(t)})
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--data"}, "--modeling"},
		{[]string{"--apps", "none", "--data"}, "--modeling"},
		{[]string{"--apps", "none"}, "--modeling"},
		{[]string{"--modeling"}, "phase 2"},
		{[]string{"--apps", "none", "--modeling"}, "phase 2"},
	} {
		_, stderr, code := anfra(t, append([]string{"template", "add", templateID}, c.args...)...)
		if code == 0 || !strings.Contains(stderr, c.want) {
			t.Errorf("add %v: exit %d, %s", c.args, code, stderr)
		}
	}
	if _, err := templates.Read("."); err != nil || len(readRecord(t, ".").Installs) != 0 {
		t.Errorf("a refused add recorded an install")
	}

	if _, stderr, code := anfra(t, "template", "add", templateID, "--apps", "none", "--modeling", "--data"); code != 0 {
		t.Fatalf("add the modeling and data alone: %s", stderr)
	}
	if in := readRecord(t, ".").Installs[templateInstall]; len(in.Parts.Apps) != 0 || len(in.Files) != len(stackFiles) {
		t.Errorf("install %+v", in)
	}
	if _, err := os.Stat(templateFolder); err == nil {
		t.Errorf("the modeling and data alone made the apps' folder")
	}

	if _, stderr, code := anfra(t, "template", "add", templateID, "--modeling", "--data"); code != 0 {
		t.Fatalf("a second add, with the apps: %s", stderr)
	}
	rec := readRecord(t, ".")
	if in := rec.Installs[templateInstall]; len(in.Parts.Apps) != 0 || len(in.Files) != len(stackFiles) {
		t.Errorf("the second add replaced the install: %+v", in)
	}
	if in := rec.Installs[templateInstall+"-2"]; len(in.Parts.Apps) != 2 || len(in.Files) != len(stackFiles)+2 {
		t.Errorf("the second install: %+v", in)
	}
}

// secondID is a second template that ships the fixture's stack.
const secondID = "acme/anfra-templates/cohorts"

func TestTemplateAddReusesAStackAnotherInstallWrote(t *testing.T) {
	files := fixtureFiles(t)
	dir := newRepo(t, map[string]map[string][]byte{templateID: files, secondID: files})
	if _, stderr, code := anfra(t, "template", "add", templateID, "--modeling", "--data"); code != 0 {
		t.Fatalf("add the first: %s", stderr)
	}
	stdout, stderr, code := anfra(t, "template", "add", secondID, "--modeling", "--data", "--json")
	if code != 0 {
		t.Fatalf("add the second: %s", stderr)
	}
	if !strings.Contains(stdout, `"reused":["datasets/ecommerce/ecommerce.dataset.aml",`) || !strings.Contains(stdout, `"data_sources":[]`) {
		t.Errorf("the second add's result: %s", stdout)
	}
	rec := readRecord(t, dir)
	for _, p := range stackFiles {
		if got := rec.InstallsListing(p); !slices.Equal(got, []string{"cohorts", templateInstall}) {
			t.Errorf("%s is listed under %v", p, got)
		}
	}
	if got := readFile(t, dir, ".anfra/data_sources.yml"); strings.Count(got, "  ecommerce:") != 1 {
		t.Errorf("data_sources.yml:\n%s", got)
	}
}

func TestTemplateAddReusesTheSampleProjectsStack(t *testing.T) {
	files := fixtureFiles(t)
	for p, content := range files {
		files[p] = bytes.ReplaceAll(content, []byte("data_source_name: 'ecommerce'"), []byte("data_source_name: 'ecommerce_duckdb'"))
	}
	files[".anfra/data_sources.yml"] = []byte("data_sources:\n" + sampleSource)
	dir := templateRepoServing(t, "", map[string]map[string][]byte{templateID: files})

	sample := map[string][]byte{}
	for _, p := range stackFiles {
		sample[p] = files[p]
	}
	serveSample(t, http.StatusOK, archiveOf(t, "anfra-sample-ecommerce-main/", sample))
	if _, err := initRepo(t.Context(), dir, initOptions{sample: true}); err != nil {
		t.Fatal(err)
	}

	_, stderr, code := anfra(t, "template", "add", templateID, "--modeling", "--data")
	if code != 0 {
		t.Fatalf("add onto the sample project: %s", stderr)
	}
	in := readRecord(t, dir).Installs[templateInstall]
	for _, p := range stackFiles {
		if _, ok := in.Files[p]; !ok {
			t.Errorf("the install doesn't list the sample's %s", p)
		}
	}
	if got := readFile(t, dir, ".anfra/data_sources.yml"); strings.Count(got, "ecommerce_duckdb:") != 1 {
		t.Errorf("data_sources.yml:\n%s", got)
	}
}

// archiveOf is a gzipped tarball of files under top.
func archiveOf(t *testing.T, top string, files map[string][]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for _, p := range slices.Sorted(maps.Keys(files)) {
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: top + p, Mode: 0o644, Size: int64(len(files[p]))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(files[p]); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestTemplateAddRefusesAModelNameTaken(t *testing.T) {
	dir := newRepo(t, map[string]map[string][]byte{templateID: fixtureFiles(t)})
	write(t, "models/mine.model.aml", "Model ecommerce_orders {\n  type: 'table'\n  table_name: 'mine'\n}\n")
	write(t, "datasets/ecommerce/ecommerce.dataset.aml", "Dataset ecommerce {\n  models: []\n}\n")

	_, stderr, code := anfra(t, "template", "add", templateID, "--modeling", "--data")
	if code == 0 || !strings.Contains(stderr, "the model ecommerce_orders is models/mine.model.aml's") || !strings.Contains(stderr, "datasets/ecommerce/ecommerce.dataset.aml: the repo's datasets/ecommerce/ecommerce.dataset.aml has other content") {
		t.Fatalf("add over a model name taken: exit %d, %s", code, stderr)
	}
	for _, p := range []string{templateFolder, "models/ecommerce", "example-data", templates.RecordFile} {
		if _, err := os.Stat(filepath.Join(dir, p)); err == nil {
			t.Errorf("the refused add wrote %s", p)
		}
	}
}

// TestTemplateAddRunsTheAppsOnTheTemplatesData installs the whole stack, with
// a DuckDB file of real data, and runs each app's startup queries as anfra
// serve runs them.
func TestTemplateAddRunsTheAppsOnTheTemplatesData(t *testing.T) {
	if os.Getenv("ANFRA_CANAL_BIN") == "" && os.Getenv("ANFRA_CANAL_QUERY_BIN") == "" {
		t.Skip("set ANFRA_CANAL_BIN to run the apps' queries")
	}
	files := fixtureFiles(t)
	files["example-data/ecommerce.duckdb"] = ecommerceData(t)
	dir := newRepo(t, map[string]map[string][]byte{templateID: files})
	if _, stderr, code := anfra(t, "template", "add", templateID, "--modeling", "--data"); code != 0 {
		t.Fatalf("add --modeling --data failed: %s", stderr)
	}

	got := startupRecords(t, dir)
	if len(got) != 3 || len(got["overview.html by-month"]) != 2 || len(got["refunds.html total"]) != 1 || len(got["overview.html refunds"]) != 2 {
		t.Errorf("the apps' queries answered %v", got)
	}
}

// The apps mapped onto the repo's datasets run, held to the datasets they
// list.
func TestTemplateAddRunsTheMappedAppsOnYourData(t *testing.T) {
	dir := templateRepo(t)
	templateData(t)
	if _, stderr, code := anfra(t, append([]string{"template", "add", templateID}, mappingFlags...)...); code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}

	got := startupRecords(t, dir)
	if len(got) != 3 || len(got["overview.html by-month"]) != 2 || len(got["refunds.html total"]) != 1 {
		t.Errorf("the apps' queries answered %v", got)
	}
}

// startupRecords runs the startup queries of the overview and refunds apps
// installed in the repo at dir as anfra serve runs them for each app: the
// app read by the SDK against the datasets it lists, and each query held to
// them and run through the repo's query command. They are the records each
// answered, by app and query.
func startupRecords(t *testing.T, dir string) map[string][][]*string {
	t.Helper()
	bundle := sdkscripttest.Load(t, sdkscripttest.Declaration)
	saved := declarationBundle
	declarationBundle = func() ([]byte, bool) { return bundle, true }
	t.Cleanup(func() { declarationBundle = saved })

	got := map[string][][]*string{}
	limit := appDatasetLimit{repoDir: dir}
	err := withRepoAt(t.Context(), dir, false, func(ctx context.Context, h hostContext) error {
		node := anfranode.New(h.cfg)
		if err := node.Start(ctx); err != nil {
			return err
		}
		defer node.Close(ctx)
		canal := canalquery.New(h.cfg)
		if err := canal.Start(ctx); err != nil {
			return err
		}
		defer canal.Close(ctx)
		c := &repoCatalog{h: h, cc: h.commandContext(command.Clients{Node: node.Client(), CanalQuery: canal.Client()})}
		reader, err := declarationReader()
		if err != nil {
			return err
		}
		for _, app := range []string{"overview.html", "refunds.html"} {
			origin := &command.CallOrigin{DataApp: &command.DataAppCall{ID: templateFolder + "/" + app}}
			var shown anfranode.ShowResult
			if err := c.op(ctx, "show", map[string]any{}, &shown); err != nil {
				return err
			}
			if shown, err = limit.trim(shown, origin); err != nil {
				return err
			}
			decl, err := reader.Read(ctx, []byte(readFile(t, dir, templateFolder+"/"+app)), shown.Object.Repo.Datasets)
			if err != nil || !decl.Complete() {
				return fmt.Errorf("read %s: %v %+v", app, err, decl.Problems)
			}
			for _, a := range decl.Apps {
				queries, _ := a["queries"].(map[string]any)
				for name, q := range queries {
					q, _ := q.(map[string]any)
					dataset, _ := q["dataset"].(string)
					if err := limit.checkQuery(querycmd.QueryDefinition{Dataset: dataset}, origin); err != nil {
						return fmt.Errorf("%s's query %s: %w", app, name, err)
					}
					var res struct {
						Result struct {
							Records [][]*string `json:"records"`
						} `json:"result"`
					}
					if err := c.op(ctx, "query", map[string]any{"dataset": dataset, "query": q["aql"]}, &res); err != nil {
						return fmt.Errorf("%s's query %s: %w", app, name, err)
					}
					got[app+" "+name] = res.Result.Records
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// ecommerceData is a DuckDB file with the fixture's tables, which its
// models query: written through anfra query, in a repo of its own.
func ecommerceData(t *testing.T) []byte {
	t.Helper()
	t.Setenv("ANFRA_HOME", t.TempDir())
	t.Setenv("ANFRA_SIDECAR_SKIP_VERSION_CHECK", "1")
	build := t.TempDir()
	write(t, filepath.Join(build, ".anfra", "data_sources.yml"), "data_sources:\n  build:\n    type: duckdb\n    connection:\n      path: "+filepath.ToSlash(filepath.Join(build, "ecommerce.duckdb"))+"\n")
	t.Chdir(build)
	for _, sql := range []string{
		"create table orders as select * from (values (1, 'completed', timestamp '2024-01-02 10:00:00', 120.0), (2, 'completed', timestamp '2024-02-03 11:00:00', 40.0), (3, 'pending', timestamp '2024-02-05 09:00:00', 75.5)) t(id, status, created_at, total)",
		"create table returns as select * from (values (1, 'damaged', 20.0), (2, 'late', 15.0), (3, 'other', 5.0)) t(id, reason, amount)",
		"checkpoint",
	} {
		if _, stderr, code := anfra(t, "query", "--lang", "sql", "--data-source", "build", sql); code != 0 {
			t.Fatalf("write the fixture's data: %s", stderr)
		}
	}
	content, err := os.ReadFile(filepath.Join(build, "ecommerce.duckdb"))
	if err != nil {
		t.Fatal(err)
	}
	return content
}

// map --apps all, without modeling and data, takes a whole-stack install
// onto the user's datasets, and removes the stack no other install lists.
func TestTemplateMapTakesAWholeStackInstallOntoYourDatasets(t *testing.T) {
	dir := templateRepo(t)
	if _, stderr, code := anfra(t, "template", "add", templateID, "--modeling", "--data"); code != 0 {
		t.Fatalf("add --modeling --data failed: %s", stderr)
	}
	if _, stderr, code := anfra(t, append([]string{"template", "map", templateInstall, "--apps", "all", "--dataset", "ecommerce=ecommerce"}, mappingFlags[4:]...)...); code == 0 || !strings.Contains(stderr, "the template's own dataset") {
		t.Errorf("map onto the template's own dataset: exit %d, %s", code, stderr)
	}

	stdout, stderr, code := anfra(t, append([]string{"template", "map", templateInstall, "--apps", "all", "--json"}, mappingFlags...)...)
	if code != 0 {
		t.Fatalf("map --apps all failed: %s", stderr)
	}
	if overview := readFile(t, dir, templateFolder+"/overview.html"); !strings.Contains(overview, "Anfra.dataset('sales')") || !strings.Contains(overview, "orders.status == 'delivered'") {
		t.Errorf("overview.html isn't mapped:\n%s", overview)
	}
	for _, p := range stackFiles {
		if _, err := os.Stat(filepath.Join(dir, p)); err == nil {
			t.Errorf("%s wasn't removed", p)
		}
		if !strings.Contains(stdout, `"`+p+`"`) {
			t.Errorf("map's result doesn't list %s deleted: %s", p, stdout)
		}
	}
	for _, p := range []string{"models/ecommerce", "datasets/ecommerce", "example-data"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err == nil {
			t.Errorf("the empty folder %s is left", p)
		}
	}
	if got := readFile(t, dir, ".anfra/data_sources.yml"); strings.Contains(got, "ecommerce") || !strings.Contains(got, "shop:") {
		t.Errorf("data_sources.yml:\n%s", got)
	}
	in := readRecord(t, dir).Installs[templateInstall]
	if in.Parts.Modeling || in.Parts.Data || in.Mapping.Datasets["ecommerce"] != "sales" || len(in.Files) != 2 {
		t.Errorf("install after map: %+v", in)
	}
}

// remove deletes a stack file and its data source only once no install
// lists it.
func TestTemplateRemoveKeepsASharedStackUntilItsLastInstall(t *testing.T) {
	files := fixtureFiles(t)
	dir := newRepo(t, map[string]map[string][]byte{templateID: files, secondID: files})
	for _, id := range []string{templateID, secondID} {
		if _, stderr, code := anfra(t, "template", "add", id, "--modeling", "--data"); code != 0 {
			t.Fatalf("add %s: %s", id, stderr)
		}
	}

	if _, stderr, code := anfra(t, "template", "remove", templateInstall); code != 0 {
		t.Fatalf("remove the first: %s", stderr)
	}
	for _, p := range stackFiles {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("%s, which the second install lists, was removed", p)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, templateFolder, "overview.html")); err == nil {
		t.Errorf("the first install's apps are left")
	}
	if !strings.Contains(readFile(t, dir, ".anfra/data_sources.yml"), "  ecommerce:") {
		t.Errorf("the data source went before its file")
	}

	if _, stderr, code := anfra(t, "template", "remove", secondID); code != 0 {
		t.Fatalf("remove the second: %s", stderr)
	}
	for _, p := range stackFiles {
		if _, err := os.Stat(filepath.Join(dir, p)); err == nil {
			t.Errorf("%s is left after its last install was removed", p)
		}
	}
	for _, p := range []string{".anfra/data_sources.yml", ".anfra/data_sources.yml.example"} {
		if got := readFile(t, dir, p); strings.Contains(got, "ecommerce") || !strings.Contains(got, "  warehouse:") {
			t.Errorf("%s:\n%s", p, got)
		}
	}
}

// map --modeling --data takes an install mapped onto the user's datasets
// back to the template's own stack and data.
func TestTemplateMapAddsTheStack(t *testing.T) {
	files := fixtureFiles(t)
	dir := templateRepo(t)
	if _, stderr, code := anfra(t, append([]string{"template", "add", templateID}, mappingFlags...)...); code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}
	if _, stderr, code := anfra(t, "template", "map", templateInstall, "--modeling", "--data"); code != 0 {
		t.Fatalf("map --modeling --data failed: %s", stderr)
	}
	if unmarked(readFile(t, dir, templateFolder+"/overview.html"), "apps/overview.html") != string(files["apps/overview.html"]) {
		t.Errorf("overview.html isn't the template's, unmapped")
	}
	for _, p := range stackFiles {
		if readFile(t, dir, p) != string(files[p]) {
			t.Errorf("%s isn't the template's", p)
		}
	}
	if got := readFile(t, dir, ".anfra/data_sources.yml"); !strings.Contains(got, "  ecommerce:") || !strings.Contains(got, "  shop:") {
		t.Errorf("data_sources.yml:\n%s", got)
	}
	if in := readRecord(t, dir).Installs[templateInstall]; !in.Parts.Modeling || !in.Parts.Data || len(in.Mapping.Datasets) != 0 || len(in.Files) != 7 {
		t.Errorf("install after map: %+v", in)
	}
}
