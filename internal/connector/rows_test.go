package connector

import (
	"reflect"
	"testing"
)

func tableRow(table, kind string) Row {
	return Row{"database_name": "ANALYTICS", "schema_name": "PUBLIC", "table_name": table, "kind": kind}
}

func columnRow(table, column string) Row {
	return Row{"database_name": "ANALYTICS", "schema_name": "PUBLIC", "table_name": table, "column_name": column, "data_type": "NUMBER"}
}

func TestRowReaders(t *testing.T) {
	orders := FQName{Catalog: "ANALYTICS", Schema: "PUBLIC", Name: "ORDERS"}
	described := tableRow("ORDERS", "table")
	described["description"] = "Order facts"

	tables := TablesOf([]Row{described, tableRow("ACTIVE_ORDERS", "view"), tableRow("SNAPSHOT", "materialized")})
	wantTables := []Table{
		{FQName: orders, Kind: "table", Description: "Order facts"},
		{FQName: FQName{Catalog: "ANALYTICS", Schema: "PUBLIC", Name: "ACTIVE_ORDERS"}, Kind: "view"},
		{FQName: FQName{Catalog: "ANALYTICS", Schema: "PUBLIC", Name: "SNAPSHOT"}, Kind: "table"},
	}
	if !reflect.DeepEqual(tables, List[Table]{Items: wantTables}) {
		t.Errorf("tables = %+v", tables)
	}

	if columns := ColumnsOf([]Row{columnRow("ORDERS", "ID")}); !reflect.DeepEqual(columns.Items, []TableColumn{{Table: orders, Column: Column{Name: "ID", DataType: "NUMBER"}}}) {
		t.Errorf("columns = %+v", columns)
	}

	// SHOW returns key_sequence as a number, and a SQL query can cast it to text.
	primary := PrimaryKeysOf([]Row{
		{"database_name": "ANALYTICS", "schema_name": "PUBLIC", "table_name": "ORDERS", "column_name": "ID", "key_sequence": float64(1), "constraint_name": "PK_ORDERS"},
		{"database_name": "ANALYTICS", "schema_name": "PUBLIC", "table_name": "ORDERS", "column_name": "LINE", "key_sequence": "2", "constraint_name": "PK_ORDERS"},
	})
	wantPrimary := []Key{
		{Table: orders, Constraint: Constraint{Column: "ID", Name: "PK_ORDERS", Type: "PRIMARY KEY", OrdinalPosition: 1}},
		{Table: orders, Constraint: Constraint{Column: "LINE", Name: "PK_ORDERS", Type: "PRIMARY KEY", OrdinalPosition: 2}},
	}
	if !reflect.DeepEqual(primary, List[Key]{Items: wantPrimary}) {
		t.Errorf("primary keys = %+v", primary)
	}

	// A foreign key may refer to another database.
	foreign := ForeignKeysOf([]Row{{
		"fk_database_name": "ANALYTICS", "fk_schema_name": "PUBLIC", "fk_table_name": "ORDERS", "fk_column_name": "CUSTOMER_ID", "fk_name": "FK_CUSTOMER", "key_sequence": "1",
		"pk_database_name": "CRM", "pk_schema_name": "PUBLIC", "pk_table_name": "CUSTOMERS", "pk_column_name": "ID",
	}})
	wantForeign := []Key{{Table: orders, Constraint: Constraint{
		Column: "CUSTOMER_ID", Name: "FK_CUSTOMER", Type: "FOREIGN KEY", OrdinalPosition: 1,
		References: &ColumnRef{Table: FQName{Catalog: "CRM", Schema: "PUBLIC", Name: "CUSTOMERS"}, Column: "ID"},
	}}}
	if !reflect.DeepEqual(foreign, List[Key]{Items: wantForeign}) {
		t.Errorf("foreign keys = %+v", foreign)
	}
}

// MySQL and ClickHouse have no level above the schema, so their statements
// select no database_name. A database_name that is selected must have a value.
func TestRowReadersOfASourceWithoutCatalogs(t *testing.T) {
	name := FQName{Schema: "shop", Name: "orders"}

	tables := TablesOf([]Row{{"schema_name": "shop", "table_name": "orders"}})
	if !reflect.DeepEqual(tables, List[Table]{Items: []Table{{FQName: name, Kind: "table"}}}) {
		t.Errorf("tables = %+v", tables)
	}
	columns := ColumnsOf([]Row{{"schema_name": "shop", "table_name": "orders", "column_name": "id", "data_type": "int"}})
	if !reflect.DeepEqual(columns, List[TableColumn]{Items: []TableColumn{{Table: name, Column: Column{Name: "id", DataType: "int"}}}}) {
		t.Errorf("columns = %+v", columns)
	}
	foreign := ForeignKeysOf([]Row{{
		"fk_schema_name": "shop", "fk_table_name": "orders", "fk_column_name": "customer_id", "fk_name": "fk", "key_sequence": "1",
		"pk_schema_name": "crm", "pk_table_name": "customers", "pk_column_name": "id",
	}})
	if !reflect.DeepEqual(foreign, List[Key]{Items: []Key{{Table: name, Constraint: Constraint{
		Column: "customer_id", Name: "fk", Type: "FOREIGN KEY", OrdinalPosition: 1,
		References: &ColumnRef{Table: FQName{Schema: "crm", Name: "customers"}, Column: "id"},
	}}}}) {
		t.Errorf("foreign keys = %+v", foreign)
	}

	unnamed := TablesOf([]Row{{"database_name": nil, "schema_name": "shop", "table_name": "orders"}})
	if want := []string{`Skipped table "shop.orders" because the warehouse returned no database name for it.`}; len(unnamed.Items) != 0 || !reflect.DeepEqual(unnamed.Warnings, want) {
		t.Errorf("tables = %+v", unnamed)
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
	if want := `Skipped foreign key "ANALYTICS.PUBLIC.ORDERS.CUSTOMER_ID" because the warehouse returned no name for it.`; warnings[3] != want {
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
		got, ok := Row{"n": tc.value}.position("n")
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("position(%v) = %d, %v", tc.value, got, ok)
		}
	}
}
