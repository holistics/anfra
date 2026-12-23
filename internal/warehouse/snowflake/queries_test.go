package snowflake

import (
	"strings"
	"testing"
)

// Snowflake uppercases an unquoted alias, so each one is quoted to keep the
// lowercase name that warehouse.SchemaReader reads.
func TestQueriesQuoteTheirLowercaseAliases(t *testing.T) {
	for sql, columns := range map[string][]string{
		Reader.Tables:  {"database_name", "schema_name", "table_name", "kind", "description"},
		Reader.Columns: {"database_name", "schema_name", "table_name", "column_name", "data_type", "description"},
	} {
		for _, column := range columns {
			if !strings.Contains(sql, `AS "`+column+`"`) {
				t.Errorf("query does not name %q:\n%s", column, sql)
			}
		}
	}
	if Reader.PrimaryKeys != "SHOW PRIMARY KEYS IN DATABASE" || Reader.ForeignKeys != "SHOW IMPORTED KEYS IN DATABASE" {
		t.Errorf("key queries = %q, %q", Reader.PrimaryKeys, Reader.ForeignKeys)
	}
}
