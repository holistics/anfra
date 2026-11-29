package snowflake

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/metadata"
)

func tableRow(table, kind string) metadata.Row {
	return metadata.Row{"database_name": "ANALYTICS", "schema_name": "PUBLIC", "table_name": table, "kind": kind}
}

func columnRow(table, column string) metadata.Row {
	return metadata.Row{"database_name": "ANALYTICS", "schema_name": "PUBLIC", "table_name": table, "column_name": column, "data_type": "NUMBER"}
}

func TestReadMetadata(t *testing.T) {
	orders := tableRow("ORDERS", "table")
	orders["description"] = "Order facts"

	// SHOW returns key_sequence as a number.
	id := metadata.Row{"database_name": "ANALYTICS", "schema_name": "PUBLIC", "table_name": "ORDERS", "column_name": "ID", "key_sequence": float64(1), "constraint_name": "PK_ORDERS"}
	foreign := metadata.Row{
		"fk_database_name": "ANALYTICS", "fk_schema_name": "PUBLIC", "fk_table_name": "ORDERS", "fk_column_name": "CUSTOMER_ID", "fk_name": "FK_CUSTOMER", "key_sequence": "1",
		"pk_database_name": "CRM", "pk_schema_name": "PUBLIC", "pk_table_name": "CUSTOMERS", "pk_column_name": "ID",
	}

	rows := map[string][]metadata.Row{
		tablesSQL:      {orders, tableRow("ACTIVE_ORDERS", "view")},
		columnsSQL:     {columnRow("ORDERS", "ID"), columnRow("ORDERS", "CUSTOMER_ID"), columnRow("ACTIVE_ORDERS", "ID")},
		primaryKeysSQL: {id},
		foreignKeysSQL: {foreign},
	}

	var calls []string
	snapshot, err := Read(context.Background(), func(_ context.Context, sql string) ([]metadata.Row, error) {
		calls = append(calls, sql)
		return rows[sql], nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(calls, []string{tablesSQL, columnsSQL, primaryKeysSQL, foreignKeysSQL}) {
		t.Fatalf("queries = %v", calls)
	}

	name := metadata.FQName{Catalog: "ANALYTICS", Schema: "PUBLIC", Name: "ORDERS"}
	view := metadata.FQName{Catalog: "ANALYTICS", Schema: "PUBLIC", Name: "ACTIVE_ORDERS"}
	if !reflect.DeepEqual(snapshot.Tables, []metadata.Table{{FQName: name, Kind: "table", Description: "Order facts"}, {FQName: view, Kind: "view"}}) {
		t.Fatalf("tables = %+v", snapshot.Tables)
	}
	if len(snapshot.Columns) != 3 || snapshot.Columns[2].Table != view || snapshot.Columns[0].DataType != "NUMBER" {
		t.Fatalf("columns = %+v", snapshot.Columns)
	}

	want := []metadata.Constraint{
		{ColumnRef: metadata.ColumnRef{Table: name, Column: "ID"}, Name: "PK_ORDERS", Type: "PRIMARY KEY", OrdinalPosition: 1},
		{
			ColumnRef: metadata.ColumnRef{Table: name, Column: "CUSTOMER_ID"}, Name: "FK_CUSTOMER", Type: "FOREIGN KEY", OrdinalPosition: 1,
			References: &metadata.ColumnRef{Table: metadata.FQName{Catalog: "CRM", Schema: "PUBLIC", Name: "CUSTOMERS"}, Column: "ID"},
		},
	}
	if !reflect.DeepEqual(snapshot.Constraints, want) || len(snapshot.Warnings) != 0 {
		t.Fatalf("constraints = %+v, warnings = %v", snapshot.Constraints, snapshot.Warnings)
	}
}

func TestParseSkipsMalformedRows(t *testing.T) {
	column := columnRow("ORDERS", "ID")
	column["data_type"] = nil
	key := metadata.Row{"database_name": "ANALYTICS", "schema_name": "PUBLIC", "table_name": "ORDERS", "column_name": "ID", "key_sequence": float64(0), "constraint_name": "PK"}
	foreign := metadata.Row{"fk_database_name": "ANALYTICS", "fk_schema_name": "PUBLIC", "fk_table_name": "ORDERS", "fk_column_name": "CUSTOMER_ID", "key_sequence": float64(1)}

	snapshot := parse([]metadata.Row{{"database_name": "ANALYTICS", "schema_name": "PUBLIC"}}, []metadata.Row{column}, []metadata.Row{key}, []metadata.Row{foreign})

	if len(snapshot.Tables)+len(snapshot.Columns)+len(snapshot.Constraints) != 0 || len(snapshot.Warnings) != 4 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	if !strings.Contains(snapshot.Warnings[3], `FOREIGN KEY row "ANALYTICS.PUBLIC.ORDERS.CUSTOMER_ID" because "fk_name"`) {
		t.Errorf("warnings = %q", snapshot.Warnings)
	}
}

func TestReadDiscardsPartialSnapshot(t *testing.T) {
	want := errors.New("query failed")
	calls := 0
	snapshot, err := Read(context.Background(), func(_ context.Context, _ string) ([]metadata.Row, error) {
		calls++
		if calls == 3 {
			return nil, want
		}

		return []metadata.Row{tableRow("ORDERS", "table")}, nil
	})

	if !errors.Is(err, want) || calls != 3 || len(snapshot.Tables) != 0 {
		t.Fatalf("snapshot = %+v, calls = %d, err = %v", snapshot, calls, err)
	}
}
