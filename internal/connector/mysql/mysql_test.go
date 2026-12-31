package mysql

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/connector"
	"github.com/holistics/anfra/internal/connector/connectortest"
)

var _ connector.Connector = Connector{}

// informationSchema is a MySQL information schema: order_lines refers to orders
// by a composite key declared in the other order, and to customers of another
// database.
const informationSchema = `
ATTACH ':memory:' AS information_schema;
CREATE TABLE information_schema.tables (table_catalog, table_schema, table_name, table_type, table_comment);
INSERT INTO information_schema.tables VALUES
  ('def', 'shop', 'orders', 'BASE TABLE', 'Order facts'),
  ('def', 'shop', 'order_lines', 'BASE TABLE', ''),
  ('def', 'shop', 'big_orders', 'VIEW', 'VIEW'),
  ('def', 'shop', 'prices', 'SYSTEM VERSIONED', ''),
  ('def', 'shop', 'order_numbers', 'SEQUENCE', ''),
  ('def', 'crm', 'customers', 'BASE TABLE', ''),
  ('def', 'mysql', 'user', 'BASE TABLE', ''),
  ('def', 'sys', 'version', 'VIEW', 'VIEW'),
  ('def', 'performance_schema', 'threads', 'BASE TABLE', ''),
  ('def', 'information_schema', 'TABLES', 'SYSTEM VIEW', '');
CREATE TABLE information_schema.columns (table_schema, table_name, column_name, ordinal_position, data_type, column_type, column_comment);
INSERT INTO information_schema.columns VALUES
  ('shop', 'orders', 'number', 2, 'int', 'int', ''),
  ('shop', 'orders', 'region', 1, 'char', 'char(2)', 'Sales region'),
  ('shop', 'order_lines', 'order_number', 1, 'int', 'int', ''),
  ('shop', 'order_lines', 'order_region', 2, 'char', 'char(2)', ''),
  ('shop', 'order_lines', 'total', 3, 'decimal', 'decimal(10,2)', ''),
  ('shop', 'big_orders', 'number', 1, 'int', 'int', ''),
  ('shop', 'order_numbers', 'start_value', 1, 'bigint', 'bigint(21)', ''),
  ('crm', 'customers', 'region', 1, 'char', 'char(2)', ''),
  ('mysql', 'user', 'Host', 1, 'char', 'char(255)', '');
CREATE TABLE information_schema.key_column_usage (constraint_name, table_schema, table_name, column_name, ordinal_position, referenced_table_schema, referenced_table_name, referenced_column_name);
INSERT INTO information_schema.key_column_usage VALUES
  ('PRIMARY', 'shop', 'orders', 'number', 2, NULL, NULL, NULL),
  ('PRIMARY', 'shop', 'orders', 'region', 1, NULL, NULL, NULL),
  ('orders_number_uq', 'shop', 'orders', 'number', 1, NULL, NULL, NULL),
  ('lines_orders_fk', 'shop', 'order_lines', 'order_number', 1, 'shop', 'orders', 'number'),
  ('lines_orders_fk', 'shop', 'order_lines', 'order_region', 2, 'shop', 'orders', 'region'),
  ('lines_customers_fk', 'shop', 'order_lines', 'order_region', 1, 'crm', 'customers', 'region'),
  ('PRIMARY', 'mysql', 'user', 'Host', 1, NULL, NULL, NULL);
`

// runIn is a connector.RunSQL on informationSchema, for a connection to the
// database. SQLite has no DATABASE().
func runIn(t *testing.T, database string) connector.RunSQL {
	run := connectortest.RunSQLOnSQLite(t, informationSchema)
	return func(ctx context.Context, sql string) ([]connector.Row, error) {
		return run(ctx, strings.ReplaceAll(sql, "DATABASE()", "'"+database+"'"))
	}
}

func TestFetchesOnlyTheConnectionsDatabase(t *testing.T) {
	snapshot, err := connector.FetchSchema(t.Context(), Connector{}, runIn(t, "shop"))
	if err != nil {
		t.Fatal(err)
	}

	name := func(database, table string) connector.FQName {
		return connector.FQName{Schema: database, Name: table}
	}
	primary := func(column string, position int) connector.Constraint {
		return connector.Constraint{Column: column, Name: "PRIMARY", Type: "PRIMARY KEY", OrdinalPosition: position}
	}
	foreign := func(column, constraint string, position int, table connector.FQName, refersTo string) connector.Constraint {
		return connector.Constraint{
			Column: column, Name: constraint, Type: "FOREIGN KEY", OrdinalPosition: position,
			References: &connector.ColumnRef{Table: table, Column: refersTo},
		}
	}
	want := connector.SchemaSnapshot{Tables: []connector.Table{
		{
			FQName:  name("shop", "order_lines"),
			Columns: []connector.Column{{Name: "order_number", DataType: "int"}, {Name: "order_region", DataType: "char(2)"}, {Name: "total", DataType: "decimal(10,2)"}},
			Constraints: []connector.Constraint{
				foreign("order_region", "lines_customers_fk", 1, name("crm", "customers"), "region"),
				foreign("order_number", "lines_orders_fk", 1, name("shop", "orders"), "number"),
				foreign("order_region", "lines_orders_fk", 2, name("shop", "orders"), "region"),
			},
		},
		{
			FQName:      name("shop", "orders"),
			Description: "Order facts",
			Columns:     []connector.Column{{Name: "region", DataType: "char(2)", Description: "Sales region"}, {Name: "number", DataType: "int"}},
			Constraints: []connector.Constraint{primary("region", 1), primary("number", 2)},
		},
		{FQName: name("shop", "prices")},
	}}
	if !reflect.DeepEqual(snapshot, want) {
		t.Fatalf("snapshot = %+v\nwant %+v", snapshot, want)
	}
}
