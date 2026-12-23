package snowflake

import (
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/warehouse"
)

// Snowflake declares both kinds of key.
var (
	_ warehouse.PrimaryKeyLister = Connector{}
	_ warehouse.ForeignKeyLister = Connector{}
)

// Snowflake uppercases an unquoted alias, so each one is quoted to keep the
// lowercase name that sqlrun.TablesOf and ColumnsOf read.
func TestQueriesQuoteTheirLowercaseAliases(t *testing.T) {
	for sql, columns := range map[string][]string{
		tablesSQL:  {"database_name", "schema_name", "table_name", "kind", "description"},
		columnsSQL: {"database_name", "schema_name", "table_name", "column_name", "data_type", "description"},
	} {
		for _, column := range columns {
			if !strings.Contains(sql, `AS "`+column+`"`) {
				t.Errorf("query does not name %q:\n%s", column, sql)
			}
		}
	}
	if primaryKeysSQL != "SHOW PRIMARY KEYS IN DATABASE" || foreignKeysSQL != "SHOW IMPORTED KEYS IN DATABASE" {
		t.Errorf("key queries = %q, %q", primaryKeysSQL, foreignKeysSQL)
	}
}
