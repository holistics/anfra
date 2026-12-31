// Package clickhouse is the connector.Connector of a ClickHouse data source.
package clickhouse

import (
	"context"

	"github.com/holistics/anfra/internal/connector"
)

// Connector fetches the tables and views of every database a ClickHouse data
// source's login can read, and their columns, by SQL on the system tables,
// which show any login the objects it can read. The information schema doesn't:
// it needs a grant of its own. A ClickHouse database is the schema of its
// tables, with no level above it, so the queries select no database_name.
type Connector struct{}

func (Connector) FetchTables(ctx context.Context, run connector.RunSQL) (connector.List[connector.Table], error) {
	rows, err := run(ctx, tablesSQL)
	return connector.TablesOf(rows), err
}

func (Connector) FetchColumns(ctx context.Context, run connector.RunSQL) (connector.List[connector.TableColumn], error) {
	rows, err := run(ctx, columnsSQL)
	return connector.ColumnsOf(rows), err
}

// FetchPrimaryKeys fetches nothing: a ClickHouse primary key says how a table is
// sorted and indexed, and many rows can hold the same one, so it doesn't say
// which column identifies a row.
func (Connector) FetchPrimaryKeys(context.Context, connector.RunSQL) (connector.List[connector.Key], error) {
	return connector.List[connector.Key]{}, nil
}

// FetchForeignKeys fetches nothing: ClickHouse has no foreign keys.
func (Connector) FetchForeignKeys(context.Context, connector.RunSQL) (connector.List[connector.Key], error) {
	return connector.List[connector.Key]{}, nil
}

// systemDatabases are the databases ClickHouse keeps for itself.
const systemDatabases = `('system', 'information_schema', 'INFORMATION_SCHEMA')`

// A materialized view without a target table keeps its rows in a table named
// .inner.<view> or .inner_id.<uuid>, and a refresh of one fills a .tmp table
// first. The view itself is the one to query. The engine of every kind of view
// ends in View, such as MaterializedView.
const tablesSQL = `
SELECT
  t.database AS schema_name,
  t.name     AS table_name,
  CASE WHEN t.engine LIKE '%View' THEN 'view' ELSE 'table' END AS kind,
  t.comment  AS description
FROM system.tables t
WHERE t.database NOT IN ` + systemDatabases + `
  AND t.name NOT LIKE '.inner%'
  AND t.name NOT LIKE '.tmp%'
ORDER BY t.database, t.name
`

// An EPHEMERAL column can only be inserted into, not selected.
const columnsSQL = `
SELECT
  c.database AS schema_name,
  c."table"  AS table_name,
  c.name     AS column_name,
  c.type     AS data_type,
  c.comment  AS description
FROM system.columns c
WHERE c.database NOT IN ` + systemDatabases + `
  AND c."table" NOT LIKE '.inner%'
  AND c."table" NOT LIKE '.tmp%'
  AND c.default_kind <> 'EPHEMERAL'
ORDER BY c.database, c."table", c.position
`
