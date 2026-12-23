// Package warehouse is what anfra fetches from a data source's warehouse: its
// schema (schema.go), and the Database each kind of warehouse fetches it
// through.
//
// Each kind of database implements Database in a package of its own (postgres,
// snowflake), fetching each part its own way; databases.For gives a data
// source's. A use case fetches the parts it needs, and combines them, as
// FetchSchema does for ingest.
package warehouse

import "context"

// Database fetches each part of a data source's schema in the way its kind of
// database needs, with run, which runs SQL on the data source: one statement,
// several, or none. A database without a part, such as ClickHouse's foreign
// keys, fetches nothing for it.
type Database interface {
	// FetchTables fetches the warehouse's tables and views, without their
	// columns or constraints.
	FetchTables(ctx context.Context, run RunSQL) (List[Table], error)
	// FetchColumns fetches every table's columns, each with its table, in the
	// order the warehouse declares them.
	FetchColumns(ctx context.Context, run RunSQL) (List[TableColumn], error)
	// FetchPrimaryKeys fetches one Key for each column of each table's primary
	// key.
	FetchPrimaryKeys(ctx context.Context, run RunSQL) (List[Key], error)
	// FetchForeignKeys fetches one Key for each column of each table's foreign
	// keys, each with the column it refers to.
	FetchForeignKeys(ctx context.Context, run RunSQL) (List[Key], error)
}

// RunSQL runs one statement, as written, on a data source, and answers its
// rows: sqlrun.Canal's, through canal-query.
type RunSQL func(ctx context.Context, sql string) ([]Row, error)

// List is what one of a Database's methods fetched, and a warning for each
// item it skipped, such as a row missing a name.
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
