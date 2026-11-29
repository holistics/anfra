// Package warehouse holds a data source's SchemaSnapshot: the tables, views,
// columns and constraints that ingest reads from its warehouse.
package warehouse

// FQName identifies a table in its source by the levels of information_schema,
// using the identifiers as stored. Schema is the namespace that directly holds
// the table: a schema in Postgres, Snowflake and Databricks, a dataset in
// BigQuery, a database in MySQL and ClickHouse. Catalog is the level above it:
// a database in Postgres and Snowflake, a catalog in Databricks, a project in
// BigQuery. Catalog is empty where the source has no such level, as in MySQL
// and ClickHouse, rather than a placeholder such as MySQL's "def".
type FQName struct {
	Catalog string `json:"catalog,omitempty"`
	Schema  string `json:"schema"`
	Name    string `json:"name"`
}

type Table struct {
	FQName FQName `json:"fqname"`
	// Kind is "table", or "view" for a view or a materialized view.
	Kind        string `json:"kind"`
	Description string `json:"description,omitempty"`
}

type Column struct {
	Table       FQName `json:"table"`
	Name        string `json:"name"`
	DataType    string `json:"dataType"`
	Description string `json:"description,omitempty"`
}

type ColumnRef struct {
	Table  FQName `json:"table"`
	Column string `json:"column"`
}

// Constraint describes one ordered column of a key and, for a foreign key, its target.
type Constraint struct {
	ColumnRef
	Name            string     `json:"name"`
	Type            string     `json:"type"`
	OrdinalPosition int        `json:"ordinalPosition"`
	References      *ColumnRef `json:"references,omitempty"`
}

// SchemaSnapshot is one data source's schema as ingest read it. Warnings name
// the rows a reader skipped.
type SchemaSnapshot struct {
	Tables      []Table      `json:"tables"`
	Columns     []Column     `json:"columns"`
	Constraints []Constraint `json:"constraints"`
	Warnings    []string     `json:"warnings,omitempty"`
}
