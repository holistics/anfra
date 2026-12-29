package templates_test

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/templates"
)

// repoDir is a repo on disk holding files.
func repoDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for p, content := range files {
		f := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(f), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const (
	warehouseSources = "data_sources:\n  warehouse:\n    type: postgresql\n"
	customersModel   = "Model customers {\n  type: 'table'\n  label: 'C'\n  data_source_name: 'warehouse'\n  table_name: 'c'\n  dimension id { label: 'I' type: 'number' }\n}\n"
	crmDataset       = "Dataset crm {\n  data_source_name: 'warehouse'\n  models: [customers]\n  relationships: []\n}\n"
)

// resolve resolves the ecommerce template's modeling and data, installed by
// Apply, against a repo holding files.
func resolve(t *testing.T, files map[string]string) (templates.Resolution, error) {
	t.Helper()
	m := mapper(t)
	cs, err := m.Apply(context.Background(), fixture(t, "ecommerce"), templates.Install{ID: "i1", Folder: "apps/shop", Parts: templates.Parts{Modeling: true, Data: true}})
	if err != nil {
		t.Fatal(err)
	}
	repo, err := templates.ReadRepo(repoDir(t, files))
	if err != nil {
		t.Fatal(err)
	}
	repo.ID = "user-repo"
	return m.Resolve(context.Background(), cs, repo)
}

func statuses(res templates.Resolution) map[string]templates.Resolved {
	out := map[string]templates.Resolved{}
	for _, r := range res.Files {
		out[r.Name] = r
	}
	return out
}

func TestResolveClassifiesTheTemplateAgainstTheRepo(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	res, err := resolve(t, map[string]string{
		"models/customers.model.aml":        customersModel,
		"datasets/crm.dataset.aml":          crmDataset,
		"models/ecommerce/orders.model.aml": string(tpl.Files["models/ecommerce/orders.model.aml"]),
		"example-data/ecommerce.duckdb":     string(tpl.Files["example-data/ecommerce.duckdb"]),
		templates.DataSourcesFile:           warehouseSources,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]templates.Status{
		"models/ecommerce/orders.model.aml":        templates.Reused,
		"models/ecommerce/returns.model.aml":       templates.New,
		"datasets/ecommerce/ecommerce.dataset.aml": templates.New,
		"datasets/ecommerce/returns.dataset.aml":   templates.New,
		"example-data/ecommerce.duckdb":            templates.Reused,
	}
	got := statuses(res)
	if len(got) != len(want) {
		t.Errorf("resolved %+v", res.Files)
	}
	for p, s := range want {
		if got[p].Status != s {
			t.Errorf("%s is %+v, want %s", p, got[p], s)
		}
	}
	if len(res.DataSources) != 1 || res.DataSources[0].Status != templates.New {
		t.Errorf("data sources = %+v", res.DataSources)
	}
}

func TestResolveClashesWithWhatTheRepoHas(t *testing.T) {
	cases := map[string]struct {
		files       map[string]string
		file, says  string
		dataSources string
	}{
		"other content at a path": {
			files: map[string]string{"models/ecommerce/orders.model.aml": "// ours\n"},
			file:  "models/ecommerce/orders.model.aml", says: "other content",
		},
		"a path in another case": {
			files: map[string]string{"models/ecommerce/Orders.model.aml": "// ours\n"},
			file:  "models/ecommerce/orders.model.aml", says: "Orders.model.aml",
		},
		"the repo's own data at a data file's path": {
			files: map[string]string{"example-data/ecommerce.duckdb": "the user's own data"},
			file:  "example-data/ecommerce.duckdb", says: "other content",
		},
		"a data file in another case": {
			files: map[string]string{"example-data/Ecommerce.duckdb": "the user's own data"},
			file:  "example-data/ecommerce.duckdb", says: "example-data/Ecommerce.duckdb",
		},
		"a data folder in another case": {
			files: map[string]string{"Example-Data/ecommerce.duckdb": "the user's own data"},
			file:  "example-data/ecommerce.duckdb", says: "Example-Data/ecommerce.duckdb",
		},
		"a file in place of a folder": {
			files: map[string]string{"example-data": "not a folder"},
			file:  "example-data/ecommerce.duckdb", says: "example-data isn't a folder",
		},
		"a model of the same name": {
			files: map[string]string{"models/legacy/refunds.model.aml": strings.ReplaceAll(customersModel, "customers", "ecommerce_returns")},
			file:  "models/ecommerce/returns.model.aml", says: "the model ecommerce_returns is models/legacy/refunds.model.aml's",
		},
		"a dataset after a comment": {
			files: map[string]string{
				"models/customers.model.aml":     customersModel,
				"datasets/legacy.dataset.aml":    "/* the old one */ " + strings.ReplaceAll(crmDataset, "crm", "ecommerce_refunds"),
				"datasets/unrelated.dataset.aml": crmDataset,
			},
			file: "datasets/ecommerce/returns.dataset.aml", says: "the dataset ecommerce_refunds is datasets/legacy.dataset.aml's",
		},
	}
	for name, c := range cases {
		files := map[string]string{templates.DataSourcesFile: warehouseSources}
		maps.Copy(files, c.files)
		res, err := resolve(t, files)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := statuses(res)[c.file]; got.Status != templates.Clash || !strings.Contains(got.Reason, c.says) {
			t.Errorf("%s: %s is %+v", name, c.file, got)
		}
	}
}

func TestResolveRefusesATemplateThatChangesTheReposModeling(t *testing.T) {
	cases := map[string]map[string]string{
		"fills a broken dataset's missing model": {
			"datasets/broken.dataset.aml": "Dataset broken {\n  data_source_name: 'warehouse'\n  models: [ecommerce_orders]\n  relationships: []\n}\n",
		},
		"fills a broken dataset's missing model, in a dot folder": {
			".old/broken.aml": "Dataset broken {\n  data_source_name: 'warehouse'\n  models: [ecommerce_orders]\n  relationships: []\n}\n",
		},
	}
	for name, files := range cases {
		files[templates.DataSourcesFile] = warehouseSources
		res, err := resolve(t, files)
		if err == nil || !strings.Contains(err.Error(), "no longer give this problem") {
			t.Errorf("%s: resolved %+v, %v", name, res, err)
		}
	}
}

func TestResolveRefusesATemplateSourceThatAUsersDatasetAlreadyNames(t *testing.T) {
	ecommerceCustomers := strings.ReplaceAll(customersModel, "'warehouse'", "'ecommerce'")
	ecommerceCRM := strings.ReplaceAll(crmDataset, "'warehouse'", "'ecommerce'")
	cases := map[string]map[string]string{
		"a dataset on a source data_sources.yml doesn't set up": {
			"models/customers.model.aml": ecommerceCustomers,
			"datasets/crm.dataset.aml":   ecommerceCRM,
			templates.DataSourcesFile:    warehouseSources,
		},
		"a dataset on a source, with no data_sources.yml": {
			"models/customers.model.aml": ecommerceCustomers,
			"datasets/crm.dataset.aml":   ecommerceCRM,
		},
	}
	for name, files := range cases {
		res, err := resolve(t, files)
		if err == nil || !strings.Contains(err.Error(), "crm") || !strings.Contains(err.Error(), "ecommerce") {
			t.Errorf("%s: resolved %+v, %v", name, res, err)
		}
	}
}
