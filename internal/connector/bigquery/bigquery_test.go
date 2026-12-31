package bigquery

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/connector"
	"github.com/holistics/anfra/internal/connector/connectortest"
)

var _ connector.Connector = Connector{}

// informationSchemas are the information schemas of two BigQuery datasets,
// holding what BigQuery answered for tables like these: order_lines refers to
// orders by a composite key declared in the other order.
const informationSchemas = `
ATTACH ':memory:' AS shop;
CREATE TABLE shop.TABLES (table_catalog, table_schema, table_name, table_type);
INSERT INTO shop.TABLES VALUES
  ('acme', 'shop', 'orders', 'BASE TABLE'),
  ('acme', 'shop', 'order_lines', 'BASE TABLE'),
  ('acme', 'shop', 'big_orders', 'VIEW'),
  ('acme', 'shop', 'daily_orders', 'MATERIALIZED VIEW'),
  ('acme', 'shop', 'events_20261229', 'BASE TABLE'),
  ('acme', 'shop', 'events_20261230', 'BASE TABLE'),
  ('acme', 'shop', 'sheet_orders', 'EXTERNAL');
CREATE TABLE shop.TABLE_OPTIONS (table_schema, table_name, option_name, option_value);
INSERT INTO shop.TABLE_OPTIONS VALUES
  ('shop', 'orders', 'description', '"The shop''s \"orders\""'),
  ('shop', 'orders', 'labels', '[STRUCT("team", "sales")]'),
  ('shop', 'order_lines', 'labels', '[STRUCT("team", "sales")]');
CREATE TABLE shop.COLUMNS (table_catalog, table_schema, table_name, column_name, ordinal_position, is_hidden, data_type);
INSERT INTO shop.COLUMNS VALUES
  ('acme', 'shop', 'orders', 'number', 2, 'NO', 'INT64'),
  ('acme', 'shop', 'orders', 'region', 1, 'NO', 'STRING'),
  ('acme', 'shop', 'orders', '_PARTITIONTIME', NULL, 'YES', 'TIMESTAMP'),
  ('acme', 'shop', 'order_lines', 'order_number', 1, 'NO', 'INT64'),
  ('acme', 'shop', 'order_lines', 'order_region', 2, 'NO', 'STRING'),
  ('acme', 'shop', 'order_lines', 'address', 3, 'NO', 'STRUCT<city STRING>');
CREATE TABLE shop.COLUMN_FIELD_PATHS (table_schema, table_name, column_name, field_path, description);
INSERT INTO shop.COLUMN_FIELD_PATHS VALUES
  ('shop', 'orders', 'region', 'region', 'Sales region'),
  ('shop', 'orders', 'number', 'number', NULL),
  ('shop', 'order_lines', 'address', 'address', 'Where it ships'),
  ('shop', 'order_lines', 'address', 'address.city', 'A nested field');
CREATE TABLE shop.KEY_COLUMN_USAGE (constraint_schema, constraint_name, table_catalog, table_schema, table_name, column_name, ordinal_position, position_in_unique_constraint);
INSERT INTO shop.KEY_COLUMN_USAGE VALUES
  ('shop', 'orders.pk$', 'acme', 'shop', 'orders', 'number', 2, NULL),
  ('shop', 'orders.pk$', 'acme', 'shop', 'orders', 'region', 1, NULL),
  ('shop', 'order_lines.fk$1', 'acme', 'shop', 'order_lines', 'order_number', 1, 2),
  ('shop', 'order_lines.fk$1', 'acme', 'shop', 'order_lines', 'order_region', 2, 1);
CREATE TABLE shop.CONSTRAINT_COLUMN_USAGE (constraint_schema, constraint_name, table_catalog, table_schema, table_name, column_name);
INSERT INTO shop.CONSTRAINT_COLUMN_USAGE VALUES
  ('shop', 'orders.pk$', 'acme', 'shop', 'orders', 'region'),
  ('shop', 'orders.pk$', 'acme', 'shop', 'orders', 'number'),
  ('shop', 'order_lines.fk$1', 'acme', 'shop', 'orders', 'number'),
  ('shop', 'order_lines.fk$1', 'acme', 'shop', 'orders', 'region');

ATTACH ':memory:' AS crm;
CREATE TABLE crm.TABLES AS SELECT 'acme' AS table_catalog, 'crm' AS table_schema, 'leads' AS table_name, 'BASE TABLE' AS table_type;
CREATE TABLE crm.TABLE_OPTIONS (table_schema, table_name, option_name, option_value);
CREATE TABLE crm.COLUMNS AS SELECT 'acme' AS table_catalog, 'crm' AS table_schema, 'leads' AS table_name, 'id' AS column_name, 1 AS ordinal_position, 'NO' AS is_hidden, 'INT64' AS data_type;
CREATE TABLE crm.COLUMN_FIELD_PATHS (table_schema, table_name, column_name, field_path, description);
CREATE TABLE crm.KEY_COLUMN_USAGE (constraint_schema, constraint_name, table_catalog, table_schema, table_name, column_name, ordinal_position, position_in_unique_constraint);
CREATE TABLE crm.CONSTRAINT_COLUMN_USAGE (constraint_schema, constraint_name, table_catalog, table_schema, table_name, column_name);
`

