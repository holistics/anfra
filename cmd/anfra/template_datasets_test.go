package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/repoformat"
	"github.com/holistics/anfra/shared/templates"
)

// The apps-only template the tests install: testdata's metric-catalog,
// whose app lists no datasets, served as a release.
const (
	catalogTemplateID = "acme/anfra-templates/metric-catalog"
	catalogApp        = "apps/metric-catalog/catalog.html"
)

// catalogRepo is a copy of testdata/templates/repo, with the datasets
// refunds and sales, serving the metric-catalog template.
func catalogRepo(t *testing.T) string {
	t.Helper()
	files := map[string][]byte{}
	root := os.DirFS("testdata/templates/published/metric-catalog")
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
	return templateRepoServing(t, "testdata/templates/repo", map[string]map[string][]byte{catalogTemplateID: files})
}

func appDatasets(t *testing.T, dir, p string) []string {
	t.Helper()
	return repoformat.AppDatasets([]byte(readFile(t, dir, p)))
}

// Without a terminal, add of an apps-only template needs --datasets: the
// datasets of the repo its apps may use.
func TestTemplateAddOfAnAppsOnlyTemplateListsTheDatasetsGiven(t *testing.T) {
	dir := catalogRepo(t)
	for _, args := range [][]string{{"--non-interactive"}, {}} {
		_, stderr, code := anfra(t, append([]string{"template", "add", catalogTemplateID}, args...)...)
		if code == 0 || !strings.Contains(stderr, "--datasets") {
			t.Fatalf("add %v without --datasets: exit %d, %s", args, code, stderr)
		}
	}
	if _, stderr, code := anfra(t, "template", "add", catalogTemplateID, "--datasets", "sales,hr"); code == 0 || !strings.Contains(stderr, "hr") {
		t.Fatalf("add --datasets naming no dataset of the repo: exit %d, %s", code, stderr)
	}

	if _, stderr, code := anfra(t, "template", "add", catalogTemplateID, "--datasets", "sales"); code != 0 {
		t.Fatalf("add --datasets sales failed: %s", stderr)
	}
	if got := appDatasets(t, dir, catalogApp); !slices.Equal(got, []string{"sales"}) {
		t.Errorf("the app lists %v, want sales", got)
	}
	if got := readRecord(t, dir).Installs["metric-catalog"].Mapping.Listed; !slices.Equal(got, []string{"sales"}) {
		t.Errorf("the record keeps %v, want sales", got)
	}

	if _, stderr, code := anfra(t, "template", "add", catalogTemplateID, "--datasets", "all", "--into", "apps/all"); code != 0 {
		t.Fatalf("add --datasets all failed: %s", stderr)
	}
	if got := appDatasets(t, dir, "apps/all/catalog.html"); !slices.Equal(got, []string{"refunds", "sales"}) {
		t.Errorf("--datasets all lists %v, want every dataset of the repo", got)
	}
}

// Without a terminal, a --mapping file's listed is the answer --datasets
// would give, checked against the repo's datasets as --datasets is. An empty
// list is a pick of none, which the record keeps.
func TestTemplateAddListsTheDatasetsOfAMappingFile(t *testing.T) {
	dir := catalogRepo(t)
	mapping := func(listed string) string {
		p := filepath.Join(t.TempDir(), "mapping.yml")
		write(t, p, "listed: "+listed+"\n")
		return p
	}
	if _, stderr, code := anfra(t, "template", "add", catalogTemplateID, "--mapping", mapping("[sales, hr]")); code == 0 || !strings.Contains(stderr, "no dataset hr") {
		t.Fatalf("add --mapping listing no dataset of the repo: exit %d, %s", code, stderr)
	}

	if _, stderr, code := anfra(t, "template", "add", catalogTemplateID, "--mapping", mapping("[sales]")); code != 0 {
		t.Fatalf("add --mapping with listed failed: %s", stderr)
	}
	if got := appDatasets(t, dir, catalogApp); !slices.Equal(got, []string{"sales"}) {
		t.Errorf("the app lists %v, want sales", got)
	}

	if _, stderr, code := anfra(t, "template", "add", catalogTemplateID, "--mapping", mapping("[]"), "--into", "apps/none"); code != 0 {
		t.Fatalf("add --mapping with an empty listed failed: %s", stderr)
	}
	if got := readFile(t, dir, "apps/none/catalog.html"); !strings.Contains(got, `content=""`) {
		t.Errorf("with none picked, the app is:\n%s", got)
	}
	if got := readFile(t, dir, templates.RecordFile); !strings.Contains(got, "listed: []") {
		t.Errorf("the record leaves out the pick of none:\n%s", got)
	}
}

