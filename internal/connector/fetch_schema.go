package connector

import (
	"context"
	"fmt"
	"strings"
)

// FetchSchema fetches a SchemaSnapshot through connector with run: its tables,
// each with the columns and key columns that name it. Any part failing fails
// the snapshot. An item whose table the connector's tables don't include is
// skipped with a warning.
func FetchSchema(ctx context.Context, c Connector, run RunSQL) (SchemaSnapshot, error) {
	tables, err := c.FetchTables(ctx, run)
	if err != nil {
		return SchemaSnapshot{}, err
	}
	columns, err := c.FetchColumns(ctx, run)
	if err != nil {
		return SchemaSnapshot{}, err
	}
	primaryKeys, err := c.FetchPrimaryKeys(ctx, run)
	if err != nil {
		return SchemaSnapshot{}, err
	}
	foreignKeys, err := c.FetchForeignKeys(ctx, run)
	if err != nil {
		return SchemaSnapshot{}, err
	}

	snapshot := SchemaSnapshot{Tables: tables.Items}
	for _, list := range [][]string{tables.Warnings, columns.Warnings, primaryKeys.Warnings, foreignKeys.Warnings} {
		snapshot.Warnings = append(snapshot.Warnings, list...)
	}

	// Another method's item may name a table that FetchTables didn't return:
	// it may have been created after FetchTables ran.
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
		if table := tableOf(key.Table, strings.ToLower(key.Constraint.Type), key.Constraint.Column); table != nil {
			table.Constraints = append(table.Constraints, key.Constraint)
		}
	}

	return snapshot, nil
}
