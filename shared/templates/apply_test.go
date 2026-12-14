package templates_test

import (
	"bytes"
	"context"
	"maps"
	"slices"
	"testing"

	"github.com/holistics/anfra/shared/templates"
)

const folder = "apps/acme/anfra-templates/ecommerce"

func TestApplyWithModelingAndDataCopiesTheStackAndTheAppsUnchanged(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	parts := templates.Parts{Apps: []string{"refunds.html", "overview.html"}, Modeling: true, Data: true}
	m := templates.Mapper{} // nothing to parse or check: no app is mapped

	cs, err := m.Apply(context.Background(), tpl, parts, templates.Mapping{}, folder)
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		folder + "/overview.html":                  "apps/overview.html",
		folder + "/refunds.html":                   "apps/refunds.html",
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
		if !bytes.Equal(cs.Files[repoPath], tpl.Files[tplPath]) {
			t.Errorf("%s isn't %s byte for byte", repoPath, tplPath)
		}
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
		if in.Files[p] != templates.Hash(content) {
			t.Errorf("the record lists %s as %q", p, in.Files[p])
		}
	}
	if len(in.Files) != len(cs.Files) {
		t.Errorf("the record lists %d files, the changeset has %d", len(in.Files), len(cs.Files))
	}
}

func TestApplyRefusesAnInvalidSelection(t *testing.T) {
	_, err := templates.Mapper{}.Apply(context.Background(), fixture(t, "ecommerce"), templates.Parts{Modeling: true}, templates.Mapping{}, folder)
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
		tpl.Files[".anfra/data_sources.yml.example"] = []byte("data_sources:\n  ecommerce:\n    " + source)
		if _, err := (templates.Mapper{}).Apply(context.Background(), tpl, parts, templates.Mapping{}, folder); err == nil {
			t.Errorf("%s: applied", name)
		}
	}
}