// map --datasets changes the list, keeping the user's edits to the app.
func TestTemplateMapChangesTheDatasetsListed(t *testing.T) {
	dir := catalogRepo(t)
	if _, stderr, code := anfra(t, "template", "add", catalogTemplateID, "--datasets", "sales"); code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}
	write(t, catalogApp, strings.Replace(readFile(t, dir, catalogApp), `<ul id="metrics">`, `<h1>Ours</h1><ul id="metrics">`, 1))

	if _, stderr, code := anfra(t, "template", "map", "metric-catalog", "--datasets", "all"); code != 0 {
		t.Fatalf("map --datasets all failed: %s", stderr)
	}
	got := readFile(t, dir, catalogApp)
	if listed := repoformat.AppDatasets([]byte(got)); !slices.Equal(listed, []string{"refunds", "sales"}) || !strings.Contains(got, "<h1>Ours</h1>") {
		t.Errorf("after map, the app lists %v:\n%s", listed, got)
	}
	if got := readRecord(t, dir).Installs["metric-catalog"].Mapping.Listed; !slices.Equal(got, []string{"refunds", "sales"}) {
		t.Errorf("the record keeps %v", got)
	}

	if _, stderr, code := anfra(t, "template", "map", "metric-catalog", "--non-interactive"); code != 0 {
		t.Fatalf("map without --datasets failed: %s", stderr)
	}
	if got := appDatasets(t, dir, catalogApp); !slices.Equal(got, []string{"refunds", "sales"}) {
		t.Errorf("map without --datasets changed the list to %v", got)
	}

	mapping := filepath.Join(t.TempDir(), "mapping.yml")
	write(t, mapping, "listed: [refunds]\n")
	if _, stderr, code := anfra(t, "template", "map", "metric-catalog", "--mapping", mapping); code != 0 {
		t.Fatalf("map --mapping with listed failed: %s", stderr)
	}
	if got := appDatasets(t, dir, catalogApp); !slices.Equal(got, []string{"refunds"}) {
		t.Errorf("map --mapping listing refunds lists %v", got)
	}
}

// add --plan shows the datasets each app will list.
func TestTemplateAddPlanShowsEachAppsDatasets(t *testing.T) {
	catalogRepo(t)
	stdout, stderr, code := anfra(t, "template", "add", catalogTemplateID, "--plan", "--json")
	if code != 0 {
		t.Fatalf("add --plan failed: %s", stderr)
	}
	var plan templates.Plan
	if err := jsonkit.Unmarshal([]byte(stdout), &plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Parts) != 1 || !slices.Equal(plan.Parts[0].Datasets, []string{"refunds", "sales"}) {
		t.Errorf("without --datasets, the plan lists %+v, want every dataset, as add ticks them", plan.Parts)
	}
	stdout, _, _ = anfra(t, "template", "add", catalogTemplateID, "--plan", "--json", "--datasets", "refunds")
	if !bytes.Contains([]byte(stdout), []byte(`"datasets":["refunds"]`)) {
		t.Errorf("with --datasets refunds, the plan is %s", stdout)
	}
}

// The datasets checklist starts with every dataset ticked; a number
// unticks it.
func TestAskDatasetsTicksEveryDataset(t *testing.T) {
	var out bytes.Buffer
	answer := ""
	input := func(string) (string, bool) { return answer, true }
	got, err := askDatasets(&out, input, "catalog.html", []string{"refunds", "sales"}, []string{"refunds", "sales"})
	if err != nil || !slices.Equal(got, []string{"refunds", "sales"}) || !strings.Contains(out.String(), "[x] 1. refunds") {
		t.Errorf("Enter: %v, %v\n%s", got, err, out.String())
	}
	answer = "1"
	if got, err := askDatasets(&out, input, "catalog.html", []string{"refunds", "sales"}, []string{"refunds", "sales"}); err != nil || !slices.Equal(got, []string{"sales"}) {
		t.Errorf("1: %v, %v", got, err)
	}
	answer = "1,2"
	if got, err := askDatasets(&out, input, "catalog.html", []string{"refunds", "sales"}, []string{"refunds", "sales"}); err != nil || got == nil || len(got) != 0 {
		t.Errorf("1,2: %#v, %v, want a pick of none", got, err)
	}
	answer = "3"
	if _, err := askDatasets(&out, input, "catalog.html", []string{"refunds", "sales"}, nil); err == nil {
		t.Errorf("3 of 2 datasets taken")
	}
}
