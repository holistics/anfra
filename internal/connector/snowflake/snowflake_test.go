package snowflake

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/connector"
)

var _ connector.Connector = Connector{}

// Each part runs its own statement, and reads the rows it answers.
func TestEachPartRunsItsStatement(t *testing.T) {
	var ran []string
	run := func(_ context.Context, sql string) ([]connector.Row, error) {
		ran = append(ran, sql)
		return []connector.Row{{"database_name": "db", "schema_name": "s", "table_name": "t", "kind": "table"}}, nil
	}

	tables, err := Connector{}.FetchTables(context.Background(), run)
	if err != nil || len(tables.Items) != 1 {
		t.Fatalf("tables = %+v, %v", tables, err)
	}
	_, _ = Connector{}.FetchColumns(context.Background(), run)
	_, _ = Connector{}.FetchPrimaryKeys(context.Background(), run)
	_, _ = Connector{}.FetchForeignKeys(context.Background(), run)
	if want := []string{tablesSQL, columnsSQL, primaryKeysSQL, foreignKeysSQL}; !reflect.DeepEqual(ran, want) {
		t.Fatalf("ran %q", ran)
	}
}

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
