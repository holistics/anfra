package templates_test

import (
	"bytes"
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/templates"
)

var target = templates.Target{Name: "ecommerce", Folder: "apps/ecommerce"}

func TestApplyWithModelingAndDataCopiesTheStackAndTheAppsUnchanged(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	parts := templates.Parts{Apps: []string{"refunds.html", "overview.html"}, Modeling: true, Data: true}
	m := templates.Mapper{} // nothing to parse or check: no app is mapped

	cs, err := m.Apply(context.Background(), tpl, parts, templates.Mapping{}, target)
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		target.Folder + "/overview.html":           "apps/overview.html",
		target.Folder + "/refunds.html":            "apps/refunds.html",
		"models/ecommerce/orders.model.aml":        "models/ecommerce/orders.model.aml",
		"models/ecommerce/returns.model.aml":       "models/ecommerce/returns.model.aml",
		"datasets/ecommerce/ecommerce.dataset.aml": "datasets/ecommerce/ecommerce.dataset.aml",
		"datasets/ecommerce/returns.dataset.aml":   "datasets/ecommerce/returns.dataset.aml",
		"example-data/ecommerce.duckdb":            "example-data/ecommerce.duckdb",
	}
	if got := slices.Sorted(maps.Keys(cs.Files)); !slices.Equal(got, slices.Sorted(maps.Keys(want))) {
		t.Fatalf("files = %v", got)
	}
	for repoPath, tplPath := range want {
		if strings.HasPrefix(tplPath, "apps/") {
			continue
		}
		if !bytes.Equal(cs.Files[repoPath], tpl.Files[tplPath]) {
			t.Errorf("%s isn't %s byte for byte", repoPath, tplPath)
		}
	}
	marked := strings.Replace(string(tpl.Files["apps/overview.html"]), "<head>", `<head><meta name="anfra-template" content="ecommerce/apps/overview.html">`, 1)
	if got := string(cs.Files[target.Folder+"/overview.html"]); got != marked {
		t.Errorf("overview.html isn't the template's, marked as the install's:\n%s", got)
	}

	if len(cs.DataSources) != 1 || cs.DataSources[0].Name != "ecommerce" ||
		string(cs.DataSources[0].Entry) != "connection:\n  path: example-data/ecommerce.duckdb?access_mode=read_only&enable_external_access=false\ntype: duckdb\n" {
		t.Errorf("data sources = %+v", cs.DataSources)
	}

	in := cs.Install
	if in.Template != tpl.ID || in.Version != "1.2.0" || in.Commit != "3f2a9c1" ||
		!slices.Equal(in.Parts.Apps, []string{"overview.html", "refunds.html"}) || !in.Parts.Modeling || !in.Parts.Data {
		t.Errorf("install = %+v", in)
	}
	if len(in.Mapping.Datasets)+len(in.Mapping.Fields)+len(in.Mapping.Values) != 0 {
		t.Errorf("a whole-stack install records a mapping: %+v", in.Mapping)
	}
	for p, content := range cs.Files {
		if in.Files[p].Hash != templates.Hash(content) {
			t.Errorf("the record lists %s as %q", p, in.Files[p].Hash)
		}
	}
	for p, want := range map[string]templates.InstalledFile{
		target.Folder + "/refunds.html":          {App: "apps/refunds.html"},
		"models/ecommerce/orders.model.aml":      {Objects: []string{"model ecommerce_orders"}},
		"datasets/ecommerce/returns.dataset.aml": {Objects: []string{"dataset ecommerce_refunds"}},
		"example-data/ecommerce.duckdb":          {DataSource: "ecommerce"},
	} {
		got := in.Files[p]
		if got.App != want.App || !slices.Equal(got.Objects, want.Objects) || got.DataSource != want.DataSource {
			t.Errorf("the record finds %s by %+v, want %+v", p, got, want)
		}
	}
	if len(in.Files) != len(cs.Files) {
		t.Errorf("the record lists %d files, the changeset has %d", len(in.Files), len(cs.Files))
	}
}

func TestApplyRefusesAnInvalidSelection(t *testing.T) {
	_, err := templates.Mapper{}.Apply(context.Background(), fixture(t, "ecommerce"), templates.Parts{Modeling: true}, templates.Mapping{}, target)
	if err == nil {
		t.Fatal("modeling alone applied")
	}
}

