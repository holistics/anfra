// Package databricks is the connector.Connector of a Databricks data source.
package databricks

import (
	"context"

	"github.com/holistics/anfra/internal/connector"
)

// Connector fetches the tables and views of a Databricks data source's catalog,
// their columns, and their declared keys, by SQL on the catalog's information
// schema. Databricks does not enforce the keys, but a declared primary key still
// says which column identifies a row. Only a Unity Catalog catalog has an
// information schema, so a hive_metastore data source fails.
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

// tableTypes are the table types to read. Listing them leaves out one that
// isn't queried as a table, such as a metric view.
const tableTypes = `('MANAGED', 'EXTERNAL', 'FOREIGN', 'STREAMING_TABLE', 'MANAGED_SHALLOW_CLONE', 'EXTERNAL_SHALLOW_CLONE', 'VIEW', 'MATERIALIZED_VIEW')`

// information_schema is the one of the connection's catalog, and holds only the
// objects its token can see.
const tablesSQL = `
SELECT
  t.table_catalog AS database_name,
  t.table_schema  AS schema_name,
  t.table_name    AS table_name,
  CASE WHEN t.table_type IN ('VIEW', 'MATERIALIZED_VIEW') THEN 'view' ELSE 'table' END AS kind,
  t.comment       AS description
FROM information_schema.tables t
WHERE t.table_schema <> 'information_schema'
  AND t.table_type IN ` + tableTypes + `
ORDER BY t.table_schema, t.table_name
`

// full_data_type is the type as declared, such as decimal(10,2), which
// data_type simplifies.
const columnsSQL = `
SELECT
  c.table_catalog  AS database_name,
  c.table_schema   AS schema_name,
  c.table_name     AS table_name,
  c.column_name    AS column_name,
  c.full_data_type AS data_type,
  c.comment        AS description
FROM information_schema.columns c
JOIN information_schema.tables t
  ON t.table_catalog = c.table_catalog AND t.table_schema = c.table_schema AND t.table_name = c.table_name
WHERE c.table_schema <> 'information_schema'
  AND t.table_type IN ` + tableTypes + `
ORDER BY c.table_schema, c.table_name, c.ordinal_position
`

const primaryKeysSQL = `
SELECT
  k.table_catalog   AS database_name,
  k.table_schema    AS schema_name,
  k.table_name      AS table_name,
  k.column_name     AS column_name,
  k.constraint_name AS constraint_name,
  CAST(k.ordinal_position AS STRING) AS key_sequence
FROM information_schema.table_constraints tc
JOIN information_schema.key_column_usage k
  ON  k.constraint_catalog = tc.constraint_catalog
  AND k.constraint_schema  = tc.constraint_schema
  AND k.constraint_name    = tc.constraint_name
WHERE tc.constraint_type = 'PRIMARY KEY'
ORDER BY k.table_schema, k.table_name, k.constraint_name, k.ordinal_position
`

// position_in_unique_constraint pairs the columns of a composite foreign key
// with those it refers to. A key that refers to another catalog is left out,
// because this information schema does not hold the other catalog's keys.
const foreignKeysSQL = `
SELECT
  fk.constraint_name AS fk_name,
  fk.table_catalog   AS fk_database_name,
  fk.table_schema    AS fk_schema_name,
  fk.table_name      AS fk_table_name,
  fk.column_name     AS fk_column_name,
  pk.table_catalog   AS pk_database_name,
  pk.table_schema    AS pk_schema_name,
  pk.table_name      AS pk_table_name,
  pk.column_name     AS pk_column_name,
  CAST(fk.ordinal_position AS STRING) AS key_sequence
FROM information_schema.referential_constraints rc
JOIN information_schema.key_column_usage fk
  ON  fk.constraint_catalog = rc.constraint_catalog
  AND fk.constraint_schema  = rc.constraint_schema
  AND fk.constraint_name    = rc.constraint_name
JOIN information_schema.key_column_usage pk
  ON  pk.constraint_catalog = rc.unique_constraint_catalog
  AND pk.constraint_schema  = rc.unique_constraint_schema
  AND pk.constraint_name    = rc.unique_constraint_name
  AND pk.ordinal_position   = fk.position_in_unique_constraint
ORDER BY fk.table_schema, fk.table_name, fk.constraint_name, fk.ordinal_position
`
