// Package warehouse is what anfra reads from a data source's warehouse, and the
// Connector each kind of warehouse reads it through.
//
// A connector lives in a package of its own under connectors, one per
// warehouse (postgres, snowflake), and answers each method its own way: SQL
// today (sqlrun), an HTTP API tomorrow. connectors.For gives a data source's. A
// use case asks a connector for what it needs, and composes the answers, as
// ReadSnapshot does for ingest. A method a connector lacks is skipped.
package warehouse

import "context"

// Connector is one data source's warehouse. Every warehouse lists its tables
// and their columns; one that declares keys also implements PrimaryKeyLister,
// ForeignKeyLister or both.
type Connector interface {
	// Tables are the warehouse's tables and views, without their columns or
	// constraints.
	Tables(ctx context.Context) (List[Table], error)
	// Columns are every table's columns, each with its table, in the order the
	// warehouse declares them.
	Columns(ctx context.Context) (List[TableColumn], error)
}

// PrimaryKeyLister is a Connector whose warehouse declares primary keys.
type PrimaryKeyLister interface {
	// PrimaryKeys are one Key for each column of each table's primary key.
	PrimaryKeys(ctx context.Context) (List[Key], error)
}

// ForeignKeyLister is a Connector whose warehouse declares foreign keys.
type ForeignKeyLister interface {
	// ForeignKeys are one Key for each column of each table's foreign keys,
	// each with the column it refers to.
	ForeignKeys(ctx context.Context) (List[Key], error)
}

// List is what a connector's method found, and a warning for each item it
// skipped, such as a row missing a name.
type List[T any] struct {
	Items    []T
	Warnings []string
}

// TableColumn is a column, with the table it belongs to.
type TableColumn struct {
	Table  FQName
	Column Column
}

// Key is one column of a table's key, with the table it belongs to.
type Key struct {
	Table      FQName
	Constraint Constraint
}
