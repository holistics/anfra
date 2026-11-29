package postgres

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/metadata"
	"github.com/holistics/anfra/shared/jsonkit"
)

func columnRow(table, column string) metadata.Row {
	return metadata.Row{"database_name": "analytics", "schema_name": "public", "table_name": table, "column_name": column, "data_type": "numeric(20,4)"}
}

func TestReadMetadata(t *testing.T) {
	foreign := columnRow("orders", "customer_id")
	foreign["constraint_name"], foreign["ref_schema_name"], foreign["ref_table_name"], foreign["ref_column_name"] = "customer_fk", "crm", "customers", "id"

	table := columnRow("orders", "id")
	table["description"] = "Order facts"

	id, region := columnRow("orders", "id"), columnRow("orders", "region")
	id["constraint_name"], region["constraint_name"] = "pkey", "pkey"
	id["ordinal_position"], region["ordinal_position"], foreign["ordinal_position"] = "1", "2", "1"

	rows := map[string][]metadata.Row{
		tablesSQL:      {table},
		columnsSQL:     {columnRow("orders", "id"), columnRow("orders", "region"), columnRow("orders", "customer_id")},
		primaryKeysSQL: {id, region},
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

	name := metadata.FQName{Catalog: "analytics", Schema: "public", Name: "orders"}
	if len(snapshot.Tables) != 1 || snapshot.Tables[0].FQName != name || snapshot.Tables[0].Description != "Order facts" {
		t.Fatalf("tables = %+v", snapshot.Tables)
	}
	if len(snapshot.Columns) != 3 || snapshot.Columns[0].Table != name || snapshot.Columns[0].DataType != "numeric(20,4)" {
		t.Fatalf("columns = %+v", snapshot.Columns)
	}

	if len(snapshot.Constraints) != 3 || snapshot.Constraints[1].OrdinalPosition != 2 || snapshot.Constraints[1].Column != "region" {
		t.Fatalf("constraints = %+v", snapshot.Constraints)
	}
	fk := snapshot.Constraints[2]
	if fk.Table != name || fk.Column != "customer_id" || fk.References == nil || fk.References.Table != (metadata.FQName{Catalog: "analytics", Schema: "crm", Name: "customers"}) || fk.References.Column != "id" {
		t.Fatalf("foreign key = %+v", fk)
	}

	encoded, err := jsonkit.Marshal(snapshot)
	if err != nil || !strings.Contains(string(encoded), `"constraints"`) || !strings.Contains(string(encoded), `"catalog":"analytics"`) {
		t.Fatalf("wire = %s, %v", encoded, err)
	}
}

func TestParseSkipsMalformedRows(t *testing.T) {
	column := columnRow("orders", "id")
	column["data_type"] = nil

	snapshot := parse([]metadata.Row{{"database_name": "analytics", "schema_name": "public"}}, []metadata.Row{column}, []metadata.Row{{}}, []metadata.Row{{}})

	if len(snapshot.Tables)+len(snapshot.Columns)+len(snapshot.Constraints) != 0 || len(snapshot.Warnings) == 0 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	for _, warning := range snapshot.Warnings {
		if !strings.Contains(warning, "Skipped") {
			t.Errorf("warning = %q", warning)
		}
	}
}

func TestReadDiscardsPartialSnapshot(t *testing.T) {
	want := errors.New("query failed")
	calls := 0
	snapshot, err := Read(context.Background(), func(_ context.Context, _ string) ([]metadata.Row, error) {
		calls++
		if calls == 2 {
			return nil, want
		}

		return []metadata.Row{columnRow("orders", "id")}, nil
	})

	if !errors.Is(err, want) || calls != 2 || len(snapshot.Tables) != 0 {
		t.Fatalf("snapshot = %+v, calls = %d, err = %v", snapshot, calls, err)
	}
}
