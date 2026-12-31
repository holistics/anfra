// Package bigquery is the connector.Connector of a BigQuery data source.
package bigquery

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/holistics/anfra/internal/connector"
)

// The settings of a BigQuery data source that say which datasets New's
// Connector fetches. canal-query ignores them.
const (
	datasetsSetting = "datasets"
	regionSetting   = "region"
)

// defaultRegion is the region BigQuery itself uses when none is given.
const defaultRegion = "us"

// Connector fetches the tables and views of a BigQuery data source's project,
// their columns, and their declared keys, by SQL on its information schema.
// BigQuery does not enforce the keys, but a declared primary key still says
// which column identifies a row. A dataset is the schema of its tables, and its
// project is their catalog.
//
// BigQuery has no information schema of a whole project, only a region's, which
// takes permissions on the project, and a dataset's, which takes them on the
// dataset alone. So the Connector fetches either the datasets listed in the
// data source's settings, or everything in one region. New makes one.
type Connector struct {
	datasets []string
	region   string
}

// New is the Connector of a data source with these settings: `datasets`, the
// names of the datasets to fetch, or without it `region`, whose every dataset
// is fetched.
func New(settings map[string]any) (Connector, error) {
	if value, ok := settings[datasetsSetting]; ok {
		datasets, err := datasetNames(value)
		return Connector{datasets: datasets}, err
	}
	value, ok := settings[regionSetting]
	if !ok {
		return Connector{region: defaultRegion}, nil
	}
	region, _ := value.(string)
	region = strings.ToLower(region)
	if !regionName.MatchString(region) {
		return Connector{}, fmt.Errorf("settings.%s must be a BigQuery region, such as us, eu, or asia-southeast1, not %#v", regionSetting, value)
	}
	return Connector{region: region}, nil
}

// Names go into the SQL as they are, so they hold nothing that could end the
// backticks around them.
var (
	regionName  = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	datasetName = regexp.MustCompile(`^\w+$`)
)

func datasetNames(value any) ([]string, error) {
	items, _ := value.([]any)
	if len(items) == 0 {
		return nil, fmt.Errorf("settings.%s must be a list of dataset names, such as [sales, marketing]. Leave it out to read every dataset in the region", datasetsSetting)
	}
	names := make([]string, len(items))
	for i, item := range items {
		name, _ := item.(string)
		if !datasetName.MatchString(name) {
			return nil, fmt.Errorf("settings.%s has %#v, which isn't a dataset name. Write only the dataset's name, such as sales, without its project: anfra reads the datasets of the connection's own project", datasetsSetting, item)
		}
		names[i] = name
	}
	return names, nil
}

func (c Connector) FetchTables(ctx context.Context, run connector.RunSQL) (connector.List[connector.Table], error) {
	rows, err := c.fetch(ctx, run, tablesSQL)
	tables := connector.TablesOf(rows)
	if err == nil && len(rows) == 0 && c.datasets == nil {
		// BigQuery doesn't say that a region is the wrong one: it has no tables.
		tables.Warnings = append(tables.Warnings, fmt.Sprintf(
			"BigQuery has no tables in the region %q. If the project's datasets are in another region, set settings.%s of the data source to it.", c.region, regionSetting))
	}
	return tables, err
}

func (c Connector) FetchColumns(ctx context.Context, run connector.RunSQL) (connector.List[connector.TableColumn], error) {
	rows, err := c.fetch(ctx, run, columnsSQL)
	return connector.ColumnsOf(rows), err
}

func (c Connector) FetchPrimaryKeys(ctx context.Context, run connector.RunSQL) (connector.List[connector.Key], error) {
	rows, err := c.fetch(ctx, run, primaryKeysSQL)
	return connector.PrimaryKeysOf(rows), err
}

func (c Connector) FetchForeignKeys(ctx context.Context, run connector.RunSQL) (connector.List[connector.Key], error) {
	rows, err := c.fetch(ctx, run, foreignKeysSQL)
	return connector.ForeignKeysOf(rows), err
}

