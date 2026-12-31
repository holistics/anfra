// Package mysql is the connector.Connector of a MySQL data source.
package mysql

import (
	"context"

	"github.com/holistics/anfra/internal/connector"
)

// Connector fetches the tables of the database a MySQL data source connects to,
// not its views, with their columns and keys, by SQL on the information schema.
// A MySQL database is the schema of its tables, with no level above it, so the
// queries select no database_name.
type Connector struct{}

func (Connector) FetchTables(ctx context.Context, run connector.RunSQL) (connector.List[connector.Table], error) {
	rows, err := run(ctx, tablesSQL)
	return connector.TablesOf(rows), err
}

func (Connector) FetchColumns(ctx context.Context, run connector.RunSQL) (connector.List[connector.TableColumn], error) {
	rows, err := run(ctx, columnsSQL)
	return connector.ColumnsOf(rows), err
}

func (Connector) FetchPrimaryKeys(ctx context.Context, run connector.RunSQL) (connector.List[connector.Key], error) {
	rows, err := run(ctx, primaryKeysSQL)
	return connector.PrimaryKeysOf(rows), err
}

func (Connector) FetchForeignKeys(ctx context.Context, run connector.RunSQL) (connector.List[connector.Key], error) {
	rows, err := run(ctx, foreignKeysSQL)
	return connector.ForeignKeysOf(rows), err
}

// SYSTEM VERSIONED is a MariaDB table that keeps its history.
const tablesSQL = `
SELECT
  t.table_schema  AS schema_name,
  t.table_name    AS table_name,
  t.table_comment AS description
FROM information_schema.tables t
WHERE t.table_schema = DATABASE()
  AND t.table_type IN ('BASE TABLE', 'SYSTEM VERSIONED')
ORDER BY t.table_name
`

// column_type is the type as declared, such as decimal(10,2), which data_type
// shortens. The tables aren't joined, because the information schema can
// compare names without their case, which would mix up orders and Orders.
const columnsSQL = `
SELECT
  c.table_schema   AS schema_name,
  c.table_name     AS table_name,
  c.column_name    AS column_name,
  c.column_type    AS data_type,
  c.column_comment AS description
FROM information_schema.columns c
WHERE c.table_schema = DATABASE()
ORDER BY c.table_name, c.ordinal_position
`

// MySQL names every primary key PRIMARY, and no other key.
const primaryKeysSQL = `
SELECT
  k.table_schema    AS schema_name,
  k.table_name      AS table_name,
  k.column_name     AS column_name,
  k.constraint_name AS constraint_name,
  CAST(k.ordinal_position AS CHAR) AS key_sequence
FROM information_schema.key_column_usage k
WHERE k.constraint_name = 'PRIMARY'
  AND k.table_schema = DATABASE()
ORDER BY k.table_name, k.ordinal_position
`

// Only a foreign key's columns refer to a table, which may be in another
// database.
const foreignKeysSQL = `
SELECT
  k.constraint_name         AS fk_name,
  k.table_schema            AS fk_schema_name,
  k.table_name              AS fk_table_name,
  k.column_name             AS fk_column_name,
  k.referenced_table_schema AS pk_schema_name,
  k.referenced_table_name   AS pk_table_name,
  k.referenced_column_name  AS pk_column_name,
  CAST(k.ordinal_position AS CHAR) AS key_sequence
FROM information_schema.key_column_usage k
WHERE k.referenced_table_name IS NOT NULL
  AND k.table_schema = DATABASE()
ORDER BY k.table_name, k.constraint_name, k.ordinal_position
`
