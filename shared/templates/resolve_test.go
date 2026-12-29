package templates_test

import (
	"testing"

	"github.com/holistics/anfra/shared/templates"
)

func TestResolveClassifiesTheStackAgainstTheRepo(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	sources, err := templates.ParseDataSources(tpl.Files[templates.DataSourcesFile])
	if err != nil {
		t.Fatal(err)
	}
	cs := templates.Changeset{Files: map[string][]byte{"apps/ecommerce/overview.html": tpl.Files["apps/overview.html"]}, DataSources: sources}
	for p, content := range tpl.Files {
		if p != templates.DataSourcesFile && p != "manifest.json" && p != "preview.png" && p[:5] != "apps/" {
			cs.Files[p] = content
		}
	}
	repo := templates.Repo{
		Files: map[string][]byte{
			"models/ecommerce/orders.model.aml":        tpl.Files["models/ecommerce/orders.model.aml"],
			"models/legacy/refunds.model.aml":          []byte("// refunds, as we had them\nModel ecommerce_returns {\n  type: 'table'\n}\n"),
			"datasets/ecommerce/ecommerce.dataset.aml": []byte("Dataset ecommerce {\n  models: []\n}\n"),
			"models/customers.model.aml":               []byte("Model customers {}\n"),
		},
		DataSources: []byte("data_sources:\n  ecommerce:\n    type: duckdb\n    connection:\n      path: example-data/ecommerce.duckdb?access_mode=read_only&enable_external_access=false\n  warehouse:\n    type: postgresql\n"),
	}

	res, err := templates.Resolve(cs, repo)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]templates.Status{
		"models/ecommerce/orders.model.aml":        templates.Reused,
		"models/ecommerce/returns.model.aml":       templates.Clash,
		"datasets/ecommerce/ecommerce.dataset.aml": templates.Clash,
		"datasets/ecommerce/returns.dataset.aml":   templates.New,
		"example-data/ecommerce.duckdb":            templates.New,
	}
	if len(res.Files) != len(want) {
		t.Errorf("resolved %d files: %+v", len(res.Files), res.Files)
	}
	for _, f := range res.Files {
		if f.Status != want[f.Name] {
			t.Errorf("%s is %s, want %s (%s)", f.Name, f.Status, want[f.Name], f.Reason)
		}
	}
	for _, f := range res.Files {
		if f.Name == "models/ecommerce/returns.model.aml" && f.Reason != "the model ecommerce_returns is models/legacy/refunds.model.aml's" {
			t.Errorf("the clash says %q", f.Reason)
		}
	}
	if len(res.DataSources) != 1 || res.DataSources[0].Name != "ecommerce" || res.DataSources[0].Status != templates.Reused {
		t.Errorf("data sources = %+v", res.DataSources)
	}

	repo.DataSources = []byte("data_sources:\n  ecommerce:\n    type: postgresql\n")
	res, err = templates.Resolve(cs, repo)
	if err != nil {
		t.Fatal(err)
	}
	if res.DataSources[0].Status != templates.Clash {
		t.Errorf("a data source of another content is %s", res.DataSources[0].Status)
	}

	res, err = templates.Resolve(cs, templates.Repo{})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range append(res.Files, res.DataSources...) {
		if f.Status != templates.New {
			t.Errorf("in an empty repo %s is %s", f.Name, f.Status)
		}
	}
}