// fetch is the rows of sql on the region's information schema, or on each
// dataset's in turn: datasets can be in different regions, which one statement
// can't read together.
func (c Connector) fetch(ctx context.Context, run connector.RunSQL, sql string) ([]connector.Row, error) {
	if c.datasets == nil {
		rows, err := run(ctx, inInformationSchemaOf("region-"+c.region, sql))
		if err != nil {
			return nil, fmt.Errorf("read every dataset in the region %q (to read only some, list them in settings.%s of the data source): %w", c.region, datasetsSetting, err)
		}
		return rows, nil
	}

	var all []connector.Row
	for _, dataset := range c.datasets {
		rows, err := run(ctx, inInformationSchemaOf(dataset, sql))
		if err != nil {
			return nil, fmt.Errorf("read the dataset %q: %w", dataset, err)
		}
		all = append(all, rows...)
	}
	return all, nil
}

// inInformationSchemaOf is sql, one of the statements below, with the
// information schema it reads: a dataset's, or a region's, named region-<region>.
func inInformationSchemaOf(qualifier, sql string) string {
	return strings.ReplaceAll(sql, "INFORMATION_SCHEMA.", "`"+qualifier+"`.INFORMATION_SCHEMA.")
}

// BigQuery bills at least 10 MB for each view a statement reads, so the
// statements read no view they can do without.

// An option's value is written as SQL, so a description is a string literal in
// double quotes, which reads as JSON.
const tablesSQL = `
SELECT
  t.table_catalog AS database_name,
  t.table_schema  AS schema_name,
  t.table_name    AS table_name,
  CASE WHEN t.table_type IN ('VIEW', 'MATERIALIZED VIEW') THEN 'view' ELSE 'table' END AS kind,
  JSON_VALUE(SAFE.PARSE_JSON(o.option_value)) AS description
FROM INFORMATION_SCHEMA.TABLES t
LEFT JOIN INFORMATION_SCHEMA.TABLE_OPTIONS o
  ON o.table_schema = t.table_schema AND o.table_name = t.table_name AND o.option_name = 'description'
ORDER BY t.table_schema, t.table_name
`

// Only COLUMN_FIELD_PATHS has descriptions, with a row for each nested field
// too. A hidden column, such as _PARTITIONTIME, is not one the table declares.
const columnsSQL = `
SELECT
  c.table_catalog AS database_name,
  c.table_schema  AS schema_name,
  c.table_name    AS table_name,
  c.column_name   AS column_name,
  c.data_type     AS data_type,
  f.description   AS description
FROM INFORMATION_SCHEMA.COLUMNS c
LEFT JOIN INFORMATION_SCHEMA.COLUMN_FIELD_PATHS f
  ON f.table_schema = c.table_schema AND f.table_name = c.table_name AND f.field_path = c.column_name
WHERE c.is_hidden = 'NO'
ORDER BY c.table_schema, c.table_name, c.ordinal_position
`

// A key is a primary or a foreign one, and only a foreign key's columns have a
// position_in_unique_constraint.
const primaryKeysSQL = `
SELECT
  k.table_catalog   AS database_name,
  k.table_schema    AS schema_name,
  k.table_name      AS table_name,
  k.column_name     AS column_name,
  k.constraint_name AS constraint_name,
  CAST(k.ordinal_position AS STRING) AS key_sequence
FROM INFORMATION_SCHEMA.KEY_COLUMN_USAGE k
WHERE k.position_in_unique_constraint IS NULL
ORDER BY k.table_schema, k.table_name, k.ordinal_position
`

// CONSTRAINT_COLUMN_USAGE says which columns a foreign key refers to, but not in
// which order. The primary key they make up does, and
// position_in_unique_constraint is the position in it. A dataset's information
// schema holds only its own primary keys, so a foreign key that refers to
// another dataset is left out when the datasets are listed.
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
FROM INFORMATION_SCHEMA.KEY_COLUMN_USAGE fk
JOIN INFORMATION_SCHEMA.CONSTRAINT_COLUMN_USAGE r
  ON r.constraint_schema = fk.constraint_schema AND r.constraint_name = fk.constraint_name
JOIN INFORMATION_SCHEMA.KEY_COLUMN_USAGE pk
  ON  pk.table_catalog = r.table_catalog AND pk.table_schema = r.table_schema
  AND pk.table_name    = r.table_name    AND pk.column_name  = r.column_name
  AND pk.position_in_unique_constraint IS NULL
  AND pk.ordinal_position = fk.position_in_unique_constraint
ORDER BY fk.table_schema, fk.table_name, fk.constraint_name, fk.ordinal_position
`
