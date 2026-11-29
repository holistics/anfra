// Package postgres reads PostgreSQL schema metadata for the semantic catalog.
package postgres

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/holistics/anfra/internal/metadata"
)

// Row is a catalog-query row, keyed by column name.
type Row map[string]any

// Read fetches all four catalog queries through query and parses their rows.
// A query failure discards the snapshot. Malformed rows are skipped with warnings.
func Read(ctx context.Context, query func(context.Context, string) ([]Row, error)) (metadata.SchemaSnapshot, error) {
	var rows [4][]Row
	for i, sql := range []string{tablesSQL, columnsSQL, primaryKeysSQL, foreignKeysSQL} {
		var err error
		rows[i], err = query(ctx, sql)
		if err != nil {
			return metadata.SchemaSnapshot{}, err
		}
	}

	return parse(rows[0], rows[1], rows[2], rows[3]), nil
}

func parse(tables, columns, primaryKeys, foreignKeys []Row) metadata.SchemaSnapshot {
	var snapshot metadata.SchemaSnapshot
	for _, row := range tables {
		if valid(row, "table", &snapshot.Warnings, "database_name", "schema_name", "table_name") {
			snapshot.Tables = append(snapshot.Tables, metadata.Table{
				FQName: tableName(row), Kind: "table", Description: text(row, "description"),
			})
		}
	}

	for _, row := range columns {
		if valid(row, "column", &snapshot.Warnings, "database_name", "schema_name", "table_name", "column_name", "data_type") {
			snapshot.Columns = append(snapshot.Columns, metadata.Column{
				Table: tableName(row), Name: text(row, "column_name"),
				DataType: text(row, "data_type"), Description: text(row, "description"),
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
		if !ok || !valid(row, "foreign key", &snapshot.Warnings, "ref_schema_name", "ref_table_name", "ref_column_name") {
			continue
		}
		key.References = &metadata.ColumnRef{
			Table:  metadata.FQName{Catalog: key.Table.Catalog, Schema: text(row, "ref_schema_name"), Name: text(row, "ref_table_name")},
			Column: text(row, "ref_column_name"),
		}
		snapshot.Constraints = append(snapshot.Constraints, key)
	}

	return snapshot
}

func constraint(row Row, kind string, warnings *[]string) (metadata.Constraint, bool) {
	if !valid(row, kind, warnings, "database_name", "schema_name", "table_name", "column_name", "constraint_name") {
		return metadata.Constraint{}, false
	}
	position, err := strconv.Atoi(text(row, "ordinal_position"))
	if err != nil || position < 1 {
		*warnings = append(*warnings, fmt.Sprintf("Skipped constraint %q because its column position must be a positive integer.", text(row, "constraint_name")))

		return metadata.Constraint{}, false
	}
	return metadata.Constraint{
		ColumnRef: metadata.ColumnRef{Table: tableName(row), Column: text(row, "column_name")},
		Name:      text(row, "constraint_name"), Type: kind, OrdinalPosition: position,
	}, true
}

func tableName(row Row) metadata.FQName {
	return metadata.FQName{Catalog: text(row, "database_name"), Schema: text(row, "schema_name"), Name: text(row, "table_name")}
}

func text(row Row, key string) string {
	value, _ := row[key].(string)
	return value
}

func valid(row Row, kind string, warnings *[]string, fields ...string) bool {
	ok := true
	for _, field := range fields {
		if text(row, field) != "" {
			continue
		}

		parts := []string{}
		for _, key := range []string{"schema_name", "table_name", "column_name"} {
			if value := text(row, key); value != "" {
				parts = append(parts, value)
			}
		}

		*warnings = append(*warnings, fmt.Sprintf("Skipped %s row %q because %q must be a non-empty string.", kind, strings.Join(parts, "."), field))
		ok = false
	}

	return ok
}
