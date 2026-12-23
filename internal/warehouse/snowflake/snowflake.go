// Package snowflake is the warehouse.Database of a Snowflake data source.
package snowflake

import (
	"context"

	"github.com/holistics/anfra/internal/warehouse"
)

// Database fetches the tables and views of a Snowflake data source's database,
// their columns, and their declared keys. Snowflake does not enforce the keys,
// but a declared primary key still says which column identifies a row. Its key
// queries are the SHOW commands whose columns warehouse.PrimaryKeysOf
// and ForeignKeysOf read.
type Database struct{}

func (Database) FetchTables(ctx context.Context, run warehouse.RunSQL) (warehouse.List[warehouse.Table], error) {
	rows, err := run(ctx, tablesSQL)
	return warehouse.TablesOf(rows), err
}

func (Database) FetchColumns(ctx context.Context, run warehouse.RunSQL) (warehouse.List[warehouse.TableColumn], error) {
	rows, err := run(ctx, columnsSQL)
	return warehouse.ColumnsOf(rows), err
}

func (Database) FetchPrimaryKeys(ctx context.Context, run warehouse.RunSQL) (warehouse.List[warehouse.Key], error) {
	rows, err := run(ctx, primaryKeysSQL)
	return warehouse.PrimaryKeysOf(rows), err
}

func (Database) FetchForeignKeys(ctx context.Context, run warehouse.RunSQL) (warehouse.List[warehouse.Key], error) {
	rows, err := run(ctx, foreignKeysSQL)
	return warehouse.ForeignKeysOf(rows), err
}

// The information schema covers the connection's database, and only the
// objects its role can see. Each alias is quoted, because Snowflake uppercases
// an unquoted one and the rows are read by lowercase names.
const tablesSQL = `
SELECT
  TABLE_CATALOG AS "database_name",
  TABLE_SCHEMA  AS "schema_name",
  TABLE_NAME    AS "table_name",
  IFF(TABLE_TYPE IN ('VIEW', 'MATERIALIZED VIEW'), 'view', 'table') AS "kind",
  COMMENT       AS "description"
FROM INFORMATION_SCHEMA.TABLES
WHERE TABLE_SCHEMA <> 'INFORMATION_SCHEMA'
  AND TABLE_TYPE IN ('BASE TABLE', 'EXTERNAL TABLE', 'VIEW', 'MATERIALIZED VIEW')
ORDER BY TABLE_SCHEMA, TABLE_NAME
`

const columnsSQL = `
SELECT
  c.TABLE_CATALOG AS "database_name",
  c.TABLE_SCHEMA  AS "schema_name",
  c.TABLE_NAME    AS "table_name",
  c.COLUMN_NAME   AS "column_name",
  c.DATA_TYPE     AS "data_type",
  c.COMMENT       AS "description"
FROM INFORMATION_SCHEMA.COLUMNS c
JOIN INFORMATION_SCHEMA.TABLES t
  ON t.TABLE_CATALOG = c.TABLE_CATALOG AND t.TABLE_SCHEMA = c.TABLE_SCHEMA AND t.TABLE_NAME = c.TABLE_NAME
WHERE c.TABLE_SCHEMA <> 'INFORMATION_SCHEMA'
  AND t.TABLE_TYPE IN ('BASE TABLE', 'EXTERNAL TABLE', 'VIEW', 'MATERIALIZED VIEW')
ORDER BY c.TABLE_SCHEMA, c.TABLE_NAME, c.ORDINAL_POSITION
`

// The information schema has no key columns (KEY_COLUMN_USAGE), so the keys
// come from SHOW, which names its own columns: database_name, schema_name,
// table_name, column_name, key_sequence and constraint_name for a primary key,
// and the same with pk_ and fk_ prefixes, fk_name and key_sequence for a
// foreign key. IN DATABASE with no name is the connection's database.
const primaryKeysSQL = `SHOW PRIMARY KEYS IN DATABASE`

const foreignKeysSQL = `SHOW IMPORTED KEYS IN DATABASE`
