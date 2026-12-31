// Package connector is how anfra fetches a data source's schema (schema.go): a
// Connector for each dbtype.
//
// Each dbtype has its Connector in a package of its own, fetching each part its
// own way; connectors.For gives a data source's. A use case fetches the parts it
// needs, and combines them, as FetchSchema does for ingest.
//
// A Connector is anfra's, not canal-query's: it says which SQL fetches each
// part, and runs it with RunSQL, through canal-query's connector for the data
// source.
package connector

import "context"

// Connector fetches each part of a data source's schema in the way its dbtype
// needs, with run, which runs SQL on the data source: one statement, several,
// or none. A connector whose dbtype has no such part, such as ClickHouse's
// foreign keys, fetches nothing for it.
type Connector interface {
	// FetchTables fetches the data source's tables and views, without their
	// columns or constraints.
	FetchTables(ctx context.Context, run RunSQL) (List[Table], error)
	// FetchColumns fetches every table's columns, each with its table, in the
	// order the data source declares them.
	FetchColumns(ctx context.Context, run RunSQL) (List[TableColumn], error)
	// FetchPrimaryKeys fetches one Key for each column of each table's primary
	// key.
	FetchPrimaryKeys(ctx context.Context, run RunSQL) (List[Key], error)
	// FetchForeignKeys fetches one Key for each column of each table's foreign
	// keys, each with the column it refers to.
	FetchForeignKeys(ctx context.Context, run RunSQL) (List[Key], error)
}

// RunSQL runs one statement, as written, on a data source, and answers its
// rows: sqlrun.RunSQLOn's, through canal-query.
type RunSQL func(ctx context.Context, sql string) ([]Row, error)

// ReadSettings reads a data source's settings, for a dbtype whose Connector
// depends on them.
type ReadSettings func(ctx context.Context) (map[string]any, error)

// List is what one of a Connector's methods fetched, and a warning for each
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
