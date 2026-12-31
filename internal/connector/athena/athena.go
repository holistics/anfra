// Package athena is the connector.Connector of an Athena data source.
package athena

import (
	"context"

	"github.com/holistics/anfra/internal/connector"
)

// Connector fetches the tables and views of an Athena data source's database,
// and their columns, by SQL on the information schema. The database is the one
// the connection names, or else the one Athena itself uses, so it is where a
// query finds a table named without its database. An Athena database is the
// schema of its tables, and a data catalog, such as AwsDataCatalog, is above it.
type Connector struct{}

func (Connector) FetchTables(ctx context.Context, run connector.RunSQL) (connector.List[connector.Table], error) {
	rows, err := run(ctx, tablesSQL)
	tables := connector.TablesOf(rows)
	if err == nil && len(rows) == 0 {
		// Athena doesn't say that a database doesn't exist: it has no tables.
		tables.Warnings = append(tables.Warnings,
			"Athena has no tables in the database that this data source uses. If your tables are in another database, set connection.database of the data source to it.")
	}
	return tables, err
}

func (Connector) FetchColumns(ctx context.Context, run connector.RunSQL) (connector.List[connector.TableColumn], error) {
	rows, err := run(ctx, columnsSQL)
	return connector.ColumnsOf(rows), err
}

// FetchPrimaryKeys fetches nothing: Athena's information schema has no keys.
func (Connector) FetchPrimaryKeys(context.Context, connector.RunSQL) (connector.List[connector.Key], error) {
	return connector.List[connector.Key]{}, nil
}

// FetchForeignKeys fetches nothing: Athena's information schema has no keys.
func (Connector) FetchForeignKeys(context.Context, connector.RunSQL) (connector.List[connector.Key], error) {
	return connector.List[connector.Key]{}, nil
}

// Athena stores the names of databases in lowercase, but current_schema can be
// in the case the connection writes it in.

// The information schema has no description of a table.
const tablesSQL = `
SELECT
  t.table_catalog AS database_name,
  t.table_schema  AS schema_name,
  t.table_name    AS table_name,
  CASE WHEN t.table_type = 'VIEW' THEN 'view' ELSE 'table' END AS kind
FROM information_schema.tables t
WHERE t.table_schema = lower(current_schema)
ORDER BY t.table_schema, t.table_name
`

// The columns include the ones a table is partitioned by.
const columnsSQL = `
SELECT
  c.table_catalog AS database_name,
  c.table_schema  AS schema_name,
  c.table_name    AS table_name,
  c.column_name   AS column_name,
  c.data_type     AS data_type,
  c.comment       AS description
FROM information_schema.columns c
WHERE c.table_schema = lower(current_schema)
ORDER BY c.table_schema, c.table_name, c.ordinal_position
`
