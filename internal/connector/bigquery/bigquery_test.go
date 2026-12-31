package bigquery

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/connector"
)

var _ connector.Connector = Connector{}

func newConnector(t *testing.T, settings map[string]any) Connector {
	t.Helper()
	c, err := New(settings)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestReadsEveryListedDataset(t *testing.T) {
	var ran int
	run := func(_ context.Context, sql string) ([]connector.Row, error) {
		ran++
		for _, dataset := range []string{"shop", "crm"} {
			if strings.Contains(sql, "`"+dataset+"`.INFORMATION_SCHEMA.TABLES") {
				return []connector.Row{{"database_name": "acme", "schema_name": dataset, "table_name": "orders"}}, nil
			}
		}
		return nil, nil
	}

	snapshot, err := connector.FetchSchema(t.Context(), newConnector(t, map[string]any{"datasets": []any{"shop", "crm"}}), run)
	if err != nil {
		t.Fatal(err)
	}

	want := []connector.Table{
		{FQName: connector.FQName{Catalog: "acme", Schema: "shop", Name: "orders"}},
		{FQName: connector.FQName{Catalog: "acme", Schema: "crm", Name: "orders"}},
	}
	if ran != 8 || !reflect.DeepEqual(snapshot.Tables, want) {
		t.Fatalf("ran %d statements, tables = %+v", ran, snapshot.Tables)
	}
}

func TestReadsAWholeRegionWhenNoDatasetIsListed(t *testing.T) {
	for region, settings := range map[string]map[string]any{
		"us":              nil,
		"eu":              {"region": "EU"},
		"asia-southeast1": {"region": "asia-southeast1", "maximum_bytes_billed": 1},
	} {
		var ran []string
		_, err := connector.FetchSchema(t.Context(), newConnector(t, settings), func(_ context.Context, sql string) ([]connector.Row, error) {
			ran = append(ran, sql)
			return nil, nil
		})
		if err != nil || len(ran) != 4 {
			t.Fatalf("%s: ran %d statements, %v", region, len(ran), err)
		}
		for _, sql := range ran {
			views := strings.Count(sql, "INFORMATION_SCHEMA.")
			if views == 0 || strings.Count(sql, "`region-"+region+"`.INFORMATION_SCHEMA.") != views {
				t.Errorf("%s: a view isn't the region's in %s", region, sql)
			}
		}
	}
}

func TestSaysWhatItCouldNotRead(t *testing.T) {
	denied := errors.New("access denied")
	run := func(context.Context, string) ([]connector.Row, error) { return nil, denied }
	for want, settings := range map[string]map[string]any{
		"settings.datasets": nil, // the way out of a region the login can't read
		`dataset "shop"`:    {"datasets": []any{"shop"}},
	} {
		if _, err := connector.FetchSchema(t.Context(), newConnector(t, settings), run); !errors.Is(err, denied) || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to name %s", err, want)
		}
	}
}

func TestRefusesSettingsItCannotRead(t *testing.T) {
	for _, tc := range []struct {
		settings map[string]any
		want     string
	}{
		{map[string]any{"datasets": "shop"}, "settings.datasets must be a list"},
		{map[string]any{"datasets": []any{}}, "settings.datasets must be a list"},
		{map[string]any{"datasets": nil}, "settings.datasets must be a list"},
		{map[string]any{"datasets": []any{"shop", "other-project.shop"}}, `"other-project.shop"`},
		{map[string]any{"datasets": []any{"a`b"}}, "isn't a dataset name"},
		{map[string]any{"datasets": []any{7}}, "isn't a dataset name"},
		{map[string]any{"region": "us`"}, "settings.region must be"},
		{map[string]any{"region": 1}, "settings.region must be"},
	} {
		if _, err := New(tc.settings); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("New(%v) = %v, want %q", tc.settings, err, tc.want)
		}
	}
}
