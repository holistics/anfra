package sqlrun

import (
	"reflect"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/warehouse"
)

func tableRow(table, kind string) Row {
	return Row{"database_name": "ANALYTICS", "schema_name": "PUBLIC", "table_name": table, "kind": kind}
}

func columnRow(table, column string) Row {
	return Row{"database_name": "ANALYTICS", "schema_name": "PUBLIC", "table_name": table, "column_name": column, "data_type": "NUMBER"}
}

func TestRowReaders(t *testing.T) {
	orders := warehouse.FQName{Catalog: "ANALYTICS", Schema: "PUBLIC", Name: "ORDERS"}
	described := tableRow("ORDERS", "table")
	described["description"] = "Order facts"

	tables := TablesOf([]Row{described, tableRow("ACTIVE_ORDERS", "view"), tableRow("SNAPSHOT", "materialized")})
	wantTables := []warehouse.Table{
		{FQName: orders, Kind: "table", Description: "Order facts"},
		{FQName: warehouse.FQName{Catalog: "ANALYTICS", Schema: "PUBLIC", Name: "ACTIVE_ORDERS"}, Kind: "view"},
		{FQName: warehouse.FQName{Catalog: "ANALYTICS", Schema: "PUBLIC", Name: "SNAPSHOT"}, Kind: "table"},
	}
	if !reflect.DeepEqual(tables, warehouse.List[warehouse.Table]{Items: wantTables}) {
		t.Errorf("tables = %+v", tables)
	}

	if columns := ColumnsOf([]Row{columnRow("ORDERS", "ID")}); !reflect.DeepEqual(columns.Items, []warehouse.TableColumn{{Table: orders, Column: warehouse.Column{Name: "ID", DataType: "NUMBER"}}}) {
		t.Errorf("columns = %+v", columns)
	}

	// SHOW returns key_sequence as a number, and a SQL query can cast it to text.
	primary := PrimaryKeysOf([]Row{
		{"database_name": "ANALYTICS", "schema_name": "PUBLIC", "table_name": "ORDERS", "column_name": "ID", "key_sequence": float64(1), "constraint_name": "PK_ORDERS"},
		{"database_name": "ANALYTICS", "schema_name": "PUBLIC", "table_name": "ORDERS", "column_name": "LINE", "key_sequence": "2", "constraint_name": "PK_ORDERS"},
	})
	wantPrimary := []warehouse.Key{
		{Table: orders, Constraint: warehouse.Constraint{Column: "ID", Name: "PK_ORDERS", Type: "PRIMARY KEY", OrdinalPosition: 1}},
		{Table: orders, Constraint: warehouse.Constraint{Column: "LINE", Name: "PK_ORDERS", Type: "PRIMARY KEY", OrdinalPosition: 2}},
	}
	if !reflect.DeepEqual(primary, warehouse.List[warehouse.Key]{Items: wantPrimary}) {
		t.Errorf("primary keys = %+v", primary)
	}

	// A foreign key may refer to another database.
	foreign := ForeignKeysOf([]Row{{
		"fk_database_name": "ANALYTICS", "fk_schema_name": "PUBLIC", "fk_table_name": "ORDERS", "fk_column_name": "CUSTOMER_ID", "fk_name": "FK_CUSTOMER", "key_sequence": "1",
		"pk_database_name": "CRM", "pk_schema_name": "PUBLIC", "pk_table_name": "CUSTOMERS", "pk_column_name": "ID",
	}})
	wantForeign := []warehouse.Key{{Table: orders, Constraint: warehouse.Constraint{
		Column: "CUSTOMER_ID", Name: "FK_CUSTOMER", Type: "FOREIGN KEY", OrdinalPosition: 1,
		References: &warehouse.ColumnRef{Table: warehouse.FQName{Catalog: "CRM", Schema: "PUBLIC", Name: "CUSTOMERS"}, Column: "ID"},
	}}}
	if !reflect.DeepEqual(foreign, warehouse.List[warehouse.Key]{Items: wantForeign}) {
		t.Errorf("foreign keys = %+v", foreign)
	}
}

func TestRowReadersSkipMalformedRows(t *testing.T) {
	column := columnRow("ORDERS", "ID")
	column["data_type"] = nil

	warnings := TablesOf([]Row{{"database_name": "ANALYTICS", "schema_name": "PUBLIC"}}).Warnings
	warnings = append(warnings, ColumnsOf([]Row{column}).Warnings...)
	warnings = append(warnings, PrimaryKeysOf([]Row{{"database_name": "ANALYTICS", "schema_name": "PUBLIC", "table_name": "ORDERS", "column_name": "ID", "key_sequence": float64(0), "constraint_name": "PK"}}).Warnings...)
	foreign := ForeignKeysOf([]Row{{"fk_database_name": "ANALYTICS", "fk_schema_name": "PUBLIC", "fk_table_name": "ORDERS", "fk_column_name": "CUSTOMER_ID", "key_sequence": float64(1)}})
	warnings = append(warnings, foreign.Warnings...)

	if len(warnings) != 4 || len(foreign.Items) != 0 {
		t.Fatalf("warnings = %q", warnings)
	}
	if !strings.Contains(warnings[3], `FOREIGN KEY row "ANALYTICS.PUBLIC.ORDERS.CUSTOMER_ID" because "fk_name"`) {
		t.Errorf("warnings = %q", warnings)
	}
}

func TestRowPosition(t *testing.T) {
	for _, tc := range []struct {
		value any
		want  int
		ok    bool
	}{
		{"2", 2, true},
		{float64(3), 3, true},
		{"0", 0, false},
		{float64(0), 0, false},
		{float64(1.5), 0, false},
		{"x", 0, false},
		{nil, 0, false},
	} {
		got, ok := Row{"n": tc.value}.Position("n")
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("Position(%v) = %d, %v", tc.value, got, ok)
		}
	}
}
