package warehouse

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/jsonkit"
)

// reader's queries are names that the tests' query functions tell apart.
var reader = SchemaReader{Tables: "tables", Columns: "columns", PrimaryKeys: "primary keys", ForeignKeys: "foreign keys"}

func tableRow(table, kind string) Row {
	return Row{"database_name": "ANALYTICS", "schema_name": "PUBLIC", "table_name": table, "kind": kind}
}

func columnRow(table, column string) Row {
	return Row{"database_name": "ANALYTICS", "schema_name": "PUBLIC", "table_name": table, "column_name": column, "data_type": "NUMBER"}
}

func TestReadSnapshot(t *testing.T) {
	orders := tableRow("ORDERS", "table")
	orders["description"] = "Order facts"

	// SHOW returns key_sequence as a number, and a SQL query can cast it to text.
	id := Row{"database_name": "ANALYTICS", "schema_name": "PUBLIC", "table_name": "ORDERS", "column_name": "ID", "key_sequence": float64(1), "constraint_name": "PK_ORDERS"}
	line := Row{"database_name": "ANALYTICS", "schema_name": "PUBLIC", "table_name": "ORDERS", "column_name": "LINE", "key_sequence": "2", "constraint_name": "PK_ORDERS"}
	foreign := Row{
		"fk_database_name": "ANALYTICS", "fk_schema_name": "PUBLIC", "fk_table_name": "ORDERS", "fk_column_name": "CUSTOMER_ID", "fk_name": "FK_CUSTOMER", "key_sequence": "1",
		"pk_database_name": "CRM", "pk_schema_name": "PUBLIC", "pk_table_name": "CUSTOMERS", "pk_column_name": "ID",
	}

	rows := map[string][]Row{
		reader.Tables:      {orders, tableRow("ACTIVE_ORDERS", "view")},
		reader.Columns:     {columnRow("ORDERS", "ID"), columnRow("ORDERS", "CUSTOMER_ID"), columnRow("ACTIVE_ORDERS", "ID")},
		reader.PrimaryKeys: {id, line},
		reader.ForeignKeys: {foreign},
	}

	var calls []string
	snapshot, err := reader.Read(context.Background(), func(_ context.Context, sql string) ([]Row, error) {
		calls = append(calls, sql)
		return rows[sql], nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(calls, []string{reader.Tables, reader.Columns, reader.PrimaryKeys, reader.ForeignKeys}) {
		t.Fatalf("queries = %v", calls)
	}

	name := FQName{Catalog: "ANALYTICS", Schema: "PUBLIC", Name: "ORDERS"}
	view := FQName{Catalog: "ANALYTICS", Schema: "PUBLIC", Name: "ACTIVE_ORDERS"}
	if !reflect.DeepEqual(snapshot.Tables, []Table{{FQName: name, Kind: "table", Description: "Order facts"}, {FQName: view, Kind: "view"}}) {
		t.Fatalf("tables = %+v", snapshot.Tables)
	}
	if len(snapshot.Columns) != 3 || snapshot.Columns[2].Table != view || snapshot.Columns[0].DataType != "NUMBER" {
		t.Fatalf("columns = %+v", snapshot.Columns)
	}

	want := []Constraint{
		{ColumnRef: ColumnRef{Table: name, Column: "ID"}, Name: "PK_ORDERS", Type: "PRIMARY KEY", OrdinalPosition: 1},
		{ColumnRef: ColumnRef{Table: name, Column: "LINE"}, Name: "PK_ORDERS", Type: "PRIMARY KEY", OrdinalPosition: 2},
		{
			ColumnRef: ColumnRef{Table: name, Column: "CUSTOMER_ID"}, Name: "FK_CUSTOMER", Type: "FOREIGN KEY", OrdinalPosition: 1,
			References: &ColumnRef{Table: FQName{Catalog: "CRM", Schema: "PUBLIC", Name: "CUSTOMERS"}, Column: "ID"},
		},
	}
	if !reflect.DeepEqual(snapshot.Constraints, want) || len(snapshot.Warnings) != 0 {
		t.Fatalf("constraints = %+v, warnings = %v", snapshot.Constraints, snapshot.Warnings)
	}

	encoded, err := jsonkit.Marshal(snapshot)
	if err != nil || !strings.Contains(string(encoded), `"constraints"`) || !strings.Contains(string(encoded), `"catalog":"ANALYTICS"`) {
		t.Fatalf("wire = %s, %v", encoded, err)
	}
}

func TestParseSkipsMalformedRows(t *testing.T) {
	column := columnRow("ORDERS", "ID")
	column["data_type"] = nil
	key := Row{"database_name": "ANALYTICS", "schema_name": "PUBLIC", "table_name": "ORDERS", "column_name": "ID", "key_sequence": float64(0), "constraint_name": "PK"}
	foreign := Row{"fk_database_name": "ANALYTICS", "fk_schema_name": "PUBLIC", "fk_table_name": "ORDERS", "fk_column_name": "CUSTOMER_ID", "key_sequence": float64(1)}

	snapshot := parse([]Row{{"database_name": "ANALYTICS", "schema_name": "PUBLIC"}}, []Row{column}, []Row{key}, []Row{foreign})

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
	snapshot, err := reader.Read(context.Background(), func(_ context.Context, _ string) ([]Row, error) {
		calls++
		if calls == 3 {
			return nil, want
		}

		return []Row{tableRow("ORDERS", "table")}, nil
	})

	if !errors.Is(err, want) || calls != 3 || len(snapshot.Tables) != 0 {
		t.Fatalf("snapshot = %+v, calls = %d, err = %v", snapshot, calls, err)
	}
}
