package templates_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/holistics/anfra/shared/templates"
)

// The install record's example, as the app templates design writes it: an
// apps-only install with a mapping, where two template datasets map onto one,
// and a whole-stack install whose modeling and data another install reuses.
const example = `installs:
  apps/acme/anfra-templates/ecommerce-overview:
    template: acme/anfra-templates/ecommerce-overview
    version: 1.2.0
    commit: 3f2a9c1
    parts:
      apps: [overview.html, retention.html]
      modeling: false
      data: false
    mapping:
      datasets:
        ecommerce: sales
        ecommerce_returns: sales
      fields:
        aov: net_revenue / orders_count
        ecommerce_orders.created_at: orders.placed_at
        revenue: net_revenue
      values:
        ecommerce_orders.status:
          completed: delivered
    files:
      apps/acme/anfra-templates/ecommerce-overview/overview.html: sha256:9c41e0b7d2a1c3f4e5b6a7980112233445566778899aabbccddeeff001122334
      apps/acme/anfra-templates/ecommerce-overview/retention.html: sha256:51d2a8f0d2a1c3f4e5b6a7980112233445566778899aabbccddeeff001122334
  apps/acme/cohort-retention:
    template: acme/cohort-retention
    version: 1.0.0
    commit: 8be02d4
    parts:
      apps: [cohorts.html]
      modeling: true
      data: true
    mapping: {}
    files:
      apps/acme/cohort-retention/cohorts.html: sha256:0a7f3c21d2a1c3f4e5b6a7980112233445566778899aabbccddeeff001122334
      datasets/ecommerce/ecommerce.dataset.aml: sha256:77c2f5a9d2a1c3f4e5b6a7980112233445566778899aabbccddeeff001122334
      example-data/ecommerce.duckdb: sha256:d18e6b40d2a1c3f4e5b6a7980112233445566778899aabbccddeeff001122334
      models/ecommerce/orders.model.aml: sha256:e4b19d06d2a1c3f4e5b6a7980112233445566778899aabbccddeeff001122334
  apps/acme/ecommerce-stack:
    template: acme/anfra-templates/ecommerce-stack
    version: 2.0.0
    commit: 1c0ffee
    parts:
      apps: []
      modeling: true
      data: true
    mapping: {}
    files:
      datasets/ecommerce/ecommerce.dataset.aml: sha256:77c2f5a9d2a1c3f4e5b6a7980112233445566778899aabbccddeeff001122334
      example-data/ecommerce.duckdb: sha256:d18e6b40d2a1c3f4e5b6a7980112233445566778899aabbccddeeff001122334
      models/ecommerce/orders.model.aml: sha256:e4b19d06d2a1c3f4e5b6a7980112233445566778899aabbccddeeff001122334
`

func TestRecordRoundTrips(t *testing.T) {
	r, err := templates.Parse([]byte(example))
	if err != nil {
		t.Fatal(err)
	}
	overview := r.Installs["apps/acme/anfra-templates/ecommerce-overview"]
	if overview.Template != "acme/anfra-templates/ecommerce-overview" || overview.Version != "1.2.0" || overview.Commit != "3f2a9c1" {
		t.Errorf("overview: %+v", overview)
	}
	if !slices.Equal(overview.Parts.Apps, []string{"overview.html", "retention.html"}) || overview.Parts.Modeling || overview.Parts.Data {
		t.Errorf("overview's parts: %+v", overview.Parts)
	}
	m := overview.Mapping
	if m.Datasets["ecommerce"] != "sales" || m.Datasets["ecommerce_returns"] != "sales" || m.Fields["aov"] != "net_revenue / orders_count" || m.Values["ecommerce_orders.status"]["completed"] != "delivered" {
		t.Errorf("overview's mapping: %+v", m)
	}
	cohorts := r.Installs["apps/acme/cohort-retention"]
	if !cohorts.Parts.Modeling || !cohorts.Parts.Data || len(cohorts.Mapping.Datasets) != 0 || len(cohorts.Files) != 4 {
		t.Errorf("cohorts: %+v", cohorts)
	}
	if got := string(r.Format()); got != example {
		t.Errorf("formatted:\n%s\nwant:\n%s", got, example)
	}
}

// Writing orders installs, mappings and files by name, whatever order they
// were added in, so each install has one place in the file.
func TestFormatOrdersByName(t *testing.T) {
	r := templates.Record{Installs: map[string]templates.Install{}}
	for _, folder := range []string{"apps/b", "apps/a", "apps/c"} {
		r.Installs[folder] = templates.Install{Template: "acme/" + folder, Version: "1.0.0", Commit: "abc1234",
			Parts: templates.Parts{Apps: []string{"x.html"}}, Files: map[string]string{folder + "/x.html": templates.Hash([]byte(folder))}}
	}
	again, err := templates.Parse(r.Format())
	if err != nil {
		t.Fatal(err)
	}
	if string(again.Format()) != string(r.Format()) {
		t.Errorf("formatting isn't stable:\n%s", r.Format())
	}
	want := "installs:\n  apps/a:\n"
	if got := string(r.Format()); got[:len(want)] != want {
		t.Errorf("formatted:\n%s", got)
	}
}

func TestInstallsListing(t *testing.T) {
	r, err := templates.Parse([]byte(example))
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string][]string{
		"models/ecommerce/orders.model.aml":                          {"apps/acme/cohort-retention", "apps/acme/ecommerce-stack"},
		"apps/acme/anfra-templates/ecommerce-overview/overview.html": {"apps/acme/anfra-templates/ecommerce-overview"},
		"models/other.model.aml":                                     nil,
	} {
		if got := r.InstallsListing(path); !slices.Equal(got, want) {
			t.Errorf("InstallsListing(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestParseRefusesWhatItDoesntKnow(t *testing.T) {
	for name, content := range map[string]string{
		"an unknown key":          "installs:\n  apps/a:\n    template: acme/a\n    source: acme/a\n",
		"a dataset-level mapping": "installs:\n  apps/a:\n    mapping:\n      ecommerce:\n        dataset: sales\n",
		"a malformed hash":        "installs:\n  apps/a:\n    files:\n      apps/a/x.html: md5:abc\n",
		"not a mapping":           "installs: [apps/a]\n",
	} {
		if _, err := templates.Parse([]byte(content)); err == nil {
			t.Errorf("%s: parsed, want an error", name)
		}
	}
	if r, err := templates.Parse(nil); err != nil || len(r.Installs) != 0 {
		t.Errorf("empty: %+v, %v", r, err)
	}
}

func TestReadAndWrite(t *testing.T) {
	dir := t.TempDir()
	r, err := templates.Read(dir)
	if err != nil || len(r.Installs) != 0 {
		t.Fatalf("a repo with no record: %+v, %v", r, err)
	}
	r, _ = templates.Parse([]byte(example))
	if err := templates.Write(dir, r); err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(filepath.Join(dir, ".anfra", "templates.yml"))
	if err != nil || string(written) != example {
		t.Errorf("written:\n%s\n%v", written, err)
	}
	if again, err := templates.Read(dir); err != nil || len(again.Installs) != 3 {
		t.Errorf("read back: %+v, %v", again, err)
	}
}
