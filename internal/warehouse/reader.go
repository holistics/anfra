package warehouse

import (
	"context"
	"fmt"
)

// QueryFunc runs one schema query on a data source and returns its rows.
type QueryFunc func(ctx context.Context, sql string) ([]Row, error)

// SchemaReader reads a data source's SchemaSnapshot with four schema queries,
// one per field, written in the SQL of the data source's dbtype. Every reader's
// queries return the same columns, so one parser reads them all:
//
//   - Tables: database_name, schema_name, table_name, kind ("table" or "view")
//     and description.
//   - Columns: database_name, schema_name, table_name, column_name, data_type
//     and description.
//   - PrimaryKeys: the columns of Snowflake's SHOW PRIMARY KEYS, whose names no
//     query can alias: database_name, schema_name, table_name, column_name,
//     constraint_name and key_sequence.
//   - ForeignKeys: the columns of Snowflake's SHOW IMPORTED KEYS: fk_name,
//     key_sequence, and the database_name, schema_name, table_name and
//     column_name of the key's own column prefixed with fk_, and of the column
//     it refers to prefixed with pk_.
type SchemaReader struct {
	Tables      string
	Columns     string
	PrimaryKeys string
	ForeignKeys string
}

// Read runs the four schema queries through query and parses their rows into a
// snapshot. A query failure discards the snapshot. Malformed rows are skipped
// with warnings.
func (r SchemaReader) Read(ctx context.Context, query QueryFunc) (SchemaSnapshot, error) {
	var rows [4][]Row
	for i, sql := range []string{r.Tables, r.Columns, r.PrimaryKeys, r.ForeignKeys} {
		var err error
		rows[i], err = query(ctx, sql)
		if err != nil {
			return SchemaSnapshot{}, err
		}
	}

	return parse(rows[0], rows[1], rows[2], rows[3]), nil
}

func parse(tables, columns, primaryKeys, foreignKeys []Row) SchemaSnapshot {
	var snapshot SchemaSnapshot
	for _, row := range tables {
		if row.Complete("table", &snapshot.Warnings, "database_name", "schema_name", "table_name") {
			kind := "table"
			if row.Text("kind") == "view" {
				kind = "view"
			}
			snapshot.Tables = append(snapshot.Tables, Table{
				FQName: fqname(row, ""), Kind: kind, Description: row.Text("description"),
			})
		}
	}

	for _, row := range columns {
		if row.Complete("column", &snapshot.Warnings, "database_name", "schema_name", "table_name", "column_name", "data_type") {
			snapshot.Columns = append(snapshot.Columns, Column{
				Table: fqname(row, ""), Name: row.Text("column_name"),
				DataType: row.Text("data_type"), Description: row.Text("description"),
			})
		}
	}

	for _, row := range primaryKeys {
		if key, ok := keyColumn(row, "", "constraint_name", "PRIMARY KEY", &snapshot.Warnings); ok {
			snapshot.Constraints = append(snapshot.Constraints, key)
		}
	}
	for _, row := range foreignKeys {
		key, ok := keyColumn(row, "fk_", "fk_name", "FOREIGN KEY", &snapshot.Warnings)
		if !ok || !row.Complete("foreign key", &snapshot.Warnings, "pk_database_name", "pk_schema_name", "pk_table_name", "pk_column_name") {
			continue
		}
		// A foreign key may point into another database, which the row names.
		key.References = &ColumnRef{Table: fqname(row, "pk_"), Column: row.Text("pk_column_name")}
		snapshot.Constraints = append(snapshot.Constraints, key)
	}

	return snapshot
}

// keyColumn reads one column of a key from a key query's row, whose columns for
// the key's own table carry prefix.
func keyColumn(row Row, prefix, nameKey, keyType string, warnings *[]string) (Constraint, bool) {
	if !row.Complete(keyType, warnings, prefix+"database_name", prefix+"schema_name", prefix+"table_name", prefix+"column_name", nameKey) {
		return Constraint{}, false
	}
	position, ok := row.Position("key_sequence")
	if !ok {
		*warnings = append(*warnings, fmt.Sprintf("Skipped constraint %q because its column position must be a positive integer.", row.Text(nameKey)))

		return Constraint{}, false
	}
	return Constraint{
		ColumnRef: ColumnRef{Table: fqname(row, prefix), Column: row.Text(prefix + "column_name")},
		Name:      row.Text(nameKey), Type: keyType, OrdinalPosition: position,
	}, true
}

func fqname(row Row, prefix string) FQName {
	return FQName{Catalog: row.Text(prefix + "database_name"), Schema: row.Text(prefix + "schema_name"), Name: row.Text(prefix + "table_name")}
}
