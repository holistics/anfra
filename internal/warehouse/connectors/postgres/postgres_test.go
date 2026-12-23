package postgres

import (
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/warehouse"
)

// Postgres declares both kinds of key.
var (
	_ warehouse.PrimaryKeyLister = Connector{}
	_ warehouse.ForeignKeyLister = Connector{}
)

// The key queries alias their columns to the names of Snowflake's SHOW
// commands, which sqlrun.PrimaryKeysOf and ForeignKeysOf read.
func TestQueriesNameTheColumnsTheRowReadersRead(t *testing.T) {
	for sql, columns := range map[string][]string{
		tablesSQL:      {"database_name", "schema_name", "table_name", "kind", "description"},
		columnsSQL:     {"database_name", "schema_name", "table_name", "column_name", "data_type", "description"},
		primaryKeysSQL: {"database_name", "schema_name", "table_name", "column_name", "constraint_name", "key_sequence"},
		foreignKeysSQL: {
			"fk_name", "key_sequence",
			"fk_database_name", "fk_schema_name", "fk_table_name", "fk_column_name",
			"pk_database_name", "pk_schema_name", "pk_table_name", "pk_column_name",
		},
	} {
		for _, column := range columns {
			if !strings.Contains(sql, "AS "+column+"\n") && !strings.Contains(sql, "AS "+column+",") {
				t.Errorf("query does not name %s:\n%s", column, sql)
			}
		}
	}
}
