package connector

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Row is one row a RunSQL answered, keyed by column name. Each Connector
// aliases its statements' columns to the names the readers below read, which
// are Snowflake's SHOW commands' (no statement can alias those). A row missing
// one is skipped, with a warning. Only a database_name may be left out, by a
// statement that doesn't select it, because its data source has no level above
// the schema: its tables then have no Catalog.
type Row map[string]any

// TablesOf is the tables in rows: database_name, schema_name, table_name, kind
// ("view", or else a table) and description.
func TablesOf(rows []Row) List[Table] {
	var list List[Table]
	for _, row := range rows {
		if !row.complete("table", &list.Warnings, row.fqnameFields("")...) {
			continue
		}
		kind := "table"
		if row.text("kind") == "view" {
			kind = "view"
		}
		list.Items = append(list.Items, Table{FQName: row.fqname(""), Kind: kind, Description: row.text("description")})
	}
	return list
}

// ColumnsOf is the columns in rows, each with its table: database_name,
// schema_name, table_name, column_name, data_type and description.
func ColumnsOf(rows []Row) List[TableColumn] {
	var list List[TableColumn]
	for _, row := range rows {
		if !row.complete("column", &list.Warnings, append(row.fqnameFields(""), "column_name", "data_type")...) {
			continue
		}
		list.Items = append(list.Items, TableColumn{
			Table:  row.fqname(""),
			Column: Column{Name: row.text("column_name"), DataType: row.text("data_type"), Description: row.text("description")},
		})
	}
	return list
}

// PrimaryKeysOf is the primary keys' columns in rows: database_name,
// schema_name, table_name, column_name, constraint_name and key_sequence.
func PrimaryKeysOf(rows []Row) List[Key] {
	var list List[Key]
	for _, row := range rows {
		if key, ok := row.key("", "constraint_name", "PRIMARY KEY", &list.Warnings); ok {
			list.Items = append(list.Items, key)
		}
	}
	return list
}

// ForeignKeysOf is the foreign keys' columns in rows, each with the column it
// refers to, which may be in another database: fk_name, key_sequence, and the
// database_name, schema_name, table_name and column_name of the key's column
// prefixed with fk_, and of the column it refers to prefixed with pk_.
func ForeignKeysOf(rows []Row) List[Key] {
	var list List[Key]
	for _, row := range rows {
		key, ok := row.key("fk_", "fk_name", "FOREIGN KEY", &list.Warnings)
		if !ok || !row.complete("foreign key", &list.Warnings, append(row.fqnameFields("pk_"), "pk_column_name")...) {
			continue
		}
		key.Constraint.References = &ColumnRef{Table: row.fqname("pk_"), Column: row.text("pk_column_name")}
		list.Items = append(list.Items, key)
	}
	return list
}

// key is the key column in a key query's row, whose columns for the key's own
// table carry prefix.
func (r Row) key(prefix, nameKey, keyType string, warnings *[]string) (Key, bool) {
	label := strings.ToLower(keyType)
	if !r.complete(label, warnings, append(r.fqnameFields(prefix), prefix+"column_name", nameKey)...) {
		return Key{}, false
	}
	position, ok := r.position("key_sequence")
	if !ok {
		*warnings = append(*warnings, fmt.Sprintf("Skipped %s %q because the warehouse returned no column position for it.", label, r.text(nameKey)))
		return Key{}, false
	}
	return Key{
		Table:      r.fqname(prefix),
		Constraint: Constraint{Column: r.text(prefix + "column_name"), Name: r.text(nameKey), Type: keyType, OrdinalPosition: position},
	}, true
}

func (r Row) fqname(prefix string) FQName {
	return FQName{Catalog: r.text(prefix + "database_name"), Schema: r.text(prefix + "schema_name"), Name: r.text(prefix + "table_name")}
}

// fqnameFields are the fields that name the row's table, whose names carry
// prefix. They include the database only when the row has that field.
func (r Row) fqnameFields(prefix string) []string {
	fields := []string{prefix + "schema_name", prefix + "table_name"}
	if _, ok := r[prefix+"database_name"]; ok {
		return append([]string{prefix + "database_name"}, fields...)
	}
	return fields
}

// text is the string at key, or "" when the value is missing or is not a string.
func (r Row) text(key string) string {
	value, _ := r[key].(string)
	return value
}

// position is the positive whole number at key. A SQL query can cast it to
// text, but a SHOW command returns it as a number, so both are read.
func (r Row) position(key string) (int, bool) {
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

// complete reports whether the row holds a non-empty string at each of fields.
// For each it lacks, it adds a warning that labels the row, such as "table"
// or "foreign key", and names it by its schema, table and column, or else by
// the fields it does hold.
func (r Row) complete(label string, warnings *[]string, fields ...string) bool {
	ok := true
	for _, field := range fields {
		if r.text(field) != "" {
			continue
		}

		*warnings = append(*warnings, fmt.Sprintf("Skipped %s %q because the warehouse returned no %s for it.", label, r.name(fields), describe(field)))
		ok = false
	}

	return ok
}

// describe names a row's field for a person: pk_table_name is the
// "referenced table name", and fk_name the "name".
func describe(field string) string {
	field = strings.TrimPrefix(field, "fk_")
	if referenced, ok := strings.CutPrefix(field, "pk_"); ok {
		field = "referenced " + referenced
	}
	return strings.ReplaceAll(field, "_", " ")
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
		if value := r.text(key); value != "" {
			parts = append(parts, value)
		}
	}

	return parts
}
