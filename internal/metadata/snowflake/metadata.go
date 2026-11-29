// Package snowflake reads Snowflake schema metadata for the semantic catalog:
// the tables and views of the connection's database, their columns, and their
// declared keys. Snowflake does not enforce the keys, but a declared primary
// key still says which column identifies a row.
package snowflake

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
			kind := "table"
			if row.Text("kind") == "view" {
				kind = "view"
			}
			snapshot.Tables = append(snapshot.Tables, metadata.Table{
				FQName: tableName(row, ""), Kind: kind, Description: row.Text("description"),
			})
		}
	}

	for _, row := range columns {
		if row.Complete("column", &snapshot.Warnings, "database_name", "schema_name", "table_name", "column_name", "data_type") {
			snapshot.Columns = append(snapshot.Columns, metadata.Column{
				Table: tableName(row, ""), Name: row.Text("column_name"),
				DataType: row.Text("data_type"), Description: row.Text("description"),
			})
		}
	}

	for _, row := range primaryKeys {
		if key, ok := constraint(row, "", "constraint_name", "PRIMARY KEY", &snapshot.Warnings); ok {
			snapshot.Constraints = append(snapshot.Constraints, key)
		}
	}
	for _, row := range foreignKeys {
		key, ok := constraint(row, "fk_", "fk_name", "FOREIGN KEY", &snapshot.Warnings)
		if !ok || !row.Complete("foreign key", &snapshot.Warnings, "pk_database_name", "pk_schema_name", "pk_table_name", "pk_column_name") {
			continue
		}
		// A foreign key may point into another database, which the row names.
		key.References = &metadata.ColumnRef{Table: tableName(row, "pk_"), Column: row.Text("pk_column_name")}
		snapshot.Constraints = append(snapshot.Constraints, key)
	}

	return snapshot
}

// constraint reads one column of a key from a SHOW row, whose columns for the
// key's own table carry prefix.
func constraint(row metadata.Row, prefix, nameKey, kind string, warnings *[]string) (metadata.Constraint, bool) {
	if !row.Complete(kind, warnings, prefix+"database_name", prefix+"schema_name", prefix+"table_name", prefix+"column_name", nameKey) {
		return metadata.Constraint{}, false
	}
	position, ok := row.Position("key_sequence")
	if !ok {
		*warnings = append(*warnings, fmt.Sprintf("Skipped constraint %q because its column position must be a positive integer.", row.Text(nameKey)))

		return metadata.Constraint{}, false
	}
	return metadata.Constraint{
		ColumnRef: metadata.ColumnRef{Table: tableName(row, prefix), Column: row.Text(prefix + "column_name")},
		Name:      row.Text(nameKey), Type: kind, OrdinalPosition: position,
	}, true
}

func tableName(row metadata.Row, prefix string) metadata.FQName {
	return metadata.FQName{Catalog: row.Text(prefix + "database_name"), Schema: row.Text(prefix + "schema_name"), Name: row.Text(prefix + "table_name")}
}
