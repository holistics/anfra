// Package postgres reads PostgreSQL schema metadata for the semantic catalog.
package postgres

import (
	"context"
	"fmt"

	"github.com/holistics/anfra/internal/metadata"
)

// Read fetches all four catalog queries through query and parses their rows.
// A query failure discards the snapshot. Malformed rows are skipped with warnings.
func Read(ctx context.Context, query func(context.Context, string) ([]metadata.Row, error)) (metadata.SchemaSnapshot, error) {
	var rows [4][]metadata.Row
	for i, sql := range []string{tablesSQL, columnsSQL, primaryKeysSQL, foreignKeysSQL} {
		var err error
		rows[i], err = query(ctx, sql)
		if err != nil {
			return metadata.SchemaSnapshot{}, err
		}
	}

	return parse(rows[0], rows[1], rows[2], rows[3]), nil
}

func parse(tables, columns, primaryKeys, foreignKeys []metadata.Row) metadata.SchemaSnapshot {
	var snapshot metadata.SchemaSnapshot
	for _, row := range tables {
		if row.Complete("table", &snapshot.Warnings, "database_name", "schema_name", "table_name") {
			snapshot.Tables = append(snapshot.Tables, metadata.Table{
				FQName: tableName(row), Kind: "table", Description: row.Text("description"),
			})
		}
	}

	for _, row := range columns {
		if row.Complete("column", &snapshot.Warnings, "database_name", "schema_name", "table_name", "column_name", "data_type") {
			snapshot.Columns = append(snapshot.Columns, metadata.Column{
				Table: tableName(row), Name: row.Text("column_name"),
				DataType: row.Text("data_type"), Description: row.Text("description"),
			})
		}
	}

	for _, row := range primaryKeys {
		if key, ok := constraint(row, "PRIMARY KEY", &snapshot.Warnings); ok {
			snapshot.Constraints = append(snapshot.Constraints, key)
		}
	}
	for _, row := range foreignKeys {
		key, ok := constraint(row, "FOREIGN KEY", &snapshot.Warnings)
		if !ok || !row.Complete("foreign key", &snapshot.Warnings, "ref_schema_name", "ref_table_name", "ref_column_name") {
			continue
		}
		key.References = &metadata.ColumnRef{
			Table:  metadata.FQName{Catalog: key.Table.Catalog, Schema: row.Text("ref_schema_name"), Name: row.Text("ref_table_name")},
			Column: row.Text("ref_column_name"),
		}
		snapshot.Constraints = append(snapshot.Constraints, key)
	}

	return snapshot
}

func constraint(row metadata.Row, kind string, warnings *[]string) (metadata.Constraint, bool) {
	if !row.Complete(kind, warnings, "database_name", "schema_name", "table_name", "column_name", "constraint_name") {
		return metadata.Constraint{}, false
	}
	position, ok := row.Position("ordinal_position")
	if !ok {
		*warnings = append(*warnings, fmt.Sprintf("Skipped constraint %q because its column position must be a positive integer.", row.Text("constraint_name")))

		return metadata.Constraint{}, false
	}
	return metadata.Constraint{
		ColumnRef: metadata.ColumnRef{Table: tableName(row), Column: row.Text("column_name")},
		Name:      row.Text("constraint_name"), Type: kind, OrdinalPosition: position,
	}, true
}

func tableName(row metadata.Row) metadata.FQName {
	return metadata.FQName{Catalog: row.Text("database_name"), Schema: row.Text("schema_name"), Name: row.Text("table_name")}
}
