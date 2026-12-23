package warehouse

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/jsonkit"
)

// fake is a Database whose parts are given, and fail with err when the part is
// in failing. Each part checks that it is given the RunSQL to fetch with.
type fake struct {
	tables           List[Table]
	columns          List[TableColumn]
	primary, foreign List[Key]
	failing          string
	err              error
}

func (f fake) part(name string, run RunSQL) error {
	if run == nil {
		return errors.New(name + " was given no RunSQL")
	}
	if f.failing == name {
		return f.err
	}
	return nil
}

func (f fake) FetchTables(_ context.Context, run RunSQL) (List[Table], error) {
	return f.tables, f.part("tables", run)
}

func (f fake) FetchColumns(_ context.Context, run RunSQL) (List[TableColumn], error) {
	return f.columns, f.part("columns", run)
}

func (f fake) FetchPrimaryKeys(_ context.Context, run RunSQL) (List[Key], error) {
	return f.primary, f.part("primary keys", run)
}

func (f fake) FetchForeignKeys(_ context.Context, run RunSQL) (List[Key], error) {
	return f.foreign, f.part("foreign keys", run)
}

func noRows(context.Context, string) ([]Row, error) { return nil, nil }

var (
	orders       = FQName{Catalog: "ANALYTICS", Schema: "PUBLIC", Name: "ORDERS"}
	activeOrders = FQName{Catalog: "ANALYTICS", Schema: "PUBLIC", Name: "ACTIVE_ORDERS"}
	newOrders    = FQName{Catalog: "ANALYTICS", Schema: "PUBLIC", Name: "NEW_ORDERS"}
	id           = Column{Name: "ID", DataType: "NUMBER"}
	pk           = Constraint{Column: "ID", Name: "PK", Type: "PRIMARY KEY", OrdinalPosition: 1}
	fk           = Constraint{Column: "CUSTOMER_ID", Name: "FK", Type: "FOREIGN KEY", OrdinalPosition: 1, References: &ColumnRef{Table: FQName{Schema: "CRM", Name: "CUSTOMERS"}, Column: "ID"}}
)

func TestFetchSchemaGivesEachTableItsColumnsAndKeys(t *testing.T) {
	db := fake{
		tables:  List[Table]{Items: []Table{{FQName: orders, Kind: "table"}, {FQName: activeOrders, Kind: "view"}}, Warnings: []string{"a skipped table"}},
		columns: List[TableColumn]{Items: []TableColumn{{orders, id}, {activeOrders, id}}},
		primary: List[Key]{Items: []Key{{orders, pk}}},
		foreign: List[Key]{Items: []Key{{orders, fk}}},
	}

	snapshot, err := FetchSchema(context.Background(), db, noRows)
	if err != nil {
		t.Fatal(err)
	}

	want := SchemaSnapshot{
		Tables: []Table{
			{FQName: orders, Kind: "table", Columns: []Column{id}, Constraints: []Constraint{pk, fk}},
			{FQName: activeOrders, Kind: "view", Columns: []Column{id}},
		},
		Warnings: []string{"a skipped table"},
	}
	if !reflect.DeepEqual(snapshot, want) {
		t.Fatalf("snapshot = %+v", snapshot)
	}

	encoded, err := jsonkit.Marshal(snapshot)
	// A table without keys still sends its constraints, as [].
	if err != nil || !strings.Contains(string(encoded), `"constraints":[]`) || !strings.Contains(string(encoded), `"catalog":"ANALYTICS"`) {
		t.Fatalf("wire = %s, %v", encoded, err)
	}
}

// A database without keys, as ClickHouse has no foreign keys, fetches none.
func TestFetchSchemaOfADatabaseWithoutKeys(t *testing.T) {
	db := fake{
		tables:  List[Table]{Items: []Table{{FQName: orders, Kind: "table"}}},
		columns: List[TableColumn]{Items: []TableColumn{{orders, id}}},
	}

	snapshot, err := FetchSchema(context.Background(), db, noRows)
	if err != nil || !reflect.DeepEqual(snapshot.Tables, []Table{{FQName: orders, Kind: "table", Columns: []Column{id}}}) {
		t.Fatalf("snapshot = %+v, %v", snapshot, err)
	}
}

func TestFetchSchemaSkipsItemsOfAnUnreadTable(t *testing.T) {
	db := fake{
		tables:  List[Table]{Items: []Table{{FQName: orders, Kind: "table"}}},
		columns: List[TableColumn]{Items: []TableColumn{{orders, id}, {newOrders, id}}},
		primary: List[Key]{Items: []Key{{newOrders, pk}}},
		foreign: List[Key]{Items: []Key{{newOrders, fk}}},
	}

	snapshot, err := FetchSchema(context.Background(), db, noRows)
	if err != nil {
		t.Fatal(err)
	}

	if len(snapshot.Tables) != 1 || len(snapshot.Tables[0].Columns) != 1 || len(snapshot.Tables[0].Constraints) != 0 {
		t.Fatalf("tables = %+v", snapshot.Tables)
	}
	want := []string{
		`Skipped column "PUBLIC.NEW_ORDERS.ID" because its table was not among the tables read. If the table was created during ingest, run ingest again.`,
		`Skipped primary key "PUBLIC.NEW_ORDERS.ID" because its table was not among the tables read. If the table was created during ingest, run ingest again.`,
		`Skipped foreign key "PUBLIC.NEW_ORDERS.CUSTOMER_ID" because its table was not among the tables read. If the table was created during ingest, run ingest again.`,
	}
	if !reflect.DeepEqual(snapshot.Warnings, want) {
		t.Fatalf("warnings = %q", snapshot.Warnings)
	}
}

func TestFetchSchemaFailsWhenAPartFails(t *testing.T) {
	want := errors.New("query failed")
	for _, part := range []string{"tables", "columns", "primary keys", "foreign keys"} {
		db := fake{tables: List[Table]{Items: []Table{{FQName: orders, Kind: "table"}}}, failing: part, err: want}
		if snapshot, err := FetchSchema(context.Background(), db, noRows); !errors.Is(err, want) || len(snapshot.Tables) != 0 {
			t.Errorf("%s: snapshot = %+v, err = %v", part, snapshot, err)
		}
	}
}
