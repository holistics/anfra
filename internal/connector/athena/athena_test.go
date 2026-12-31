package athena

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/connector"
	"github.com/holistics/anfra/internal/connector/connectortest"
)

var _ connector.Connector = Connector{}

const informationSchema = `
ATTACH ':memory:' AS information_schema;
CREATE TABLE information_schema.tables (table_catalog, table_schema, table_name, table_type);
INSERT INTO information_schema.tables VALUES
  ('awsdatacatalog', 'shop', 'orders', 'BASE TABLE'),
  ('awsdatacatalog', 'shop', 'big-orders', 'VIEW'),
  ('awsdatacatalog', 'crm', 'customers', 'BASE TABLE'),
  ('awsdatacatalog', 'information_schema', 'tables', 'BASE TABLE');
CREATE TABLE information_schema.columns (table_catalog, table_schema, table_name, column_name, ordinal_position, data_type, comment, extra_info);
INSERT INTO information_schema.columns VALUES
  ('awsdatacatalog', 'shop', 'orders', 'day', 3, 'date', NULL, 'partition key'),
  ('awsdatacatalog', 'shop', 'orders', 'address', 2, 'row(city varchar, zip varchar)', 'Where it ships', NULL),
  ('awsdatacatalog', 'shop', 'orders', 'id', 1, 'bigint', '', NULL),
  ('awsdatacatalog', 'shop', 'big-orders', 'id', 1, 'bigint', NULL, NULL),
  ('awsdatacatalog', 'crm', 'customers', 'id', 1, 'bigint', NULL, NULL);
`

// runIn is a connector.RunSQL on informationSchema, for a connection to the
// database. SQLite has no current_schema.
func runIn(t *testing.T, database string) connector.RunSQL {
	run := connectortest.RunSQLOnSQLite(t, informationSchema)
	return func(ctx context.Context, sql string) ([]connector.Row, error) {
		return run(ctx, strings.ReplaceAll(sql, "current_schema", "'"+database+"'"))
	}
}

func TestFetchesOnlyTheConnectionsDatabase(t *testing.T) {
	snapshot, err := connector.FetchSchema(t.Context(), Connector{}, runIn(t, "Shop"))
	if err != nil {
		t.Fatal(err)
	}

	name := func(table string) connector.FQName {
		return connector.FQName{Catalog: "awsdatacatalog", Schema: "shop", Name: table}
	}
	want := connector.SchemaSnapshot{Tables: []connector.Table{
		{FQName: name("big-orders"), Kind: "view", Columns: []connector.Column{{Name: "id", DataType: "bigint"}}},
		{FQName: name("orders"), Kind: "table", Columns: []connector.Column{
			{Name: "id", DataType: "bigint"},
			{Name: "address", DataType: "row(city varchar, zip varchar)", Description: "Where it ships"},
			{Name: "day", DataType: "date"},
		}},
	}}
	if !reflect.DeepEqual(snapshot, want) {
		t.Fatalf("snapshot = %+v\nwant %+v", snapshot, want)
	}
}

func TestWarnsThatTheDatabaseHasNoTables(t *testing.T) {
	snapshot, err := connector.FetchSchema(t.Context(), Connector{}, runIn(t, "default"))
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Tables) != 0 || len(snapshot.Warnings) != 1 || !strings.Contains(snapshot.Warnings[0], "connection.database") {
		t.Fatalf("snapshot = %+v\nwant no tables, and a warning that names connection.database", snapshot)
	}
}
