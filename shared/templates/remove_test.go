package templates_test

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/templates"
)

// installedStack is a repo holding the ecommerce template's modeling and
// data as they install, beside files of its own.
func installedStack(t *testing.T, files map[string]string) map[string]string {
	t.Helper()
	tpl := fixture(t, "ecommerce")
	repo := map[string]string{
		templates.DataSourcesFile: warehouseSources + string(tpl.Files[templates.DataSourcesFile])[len("data_sources:\n"):],
	}
	for p, content := range tpl.Files {
		if strings.HasPrefix(p, "models/") || strings.HasPrefix(p, "datasets/") || strings.HasPrefix(p, "example-data/") {
			repo[p] = string(content)
		}
	}
	for p, content := range files {
		repo[p] = content
	}
	return repo
}

func removal(t *testing.T, files map[string]string, apps map[string][]byte) templates.Removal {
	t.Helper()
	repo, err := templates.ReadRepo(repoDir(t, files))
	if err != nil {
		t.Fatal(err)
	}
	repo.ID = "user-repo"
	r, err := mapper(t).Removal(context.Background(), fixture(t, "ecommerce"), repo, apps)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

var stackFiles = []string{
	"datasets/ecommerce/ecommerce.dataset.aml", "datasets/ecommerce/returns.dataset.aml", "example-data/ecommerce.duckdb",
	"models/ecommerce/orders.model.aml", "models/ecommerce/returns.model.aml",
}

func TestRemovalDeletesTheTemplatesFilesThatNothingUses(t *testing.T) {
	r := removal(t, installedStack(t, map[string]string{
		"models/customers.model.aml": customersModel,
		"datasets/crm.dataset.aml":   crmDataset,
	}), map[string][]byte{"apps/crm.html": []byte(`<meta name="anfra-datasets" content="crm">`)})
	if !slices.Equal(r.Files, stackFiles) || len(r.Kept) != 0 {
		t.Errorf("removal %+v", r)
	}
}

func TestRemovalKeepsAnEditedFileAndWhatTheRepoUses(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	edited := installedStack(t, map[string]string{"models/ecommerce/returns.model.aml": string(tpl.Files["models/ecommerce/returns.model.aml"]) + "\n"})
	r := removal(t, edited, nil)
	if slices.Contains(r.Files, "models/ecommerce/returns.model.aml") || !kept(r, "models/ecommerce/returns.model.aml") {
		t.Errorf("an edited file: %+v", r)
	}

	for name, c := range map[string]struct {
		files map[string]string
		apps  map[string][]byte
	}{
		"a dataset of yours on its model": {files: map[string]string{
			"datasets/mine.dataset.aml": "Dataset mine {\n  data_source_name: 'ecommerce'\n  models: [ecommerce_orders]\n  relationships: []\n}\n",
		}},
		"an app listing its dataset": {apps: map[string][]byte{"apps/kept.html": []byte(`<meta name="anfra-datasets" content="ecommerce">`)}},
	} {
		r := removal(t, installedStack(t, c.files), c.apps)
		if len(r.Files) != 0 || !kept(r, "models/ecommerce/orders.model.aml") || !kept(r, "example-data/ecommerce.duckdb") {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

func TestRemovalKeepsDataYourModelingQueries(t *testing.T) {
	r := removal(t, installedStack(t, map[string]string{
		"models/mine.model.aml":     "Model my_orders {\n  type: 'table'\n  label: 'M'\n  data_source_name: 'ecommerce'\n  table_name: 'main.orders'\n  dimension id { label: 'I' type: 'number' }\n}\n",
		"datasets/mine.dataset.aml": "Dataset mine {\n  data_source_name: 'ecommerce'\n  models: [my_orders]\n  relationships: []\n}\n",
	}), nil)
	if slices.Contains(r.Files, "example-data/ecommerce.duckdb") || !kept(r, "example-data/ecommerce.duckdb") || !slices.Contains(r.Files, "models/ecommerce/orders.model.aml") {
		t.Errorf("removal %+v", r)
	}
}

func kept(r templates.Removal, p string) bool {
	return slices.ContainsFunc(r.Kept, func(k templates.Resolved) bool { return k.Name == p && k.Reason != "" })
}

func TestRemovalKeepsDataYourOwnDataSourceReads(t *testing.T) {
	files := installedStack(t, nil)
	files[templates.DataSourcesFile] += "  mine:\n    type: duckdb\n    connection:\n      path: example-data/ecommerce.duckdb\n"
	for _, extra := range []map[string]string{nil, {
		"models/mine.model.aml":     "Model my_orders {\n  type: 'table'\n  label: 'M'\n  data_source_name: 'mine'\n  table_name: 'main.orders'\n  dimension id { label: 'I' type: 'number' }\n}\n",
		"datasets/mine.dataset.aml": "Dataset mine {\n  data_source_name: 'mine'\n  models: [my_orders]\n  relationships: []\n}\n",
	}} {
		repo := maps.Clone(files)
		maps.Copy(repo, extra)
		if r := removal(t, repo, nil); slices.Contains(r.Files, "example-data/ecommerce.duckdb") || !kept(r, "example-data/ecommerce.duckdb") {
			t.Errorf("with %d files of yours, removal %+v", len(extra), r)
		}
	}
}
