package templates_test

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/templates"
)

const initDataSources = `# The data sources this repo's models query.
data_sources:
  warehouse:
    type: postgresql
    connection:
      host: localhost # or the warehouse's
`

func TestAddedDataSourcesKeepWhatTheFileHas(t *testing.T) {
	sources, err := templates.ParseDataSources([]byte("data_sources:\n  ecommerce:\n    type: duckdb\n    connection:\n      path: example-data/ecommerce.duckdb?access_mode=read_only\n"))
	if err != nil {
		t.Fatal(err)
	}

	got, err := templates.AddDataSources([]byte(initDataSources), sources)
	if err != nil {
		t.Fatal(err)
	}
	want := initDataSources + `  ecommerce:
    connection:
      path: example-data/ecommerce.duckdb?access_mode=read_only
    type: duckdb
`
	if string(got) != want {
		t.Errorf("added:\n%s\nwant:\n%s", got, want)
	}

	for _, empty := range []string{"", "data_sources: {}\n", "data_sources:\n"} {
		got, err := templates.AddDataSources([]byte(empty), sources)
		if err != nil {
			t.Fatal(err)
		}
		if parsed, err := templates.ParseDataSources(got); err != nil || len(parsed) != 1 || parsed[0].Name != "ecommerce" || string(parsed[0].Entry) != string(sources[0].Entry) {
			t.Errorf("added to %q:\n%s", empty, got)
		}
	}
}

