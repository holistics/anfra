package sqlrun

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/holistics/anfra/internal/warehouse"
)

// Row is one row of a statement a Runner ran, keyed by column name.
type Row map[string]any

// The SQL connectors alias their statements' columns to the same names,
// Snowflake's SHOW commands' (whose names no statement can alias), so the
// functions below read the rows of any of them. A connector whose rows differ
// reads them itself.
//
//   - TablesOf: database_name, schema_name, table_name, kind ("table" or
//     "view") and description.
//   - ColumnsOf: database_name, schema_name, table_name, column_name,
//     data_type and description.
//   - PrimaryKeysOf: database_name, schema_name, table_name, column_name,
//     constraint_name and key_sequence.
//   - ForeignKeysOf: fk_name, key_sequence, and the database_name,
//     schema_name, table_name and column_name of the key's own column prefixed
//     with fk_, and of the column it refers to prefixed with pk_.
//
// A row missing a name is skipped, with a warning.

// TablesOf is the tables in rows.
func TablesOf(rows []Row) warehouse.List[warehouse.Table] {
	var list warehouse.List[warehouse.Table]
	for _, row := range rows {
		if !row.Complete("table", &list.Warnings, "database_name", "schema_name", "table_name") {
			continue
		}
		kind := "table"
		if row.Text("kind") == "view" {
			kind = "view"
		}
		list.Items = append(list.Items, warehouse.Table{FQName: row.fqname(""), Kind: kind, Description: row.Text("description")})
	}
	return list
}

// ColumnsOf is the columns in rows, each with its table.
func ColumnsOf(rows []Row) warehouse.List[warehouse.TableColumn] {
	var list warehouse.List[warehouse.TableColumn]
	for _, row := range rows {
		if !row.Complete("column", &list.Warnings, "database_name", "schema_name", "table_name", "column_name", "data_type") {
			continue
		}
		list.Items = append(list.Items, warehouse.TableColumn{
			Table:  row.fqname(""),
			Column: warehouse.Column{Name: row.Text("column_name"), DataType: row.Text("data_type"), Description: row.Text("description")},
		})
	}
	return list
}

// PrimaryKeysOf is the primary keys' columns in rows.
func PrimaryKeysOf(rows []Row) warehouse.List[warehouse.Key] {
	var list warehouse.List[warehouse.Key]
	for _, row := range rows {
		if key, ok := row.key("", "constraint_name", "PRIMARY KEY", &list.Warnings); ok {
			list.Items = append(list.Items, key)
		}
	}
	return list
}

// ForeignKeysOf is the foreign keys' columns in rows, each with the column it
// refers to, which may be in another database.
func ForeignKeysOf(rows []Row) warehouse.List[warehouse.Key] {
	var list warehouse.List[warehouse.Key]
	for _, row := range rows {
		key, ok := row.key("fk_", "fk_name", "FOREIGN KEY", &list.Warnings)
		if !ok || !row.Complete("foreign key", &list.Warnings, "pk_database_name", "pk_schema_name", "pk_table_name", "pk_column_name") {
			continue
		}
		key.Constraint.References = &warehouse.ColumnRef{Table: row.fqname("pk_"), Column: row.Text("pk_column_name")}
		list.Items = append(list.Items, key)
	}
	return list
}

// key is the key column in a key query's row, whose columns for the key's own
// table carry prefix.
func (r Row) key(prefix, nameKey, keyType string, warnings *[]string) (warehouse.Key, bool) {
	if !r.Complete(keyType, warnings, prefix+"database_name", prefix+"schema_name", prefix+"table_name", prefix+"column_name", nameKey) {
		return warehouse.Key{}, false
	}
	position, ok := r.Position("key_sequence")
	if !ok {
		*warnings = append(*warnings, fmt.Sprintf("Skipped constraint %q because its column position must be a positive integer.", r.Text(nameKey)))
		return warehouse.Key{}, false
	}
	return warehouse.Key{
		Table:      r.fqname(prefix),
		Constraint: warehouse.Constraint{Column: r.Text(prefix + "column_name"), Name: r.Text(nameKey), Type: keyType, OrdinalPosition: position},
	}, true
}

func (r Row) fqname(prefix string) warehouse.FQName {
	return warehouse.FQName{Catalog: r.Text(prefix + "database_name"), Schema: r.Text(prefix + "schema_name"), Name: r.Text(prefix + "table_name")}
}

// Text is the string at key, or "" when the value is missing or is not a string.
func (r Row) Text(key string) string {
	value, _ := r[key].(string)
	return value
}

// Position is the positive whole number at key. A SQL query can cast it to
// text, but a SHOW command returns it as a number, so both are read.
func (r Row) Position(key string) (int, bool) {
	switch value := r[key].(type) {
	case string:
		n, err := strconv.Atoi(value)
		return n, err == nil && n > 0
	case float64:
		return int(value), value >= 1 && value <= math.MaxInt32 && value == math.Trunc(value)
	default:
		return 0, false
	}
}

// Complete reports whether the row holds a non-empty string at each of fields.
// For each it lacks, it adds a warning that labels the row, such as "table"
// or "foreign key", and names the row by its schema, table and column,
// or else by the fields it does hold.
func (r Row) Complete(label string, warnings *[]string, fields ...string) bool {
	ok := true
	for _, field := range fields {
		if r.Text(field) != "" {
			continue
		}

		*warnings = append(*warnings, fmt.Sprintf("Skipped %s row %q because %q must be a non-empty string.", label, r.name(fields), field))
		ok = false
	}

	return ok
}

func (r Row) name(fields []string) string {
	parts := r.texts("schema_name", "table_name", "column_name")
	if len(parts) == 0 {
		// A foreign-key row prefixes these names, as in fk_table_name.
		parts = r.texts(fields...)
	}

	return strings.Join(parts, ".")
}

func (r Row) texts(keys ...string) []string {
	parts := []string{}
	for _, key := range keys {
		if value := r.Text(key); value != "" {
			parts = append(parts, value)
		}
	}

	return parts
}