// runOnSQLite runs BigQuery's SQL on SQLite, where a dataset's information
// schema is a database of the dataset's name.
func runOnSQLite(t *testing.T) connector.RunSQL {
	run := connectortest.RunSQLOnSQLite(t, informationSchemas)
	return func(ctx context.Context, sql string) ([]connector.Row, error) {
		return run(ctx, strings.NewReplacer(
			"`.INFORMATION_SCHEMA.", "`.",
			"JSON_VALUE(SAFE.PARSE_JSON(o.option_value))", "json_extract(o.option_value, '$')",
		).Replace(sql))
	}
}

func newConnector(t *testing.T, settings map[string]any) Connector {
	t.Helper()
	c, err := New(settings)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestFetchesTheSchemaOfTheListedDatasets(t *testing.T) {
	c := newConnector(t, map[string]any{"datasets": []any{"shop", "crm"}})
	snapshot, err := connector.FetchSchema(t.Context(), c, runOnSQLite(t))
	if err != nil {
		t.Fatal(err)
	}

	name := func(table string) connector.FQName {
		return connector.FQName{Catalog: "acme", Schema: "shop", Name: table}
	}
	key := func(column, constraint, keyType string, position int, refersTo string) connector.Constraint {
		c := connector.Constraint{Column: column, Name: constraint, Type: keyType, OrdinalPosition: position}
		if refersTo != "" {
			c.References = &connector.ColumnRef{Table: name("orders"), Column: refersTo}
		}
		return c
	}
	want := connector.SchemaSnapshot{Tables: []connector.Table{
		{FQName: name("big_orders"), Kind: "view"},
		{FQName: name("daily_orders"), Kind: "view"},
		{FQName: name("events_20261229"), Kind: "table"},
		{FQName: name("events_20261230"), Kind: "table"},
		{
			FQName: name("order_lines"),
			Kind:   "table",
			Columns: []connector.Column{
				{Name: "order_number", DataType: "INT64"},
				{Name: "order_region", DataType: "STRING"},
				{Name: "address", DataType: "STRUCT<city STRING>", Description: "Where it ships"},
			},
			Constraints: []connector.Constraint{
				key("order_number", "order_lines.fk$1", "FOREIGN KEY", 1, "number"),
				key("order_region", "order_lines.fk$1", "FOREIGN KEY", 2, "region"),
			},
		},
		{
			FQName:      name("orders"),
			Kind:        "table",
			Description: `The shop's "orders"`,
			Columns:     []connector.Column{{Name: "region", DataType: "STRING", Description: "Sales region"}, {Name: "number", DataType: "INT64"}},
			Constraints: []connector.Constraint{
				key("region", "orders.pk$", "PRIMARY KEY", 1, ""),
				key("number", "orders.pk$", "PRIMARY KEY", 2, ""),
			},
		},
		{FQName: name("sheet_orders"), Kind: "table"},
		{
			FQName:  connector.FQName{Catalog: "acme", Schema: "crm", Name: "leads"},
			Kind:    "table",
			Columns: []connector.Column{{Name: "id", DataType: "INT64"}},
		},
	}}
	if !reflect.DeepEqual(snapshot, want) {
		t.Fatalf("snapshot = %+v\nwant %+v", snapshot, want)
	}
}

func TestReadsAWholeRegionWhenNoDatasetIsListed(t *testing.T) {
	for region, settings := range map[string]map[string]any{
		"us":              nil,
		"eu":              {"region": "EU"},
		"asia-southeast1": {"region": "asia-southeast1", "maximum_bytes_billed": 1},
	} {
		var ran []string
		snapshot, err := connector.FetchSchema(t.Context(), newConnector(t, settings), func(_ context.Context, sql string) ([]connector.Row, error) {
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
		// A wrong region has no tables, which BigQuery doesn't report as an error.
		if len(snapshot.Warnings) != 1 || !strings.Contains(snapshot.Warnings[0], `"`+region+`"`) || !strings.Contains(snapshot.Warnings[0], "settings.region") {
			t.Errorf("%s: warnings = %q", region, snapshot.Warnings)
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