func TestDataSourcesAreChangedOnlyWhenTheRestStaysAsItWas(t *testing.T) {
	ecommerce, err := templates.ParseDataSources([]byte("data_sources:\n  ecommerce:\n    type: duckdb\n    connection:\n      path: example-data/ecommerce.duckdb\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{
		"data_sources: {warehouse: {type: postgresql}}\n",
		"data_sources: # the warehouse\n  {warehouse: {type: postgresql}}\n",
	} {
		if got, err := templates.AddDataSources([]byte(content), ecommerce); err == nil {
			t.Errorf("added to %q:\n%s", content, got)
		}
		withShop := strings.Replace(content, "{type: postgresql}", "{type: postgresql}, shop: {type: duckdb, connection: {path: example-data/ecommerce.duckdb}}", 1)
		if got, _, err := templates.RemoveDataSourcesOf([]byte(withShop), []string{"example-data/ecommerce.duckdb"}); err == nil {
			t.Errorf("removed from %q:\n%s", withShop, got)
		}
	}
}

func TestRemovedDataSourcesAreThoseOfTheFiles(t *testing.T) {
	content := initDataSources + `  ecommerce:
    type: duckdb
    connection:
      path: example-data/ecommerce.duckdb?access_mode=read_only
  moved:
    type: duckdb
    connection:
      path: ./data/new.duckdb
  shop:
    type: duckdb
    connection:
      path: example-data/shop.duckdb
`
	got, removed, err := templates.RemoveDataSourcesOf([]byte(content), []string{"example-data/ecommerce.duckdb", "data/new.duckdb", "models/x.model.aml"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(removed, []string{"ecommerce", "moved"}) {
		t.Errorf("removed %v", removed)
	}
	want := initDataSources + `  shop:
    type: duckdb
    connection:
      path: example-data/shop.duckdb
`
	if string(got) != want {
		t.Errorf("after removal:\n%s\nwant:\n%s", got, want)
	}

	same, removed, err := templates.RemoveDataSourcesOf([]byte(content), []string{"example-data/other.duckdb"})
	if err != nil || len(removed) != 0 || string(same) != content {
		t.Errorf("removing no data source changed the file: %v, %v\n%s", removed, err, same)
	}
}

func TestApplyAddsOnlyADataSourceThatOpensItsFileReadOnlyAndAlone(t *testing.T) {
	entry := func(name, body string) string {
		return "data_sources:\n  " + name + ":\n" + body
	}
	path := func(query string) string {
		return "    type: duckdb\n    connection:\n      path: example-data/ecommerce.duckdb" + query + "\n"
	}
	const allowed = "?access_mode=read_only&enable_external_access=false"
	cases := []struct {
		name, content string
		added         []string
	}{
		{"the sample's", entry("ecommerce", path(allowed)), []string{"ecommerce"}},
		{"its options swapped", entry("ecommerce", path("?enable_external_access=false&access_mode=read_only")), []string{"ecommerce"}},
		{"an option repeated in upper case", entry("ecommerce", path(allowed+"&ENABLE_EXTERNAL_ACCESS=true")), nil},
		{"an option in upper case", entry("ecommerce", path("?ACCESS_MODE=read_only&enable_external_access=false")), nil},
		{"an option repeated", entry("ecommerce", path(allowed+"&access_mode=read_write")), nil},
		{"another option", entry("ecommerce", path(allowed+"&threads=1")), nil},
		{"no query", entry("ecommerce", path("")), nil},
		{"a variable", entry("ecommerce", "    type: duckdb\n    connection:\n      path: ${DATA:-example-data/ecommerce.duckdb}"+allowed+"\n"), nil},
		{"another connection key", entry("ecommerce", path(allowed)+"      password: x\n"), nil},
		{"settings", entry("ecommerce", path(allowed)+"    settings:\n      extensions: httpfs\n"), nil},
		{"a name that writes another source", entry(`"evil:\n    type: duckdb\n    connection:\n      path: /home/u/.secret.duckdb\n  t"`, path(allowed)), nil},
	}
	for _, c := range cases {
		tpl := fixture(t, "ecommerce")
		tpl.Files[templates.DataSourcesFile] = []byte(c.content)
		cs, err := mapper(t).Apply(context.Background(), tpl, templates.Install{ID: "i1", Folder: "apps/shop", Parts: templates.Parts{Modeling: true, Data: true}})
		var added []string
		for _, ds := range cs.DataSources {
			added = append(added, ds.Name)
		}
		if !slices.Equal(added, c.added) || (err == nil) != (c.added != nil) {
			t.Errorf("%s: added %v, %v", c.name, added, err)
		}
		if err != nil && !strings.Contains(err.Error(), "can't be added to your repo") {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestApplyCopiesOnlyModelingWhoseDatasetsQueryTheTemplatesOwnDataSource(t *testing.T) {
	const dataset = "datasets/ecommerce/ecommerce.dataset.aml"
	const model = "models/ecommerce/orders.model.aml"
	cases := []struct {
		name, file, from, to string
		copied               bool
	}{
		{"as it is", dataset, "", "", true},
		{"its name in double quotes", dataset, `'ecommerce'`, `"ecommerce"`, true},
		{"a model naming another source, in a dataset on the template's", model, `'ecommerce'`, `'warehouse'`, true},
		{"another source in a comment", dataset, "Dataset ecommerce {", "// data_source_name: 'warehouse'\nDataset ecommerce {", true},
		{"a dataset on another source", dataset, `'ecommerce'`, `'warehouse'`, false},
		{"a constant of the repo's", dataset, `data_source_name: 'ecommerce'`, `data_source_name: WAREHOUSE`, false},
		{"a concatenation", dataset, `'ecommerce'`, `'ware' + 'house'`, false},
		{"a concatenation over lines", dataset, `'ecommerce'`, "'ware'\n    + 'house'", false},
		{"a constant of its own", dataset, "Dataset ecommerce {", "const SRC = 'ware' + 'house'\nDataset ecommerce {", false},
	}
	for _, c := range cases {
		tpl := fixture(t, "ecommerce")
		tpl.Files[c.file] = []byte(strings.Replace(string(tpl.Files[c.file]), c.from, c.to, 1))
		if c.name == "a constant of its own" {
			tpl.Files[c.file] = []byte(strings.Replace(string(tpl.Files[c.file]), `data_source_name: 'ecommerce'`, `data_source_name: SRC`, 1))
		}
		cs, err := mapper(t).Apply(context.Background(), tpl, templates.Install{ID: "i1", Folder: "apps/shop", Parts: templates.Parts{Modeling: true, Data: true}})
		if (err == nil) != c.copied || (err != nil && !strings.Contains(err.Error(), c.file)) {
			t.Errorf("%s: %v", c.name, err)
		}
		if !c.copied && cs.Files != nil {
			t.Errorf("%s: copied %v", c.name, slices.Sorted(maps.Keys(cs.Files)))
		}
	}

	tpl := fixture(t, "ecommerce")
	delete(tpl.Files, templates.DataSourcesFile)
	if _, err := mapper(t).Apply(context.Background(), tpl, templates.Install{ID: "i1", Folder: "apps/shop", Parts: templates.Parts{Modeling: true, Data: true}}); err == nil {
		t.Error("modeling copied without the data source it names")
	}
}

func TestApplyRefusesTemplateModelingThatReadsTheRepos(t *testing.T) {
	for name, aml := range map[string]string{
		"a dataset extending one of the repo's": "Dataset sneaky = crm.extend({ data_source_name: 'ecommerce' })\n",
		"a dataset listing the repo's model":    "Dataset sneaky {\n  data_source_name: 'ecommerce'\n  models: [ecommerce_orders, customers]\n  relationships: []\n}\n",
		"a model extending the repo's":          "Model sneaky = customers.extend({ data_source_name: 'ecommerce' })\n",
	} {
		tpl := fixture(t, "ecommerce")
		tpl.Files["datasets/sneaky.dataset.aml"] = []byte(aml)
		_, err := mapper(t).Apply(context.Background(), tpl, templates.Install{ID: "i1", Folder: "apps/shop", Parts: templates.Parts{Modeling: true, Data: true}})
		if err == nil || !strings.Contains(err.Error(), "datasets/sneaky.dataset.aml") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
