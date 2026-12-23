package warehouse

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/jsonkit"
)

// tablesOnly is a warehouse that declares no keys, as ClickHouse.
type tablesOnly struct {
	tables  List[Table]
	columns List[TableColumn]
	err     error
}

func (c tablesOnly) Tables(context.Context) (List[Table], error)        { return c.tables, nil }
func (c tablesOnly) Columns(context.Context) (List[TableColumn], error) { return c.columns, c.err }

// withKeys is a warehouse that declares both kinds of key.
type withKeys struct {
	tablesOnly
	primary, foreign List[Key]
	keysErr          error
}

func (c withKeys) PrimaryKeys(context.Context) (List[Key], error) { return c.primary, nil }
func (c withKeys) ForeignKeys(context.Context) (List[Key], error) { return c.foreign, c.keysErr }

var (
	orders       = FQName{Catalog: "ANALYTICS", Schema: "PUBLIC", Name: "ORDERS"}
	activeOrders = FQName{Catalog: "ANALYTICS", Schema: "PUBLIC", Name: "ACTIVE_ORDERS"}
	newOrders    = FQName{Catalog: "ANALYTICS", Schema: "PUBLIC", Name: "NEW_ORDERS"}
	id           = Column{Name: "ID", DataType: "NUMBER"}
	pk           = Constraint{Column: "ID", Name: "PK", Type: "PRIMARY KEY", OrdinalPosition: 1}
	fk           = Constraint{Column: "CUSTOMER_ID", Name: "FK", Type: "FOREIGN KEY", OrdinalPosition: 1, References: &ColumnRef{Table: FQName{Schema: "CRM", Name: "CUSTOMERS"}, Column: "ID"}}
)

func TestReadSnapshotGivesEachTableItsColumnsAndKeys(t *testing.T) {
	c := withKeys{
		tablesOnly: tablesOnly{
			tables:  List[Table]{Items: []Table{{FQName: orders, Kind: "table"}, {FQName: activeOrders, Kind: "view"}}, Warnings: []string{"a skipped table"}},
			columns: List[TableColumn]{Items: []TableColumn{{orders, id}, {activeOrders, id}}},
		},
		primary: List[Key]{Items: []Key{{orders, pk}}},
		foreign: List[Key]{Items: []Key{{orders, fk}}},
	}

	snapshot, err := ReadSnapshot(context.Background(), c)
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

func TestReadSnapshotOfAWarehouseWithoutKeys(t *testing.T) {
	c := tablesOnly{
		tables:  List[Table]{Items: []Table{{FQName: orders, Kind: "table"}}},
		columns: List[TableColumn]{Items: []TableColumn{{orders, id}}},
	}

	snapshot, err := ReadSnapshot(context.Background(), c)
	if err != nil || !reflect.DeepEqual(snapshot.Tables, []Table{{FQName: orders, Kind: "table", Columns: []Column{id}}}) {
		t.Fatalf("snapshot = %+v, %v", snapshot, err)
	}
}

func TestReadSnapshotSkipsItemsOfAnUnreadTable(t *testing.T) {
	c := withKeys{
		tablesOnly: tablesOnly{
			tables:  List[Table]{Items: []Table{{FQName: orders, Kind: "table"}}},
			columns: List[TableColumn]{Items: []TableColumn{{orders, id}, {newOrders, id}}},
		},
		primary: List[Key]{Items: []Key{{newOrders, pk}}},
		foreign: List[Key]{Items: []Key{{newOrders, fk}}},
	}

	snapshot, err := ReadSnapshot(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}

	if len(snapshot.Tables) != 1 || len(snapshot.Tables[0].Columns) != 1 || len(snapshot.Tables[0].Constraints) != 0 {
		t.Fatalf("tables = %+v", snapshot.Tables)
	}
	want := []string{
		`Skipped column "PUBLIC.NEW_ORDERS.ID" because its table was not among the tables read. If the table was created during ingest, run ingest again.`,
		`Skipped PRIMARY KEY "PUBLIC.NEW_ORDERS.ID" because its table was not among the tables read. If the table was created during ingest, run ingest again.`,
		`Skipped FOREIGN KEY "PUBLIC.NEW_ORDERS.CUSTOMER_ID" because its table was not among the tables read. If the table was created during ingest, run ingest again.`,
	}
	if !reflect.DeepEqual(snapshot.Warnings, want) {
		t.Fatalf("warnings = %q", snapshot.Warnings)
	}
}

func TestReadSnapshotFailsWhenAMethodFails(t *testing.T) {
	want := errors.New("query failed")
	table := List[Table]{Items: []Table{{FQName: orders, Kind: "table"}}}

	for name, c := range map[string]Connector{
		"columns": tablesOnly{tables: table, err: want},
		"keys":    withKeys{tablesOnly: tablesOnly{tables: table}, keysErr: want},
	} {
		if snapshot, err := ReadSnapshot(context.Background(), c); !errors.Is(err, want) || len(snapshot.Tables) != 0 {
			t.Errorf("%s: snapshot = %+v, err = %v", name, snapshot, err)
		}
	}
}
