// Package postgres is the connector.Connector of a PostgreSQL data source.
package postgres

import (
	"context"

	"github.com/holistics/anfra/internal/connector"
)

// Connector fetches a PostgreSQL data source's tables, not its views, with their
// columns and keys, by SQL on its system catalog. The queries keep the
// warehouse's own data types, pair the columns of a composite foreign key by
// position, and alias their columns to the names connector.TablesOf and
// its siblings read.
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

const tablesSQL = `
SELECT
  current_database()                 AS database_name,
  n.nspname                          AS schema_name,
  c.relname                          AS table_name,
  'table'                            AS kind,
  obj_description(c.oid, 'pg_class') AS description
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p')
  AND n.nspname NOT IN ('pg_catalog', 'information_schema')
ORDER BY n.nspname, c.relname
`

const columnsSQL = `
SELECT
  current_database()                   AS database_name,
  n.nspname                            AS schema_name,
  c.relname                            AS table_name,
  a.attname                            AS column_name,
  format_type(a.atttypid, a.atttypmod) AS data_type,
  col_description(c.oid, a.attnum)     AS description
FROM pg_catalog.pg_attribute a
JOIN pg_catalog.pg_class c ON c.oid = a.attrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE a.attnum > 0
  AND NOT a.attisdropped
  AND c.relkind IN ('r', 'p')
  AND n.nspname NOT IN ('pg_catalog', 'information_schema')
ORDER BY n.nspname, c.relname, a.attnum
`

const primaryKeysSQL = `
SELECT
  current_database() AS database_name,
  n.nspname          AS schema_name,
  c.relname          AS table_name,
  a.attname          AS column_name,
  con.conname        AS constraint_name,
  key.ord::text      AS key_sequence
FROM pg_catalog.pg_constraint con
CROSS JOIN LATERAL unnest(con.conkey) WITH ORDINALITY AS key(attnum, ord)
JOIN pg_catalog.pg_class c ON c.oid = con.conrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
JOIN pg_catalog.pg_attribute a ON a.attrelid = con.conrelid AND a.attnum = key.attnum
WHERE con.contype = 'p'
  AND n.nspname NOT IN ('pg_catalog', 'information_schema')
ORDER BY n.nspname, c.relname, con.conname, key.ord
`

const foreignKeysSQL = `
SELECT
  con.conname        AS fk_name,
  current_database() AS fk_database_name,
  sn.nspname         AS fk_schema_name,
  sc.relname         AS fk_table_name,
  sa.attname         AS fk_column_name,
  current_database() AS pk_database_name,
  tn.nspname         AS pk_schema_name,
  tc.relname         AS pk_table_name,
  ta.attname         AS pk_column_name,
  pair.ord::text     AS key_sequence
FROM pg_catalog.pg_constraint con
CROSS JOIN LATERAL unnest(con.conkey, con.confkey) WITH ORDINALITY AS pair(attnum, ref_attnum, ord)
JOIN pg_catalog.pg_class sc     ON sc.oid = con.conrelid
JOIN pg_catalog.pg_namespace sn ON sn.oid = sc.relnamespace
JOIN pg_catalog.pg_class tc     ON tc.oid = con.confrelid
JOIN pg_catalog.pg_namespace tn ON tn.oid = tc.relnamespace
JOIN pg_catalog.pg_attribute sa ON sa.attrelid = con.conrelid  AND sa.attnum = pair.attnum
JOIN pg_catalog.pg_attribute ta ON ta.attrelid = con.confrelid AND ta.attnum = pair.ref_attnum
WHERE con.contype = 'f'
  AND sn.nspname NOT IN ('pg_catalog', 'information_schema')
  AND tn.nspname NOT IN ('pg_catalog', 'information_schema')
ORDER BY sn.nspname, sc.relname, con.conname, pair.ord
`