func TestApplyRefusesADataSourceThatIsntTheTemplatesReadOnlyDuckDB(t *testing.T) {
	parts := templates.Parts{Modeling: true, Data: true}
	for name, source := range map[string]string{
		"not DuckDB":       "type: postgresql\n    connection:\n      host: db.example.com\n",
		"absolute path":    "type: duckdb\n    connection:\n      path: /etc/data.duckdb?access_mode=read_only&enable_external_access=false\n",
		"outside the repo": "type: duckdb\n    connection:\n      path: example-data/../../data.duckdb?access_mode=read_only&enable_external_access=false\n",
		"read-write":       "type: duckdb\n    connection:\n      path: example-data/ecommerce.duckdb?enable_external_access=false\n",
		"external access":  "type: duckdb\n    connection:\n      path: example-data/ecommerce.duckdb?access_mode=read_only\n",
	} {
		tpl := fixture(t, "ecommerce")
		tpl.Files[".anfra/data_sources.yml"] = []byte("data_sources:\n  ecommerce:\n    " + source)
		if _, err := (templates.Mapper{}).Apply(context.Background(), tpl, parts, templates.Mapping{}, target); err == nil {
			t.Errorf("%s: applied", name)
		}
	}
}

// An app of a template without modeling lists the datasets the user picked
// for it, which the record keeps. Picking none leaves the template's empty
// list.
func TestApplyListsTheDatasetsPickedForAnAppsOnlyTemplate(t *testing.T) {
	const catalog = "<!doctype html>\n<html>\n<head><meta charset=\"utf-8\"><meta name=\"anfra-datasets\" content=\"\"><title>Catalog</title></head>\n<body></body>\n</html>\n"
	tpl := templates.Template{ID: "acme/anfra-templates/catalog", Version: "1.0.0", Files: map[string][]byte{"apps/catalog.html": []byte(catalog)}}
	parts := templates.Parts{Apps: []string{"catalog.html"}}
	app := target.Folder + "/catalog.html"

	cs, err := templates.Mapper{}.Apply(context.Background(), tpl, parts, templates.Mapping{Listed: []string{"finance", "sales"}}, target)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(cs.Files[app]); !strings.Contains(got, `<meta charset="utf-8"><meta name="anfra-datasets" content="finance sales"><title>`) {
		t.Errorf("the app lists:\n%s", got)
	}
	if got := cs.Install.Mapping.Listed; !slices.Equal(got, []string{"finance", "sales"}) {
		t.Errorf("the record keeps %v", got)
	}

	cs, err = templates.Mapper{}.Apply(context.Background(), tpl, parts, templates.Mapping{}, target)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(cs.Files[app]); !strings.Contains(got, `<meta name="anfra-datasets" content="">`) {
		t.Errorf("with no pick, the app lists:\n%s", got)
	}
	if got := string(templates.Record{Installs: map[string]templates.Install{"catalog": cs.Install}}.Format()); strings.Contains(got, "listed") {
		t.Errorf("with no pick, the record has a list:\n%s", got)
	}
}

// A pick of no datasets leaves the template's empty list, and the record
// keeps it as listed: [], so the next pick starts from none rather than
// from every dataset.
func TestApplyKeepsAPickOfNoDatasets(t *testing.T) {
	const catalog = "<!doctype html>\n<html>\n<head><meta name=\"anfra-datasets\" content=\"\"><title>Catalog</title></head>\n<body></body>\n</html>\n"
	tpl := templates.Template{ID: "acme/anfra-templates/catalog", Version: "1.0.0", Files: map[string][]byte{"apps/catalog.html": []byte(catalog)}}
	cs, err := templates.Mapper{}.Apply(context.Background(), tpl, templates.Parts{Apps: []string{"catalog.html"}}, templates.Mapping{Listed: templates.DatasetList{}}, target)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(cs.Files[target.Folder+"/catalog.html"]); !strings.Contains(got, `<meta name="anfra-datasets" content="">`) {
		t.Errorf("the app lists:\n%s", got)
	}
	formatted := templates.Record{Installs: map[string]templates.Install{"catalog": cs.Install}}.Format()
	if !strings.Contains(string(formatted), "listed: []") {
		t.Errorf("the record leaves out the pick:\n%s", formatted)
	}
	r, err := templates.Parse(formatted)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Installs["catalog"].Mapping.Listed; got == nil || len(got) != 0 {
		t.Errorf("read back, the pick is %#v, want an empty list", got)
	}
}

// A mapped app lists the user's datasets its template datasets map onto,
// each once.
func TestApplyListsTheMappedDatasets(t *testing.T) {
	r := salesRepo()
	r.fields["refunds"] = maps.Clone(r.fields["sales"])
	mapping := overviewMapping
	mapping.Datasets = map[string]string{"ecommerce": "sales", "ecommerce_refunds": "refunds"}

	cs, err := applyOverview(t, mapper(t, r), mapping)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(cs.Files[target.Folder+"/overview.html"]); !strings.Contains(got, `<meta name="anfra-datasets" content="refunds sales">`) {
		t.Errorf("the app lists:\n%s", got)
	}
}
