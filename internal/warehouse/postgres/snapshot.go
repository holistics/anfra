// Package postgres reads the SchemaSnapshot of a PostgreSQL data source.
package postgres

import (
	"context"
	"fmt"

	"github.com/holistics/anfra/internal/warehouse"
)

// Read runs the four schema queries through query and parses their rows into a
// snapshot. A query failure discards the snapshot. Malformed rows are skipped
// with warnings.
func Read(ctx context.Context, query func(context.Context, string) ([]warehouse.Row, error)) (warehouse.SchemaSnapshot, error) {
	var rows [4][]warehouse.Row
	for i, sql := range []string{tablesSQL, columnsSQL, primaryKeysSQL, foreignKeysSQL} {
		var err error
		rows[i], err = query(ctx, sql)
		if err != nil {
			return warehouse.SchemaSnapshot{}, err
		}
	}

	return parse(rows[0], rows[1], rows[2], rows[3]), nil
}

func parse(tables, columns, primaryKeys, foreignKeys []warehouse.Row) warehouse.SchemaSnapshot {
	var snapshot warehouse.SchemaSnapshot
	for _, row := range tables {
		if row.Complete("table", &snapshot.Warnings, "database_name", "schema_name", "table_name") {
			snapshot.Tables = append(snapshot.Tables, warehouse.Table{
				FQName: fqname(row), Kind: "table", Description: row.Text("description"),
			})
		}
	}

	for _, row := range columns {
		if row.Complete("column", &snapshot.Warnings, "database_name", "schema_name", "table_name", "column_name", "data_type") {
			snapshot.Columns = append(snapshot.Columns, warehouse.Column{
				Table: fqname(row), Name: row.Text("column_name"),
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
		key.References = &warehouse.ColumnRef{
			Table:  warehouse.FQName{Catalog: key.Table.Catalog, Schema: row.Text("ref_schema_name"), Name: row.Text("ref_table_name")},
			Column: row.Text("ref_column_name"),
		}
		snapshot.Constraints = append(snapshot.Constraints, key)
	}

	return snapshot
}

func constraint(row warehouse.Row, keyType string, warnings *[]string) (warehouse.Constraint, bool) {
	if !row.Complete(keyType, warnings, "database_name", "schema_name", "table_name", "column_name", "constraint_name") {
		return warehouse.Constraint{}, false
	}
	position, ok := row.Position("ordinal_position")
	if !ok {
		*warnings = append(*warnings, fmt.Sprintf("Skipped constraint %q because its column position must be a positive integer.", row.Text("constraint_name")))

		return warehouse.Constraint{}, false
	}
	return warehouse.Constraint{
		ColumnRef: warehouse.ColumnRef{Table: fqname(row), Column: row.Text("column_name")},
		Name:      row.Text("constraint_name"), Type: keyType, OrdinalPosition: position,
	}, true
}

func fqname(row warehouse.Row) warehouse.FQName {
	return warehouse.FQName{Catalog: row.Text("database_name"), Schema: row.Text("schema_name"), Name: row.Text("table_name")}
}
