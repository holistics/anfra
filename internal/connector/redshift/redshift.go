// Package redshift is the connector.Connector of a Redshift data source.
package redshift

import (
	"context"

	"github.com/holistics/anfra/internal/connector"
)

// Connector fetches the tables of the database a Redshift data source connects
// to, not its views, with their columns and declared keys, by SQL on its system
// catalog. Redshift does not enforce the keys, but a declared primary key still
// says which column identifies a row. The system catalog holds no external
// tables, such as Redshift Spectrum's, and no other database's, so those are
// left out.
//
// The system catalog is that of PostgreSQL 8, but Postgres' own queries don't
// all run on it: Redshift has no LATERAL to number a key's columns with.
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

// Redshift reserves the names of schemas that start with pg_ for itself. Among
// them are pg_internal, and pg_mv, which holds the tables behind materialized
// views. A materialized view itself is a view to the system catalog.
const tablesSQL = `
SELECT
  current_database()                 AS database_name,
  n.nspname                          AS schema_name,
  c.relname                          AS table_name,
  obj_description(c.oid, 'pg_class') AS description
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind = 'r'
  AND n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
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
  AND c.relkind = 'r'
  AND n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
ORDER BY n.nspname, c.relname, a.attnum
`

// A key's columns are an array, in the key's order. It has 32 at most, the
// limit of PostgreSQL's keys.
const primaryKeysSQL = `
SELECT
  current_database() AS database_name,
  n.nspname          AS schema_name,
  c.relname          AS table_name,
  a.attname          AS column_name,
  con.conname        AS constraint_name,
  key.ord::varchar   AS key_sequence
FROM pg_catalog.pg_constraint con
JOIN (SELECT generate_series(1, 32) AS ord) key ON con.conkey[key.ord] IS NOT NULL
JOIN pg_catalog.pg_class c ON c.oid = con.conrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
JOIN pg_catalog.pg_attribute a ON a.attrelid = con.conrelid AND a.attnum = con.conkey[key.ord]
WHERE con.contype = 'p'
  AND n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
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
  key.ord::varchar   AS key_sequence
FROM pg_catalog.pg_constraint con
JOIN (SELECT generate_series(1, 32) AS ord) key ON con.conkey[key.ord] IS NOT NULL
JOIN pg_catalog.pg_class sc     ON sc.oid = con.conrelid
JOIN pg_catalog.pg_namespace sn ON sn.oid = sc.relnamespace
JOIN pg_catalog.pg_class tc     ON tc.oid = con.confrelid
JOIN pg_catalog.pg_namespace tn ON tn.oid = tc.relnamespace
JOIN pg_catalog.pg_attribute sa ON sa.attrelid = con.conrelid  AND sa.attnum = con.conkey[key.ord]
JOIN pg_catalog.pg_attribute ta ON ta.attrelid = con.confrelid AND ta.attnum = con.confkey[key.ord]
WHERE con.contype = 'f'
  AND sn.nspname !~ '^pg_' AND sn.nspname <> 'information_schema'
ORDER BY sn.nspname, sc.relname, con.conname, key.ord
`
