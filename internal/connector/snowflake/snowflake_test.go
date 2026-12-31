package snowflake

import (
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/connector"
)

var _ connector.Connector = Connector{}

// Snowflake uppercases an unquoted alias.
func TestQueriesQuoteTheirLowercaseAliases(t *testing.T) {
	for sql, columns := range map[string][]string{
		tablesSQL:  {"database_name", "schema_name", "table_name", "description"},
		columnsSQL: {"database_name", "schema_name", "table_name", "column_name", "data_type", "description"},
	} {
		for _, column := range columns {
			if !strings.Contains(sql, `AS "`+column+`"`) {
				t.Errorf("query does not name %q:\n%s", column, sql)
			}
		}
	}
}
