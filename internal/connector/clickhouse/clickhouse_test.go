package clickhouse

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/connector"
	"github.com/holistics/anfra/internal/connector/connectortest"
)

var _ connector.Connector = Connector{}

// systemTables are ClickHouse's system tables: daily_orders is a materialized
// view, beside the tables that ClickHouse makes to hold such a view's rows.
const systemTables = `
ATTACH ':memory:' AS system;
CREATE TABLE system.tables (database, name, engine, primary_key, comment);
INSERT INTO system.tables VALUES
  ('shop', 'orders', 'MergeTree', 'id', 'Order facts'),
  ('shop', 'big_orders', 'View', '', ''),
  ('shop', 'daily_orders', 'MaterializedView', '', ''),
  ('shop', '.inner_id.0f1e', 'SummingMergeTree', 'day', ''),
  ('shop', '.inner.hourly_orders', 'SummingMergeTree', 'hour', ''),
  ('shop', '.tmp.inner_id.0f1e', 'SummingMergeTree', 'day', ''),
  ('crm', 'customers', 'ReplicatedMergeTree', 'id', ''),
  ('system', 'tables', 'SystemTables', '', ''),
  ('information_schema', 'tables', 'View', '', ''),
  ('INFORMATION_SCHEMA', 'TABLES', 'View', '', '');
CREATE TABLE system.columns (database, "table", name, type, position, default_kind, is_in_primary_key, comment);
INSERT INTO system.columns VALUES
  ('shop', 'orders', 'note', 'Nullable(String)', 2, '', 0, 'Free text'),
  ('shop', 'orders', 'id', 'UInt64', 1, '', 1, ''),
  ('shop', 'orders', 'day', 'Date', 3, 'MATERIALIZED', 0, ''),
  ('shop', 'orders', 'raw', 'String', 4, 'EPHEMERAL', 0, ''),
  ('shop', '.inner_id.0f1e', 'day', 'Date', 1, '', 1, ''),
  ('shop', '.tmp.inner_id.0f1e', 'day', 'Date', 1, '', 1, ''),
  ('shop', 'daily_orders', 'day', 'Date', 1, '', 0, ''),
  ('crm', 'customers', 'id', 'UUID', 1, '', 1, ''),
  ('system', 'tables', 'name', 'String', 1, '', 0, '');
`

// runIn is a connector.RunSQL on systemTables, for a connection to the
// database. SQLite has no currentDatabase().
func runIn(t *testing.T, database string) connector.RunSQL {
	run := connectortest.RunSQLOnSQLite(t, systemTables)
	return func(ctx context.Context, sql string) ([]connector.Row, error) {
		return run(ctx, strings.ReplaceAll(sql, "currentDatabase()", "'"+database+"'"))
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
	// No table has a primary key, though every MergeTree table declares one.
	want := connector.SchemaSnapshot{Tables: []connector.Table{
		{
			FQName:      name("shop", "orders"),
			Description: "Order facts",
			Columns: []connector.Column{
				{Name: "id", DataType: "UInt64"},
				{Name: "note", DataType: "Nullable(String)", Description: "Free text"},
				{Name: "day", DataType: "Date"},
			},
		},
	}}
	if !reflect.DeepEqual(snapshot, want) {
		t.Fatalf("snapshot = %+v\nwant %+v", snapshot, want)
	}
}
