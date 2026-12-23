package warehouse

import (
	"context"
	"fmt"
)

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

// Table is a table or a view with its columns and constraints, which name it
// only by being in it.
type Table struct {
	FQName FQName `json:"fqname"`
	// Kind is "table", or "view" for a view or a materialized view.
	Kind        string `json:"kind"`
	Description string `json:"description,omitempty"`
	// Columns are in the order the warehouse declares them.
	Columns     []Column     `json:"columns"`
	Constraints []Constraint `json:"constraints"`
}

type Column struct {
	Name        string `json:"name"`
	DataType    string `json:"dataType"`
	Description string `json:"description,omitempty"`
}

type ColumnRef struct {
	Table  FQName `json:"table"`
	Column string `json:"column"`
}

// Constraint describes one ordered column of its table's key and, for a
// foreign key, the column it refers to.
type Constraint struct {
	Column          string     `json:"column"`
	Name            string     `json:"name"`
	Type            string     `json:"type"`
	OrdinalPosition int        `json:"ordinalPosition"`
	References      *ColumnRef `json:"references,omitempty"`
}

// SchemaSnapshot is one data source's schema as ingest read it. Warnings name
// the rows a reader skipped.
type SchemaSnapshot struct {
	Tables   []Table  `json:"tables"`
	Warnings []string `json:"warnings,omitempty"`
}

// ReadSnapshot reads c's SchemaSnapshot: its tables, each with the columns and
// key columns that name it, and its keys only where c lists them. Any method
// failing fails the snapshot. An item whose table c's tables don't include is
// skipped with a warning.
func ReadSnapshot(ctx context.Context, c Connector) (SchemaSnapshot, error) {
	tables, err := c.Tables(ctx)
	if err != nil {
		return SchemaSnapshot{}, err
	}
	columns, err := c.Columns(ctx)
	if err != nil {
		return SchemaSnapshot{}, err
	}
	var primaryKeys, foreignKeys List[Key]
	if lister, ok := c.(PrimaryKeyLister); ok {
		if primaryKeys, err = lister.PrimaryKeys(ctx); err != nil {
			return SchemaSnapshot{}, err
		}
	}
	if lister, ok := c.(ForeignKeyLister); ok {
		if foreignKeys, err = lister.ForeignKeys(ctx); err != nil {
			return SchemaSnapshot{}, err
		}
	}

	snapshot := SchemaSnapshot{Tables: tables.Items}
	for _, list := range [][]string{tables.Warnings, columns.Warnings, primaryKeys.Warnings, foreignKeys.Warnings} {
		snapshot.Warnings = append(snapshot.Warnings, list...)
	}

	// Another method's item may name a table that Tables didn't return: it may
	// have been created after Tables ran.
	byName := make(map[FQName]*Table, len(snapshot.Tables))
	for i := range snapshot.Tables {
		byName[snapshot.Tables[i].FQName] = &snapshot.Tables[i]
	}
	tableOf := func(name FQName, label, column string) *Table {
		table := byName[name]
		if table == nil {
			snapshot.Warnings = append(snapshot.Warnings, fmt.Sprintf(
				"Skipped %s %q because its table was not among the tables read. If the table was created during ingest, run ingest again.",
				label, name.Schema+"."+name.Name+"."+column))
		}
		return table
	}

	for _, column := range columns.Items {
		if table := tableOf(column.Table, "column", column.Column.Name); table != nil {
			table.Columns = append(table.Columns, column.Column)
		}
	}
	for _, key := range append(primaryKeys.Items, foreignKeys.Items...) {
		if table := tableOf(key.Table, key.Constraint.Type, key.Constraint.Column); table != nil {
			table.Constraints = append(table.Constraints, key.Constraint)
		}
	}

	return snapshot, nil
}
