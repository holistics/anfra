package warehouse

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Row is one row of a schema query, keyed by column name.
type Row map[string]any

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
