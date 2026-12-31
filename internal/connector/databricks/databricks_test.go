package databricks

import (
	"reflect"
	"testing"

	"github.com/holistics/anfra/internal/connector"
	"github.com/holistics/anfra/internal/connector/connectortest"
)

var _ connector.Connector = Connector{}

// informationSchema is a Databricks information schema, as its docs describe
// it: order_lines refers to orders by a composite key declared in the other
// order, and to customers of another catalog.
const informationSchema = `
ATTACH ':memory:' AS information_schema;
CREATE TABLE information_schema.tables (table_catalog, table_schema, table_name, table_type, comment);
INSERT INTO information_schema.tables VALUES
  ('main', 'shop', 'orders', 'MANAGED', 'Order facts'),
  ('main', 'shop', 'order_lines', 'EXTERNAL', NULL),
  ('main', 'shop', 'big_orders', 'VIEW', NULL),
  ('main', 'shop', 'daily_orders', 'MATERIALIZED_VIEW', NULL),
  ('main', 'shop', 'order_events', 'STREAMING_TABLE', NULL),
  ('main', 'shop', 'crm_orders', 'FOREIGN', NULL),
  ('main', 'shop', 'order_metrics', 'METRIC_VIEW', NULL),
  ('main', 'information_schema', 'tables', 'VIEW', NULL);
CREATE TABLE information_schema.columns (table_catalog, table_schema, table_name, column_name, ordinal_position, data_type, full_data_type, comment);
INSERT INTO information_schema.columns VALUES
  ('main', 'shop', 'orders', 'number', 1, 'INT', 'int', NULL),
  ('main', 'shop', 'orders', 'region', 0, 'STRING', 'string', 'Sales region'),
  ('main', 'shop', 'order_lines', 'order_number', 0, 'INT', 'int', NULL),
  ('main', 'shop', 'order_lines', 'order_region', 1, 'STRING', 'string', NULL),
  ('main', 'shop', 'order_lines', 'total', 2, 'DECIMAL', 'decimal(10,2)', NULL),
  ('main', 'shop', 'order_metrics', 'revenue', 0, 'DECIMAL', 'decimal(10,2)', NULL),
  ('main', 'information_schema', 'tables', 'table_name', 0, 'STRING', 'string', NULL);
CREATE TABLE information_schema.table_constraints (constraint_catalog, constraint_schema, constraint_name, constraint_type);
INSERT INTO information_schema.table_constraints VALUES
  ('main', 'shop', 'orders_pk', 'PRIMARY KEY'),
  ('main', 'shop', 'lines_orders_fk', 'FOREIGN KEY'),
  ('main', 'shop', 'lines_customers_fk', 'FOREIGN KEY');
CREATE TABLE information_schema.referential_constraints (constraint_catalog, constraint_schema, constraint_name, unique_constraint_catalog, unique_constraint_schema, unique_constraint_name);
INSERT INTO information_schema.referential_constraints VALUES
  ('main', 'shop', 'lines_orders_fk', 'main', 'shop', 'orders_pk'),
  ('main', 'shop', 'lines_customers_fk', 'crm', 'shop', 'customers_pk');
CREATE TABLE information_schema.key_column_usage (constraint_catalog, constraint_schema, constraint_name, table_catalog, table_schema, table_name, column_name, ordinal_position, position_in_unique_constraint);
INSERT INTO information_schema.key_column_usage VALUES
  ('main', 'shop', 'orders_pk', 'main', 'shop', 'orders', 'number', 2, NULL),
  ('main', 'shop', 'orders_pk', 'main', 'shop', 'orders', 'region', 1, NULL),
  ('main', 'shop', 'lines_orders_fk', 'main', 'shop', 'order_lines', 'order_number', 1, 2),
  ('main', 'shop', 'lines_orders_fk', 'main', 'shop', 'order_lines', 'order_region', 2, 1),
  ('main', 'shop', 'lines_customers_fk', 'main', 'shop', 'order_lines', 'order_region', 1, 1);
`

func TestFetchesTheSchemaFromTheInformationSchema(t *testing.T) {
	snapshot, err := connector.FetchSchema(t.Context(), Connector{}, connectortest.RunSQLOnSQLite(t, informationSchema))
	if err != nil {
		t.Fatal(err)
	}

	name := func(table string) connector.FQName {
		return connector.FQName{Catalog: "main", Schema: "shop", Name: table}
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
		{FQName: name("crm_orders"), Kind: "table"},
		{FQName: name("daily_orders"), Kind: "view"},
		{FQName: name("order_events"), Kind: "table"},
		{
			FQName:  name("order_lines"),
			Kind:    "table",
			Columns: []connector.Column{{Name: "order_number", DataType: "int"}, {Name: "order_region", DataType: "string"}, {Name: "total", DataType: "decimal(10,2)"}},
			Constraints: []connector.Constraint{
				key("order_number", "lines_orders_fk", "FOREIGN KEY", 1, "number"),
				key("order_region", "lines_orders_fk", "FOREIGN KEY", 2, "region"),
			},
		},
		{
			FQName:      name("orders"),
			Kind:        "table",
			Description: "Order facts",
			Columns:     []connector.Column{{Name: "region", DataType: "string", Description: "Sales region"}, {Name: "number", DataType: "int"}},
			Constraints: []connector.Constraint{
				key("region", "orders_pk", "PRIMARY KEY", 1, ""),
				key("number", "orders_pk", "PRIMARY KEY", 2, ""),
			},
		},
	}}
	if !reflect.DeepEqual(snapshot, want) {
		t.Fatalf("snapshot = %+v\nwant %+v", snapshot, want)
	}
}
