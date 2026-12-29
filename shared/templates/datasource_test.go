package templates_test

import (
	"slices"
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
