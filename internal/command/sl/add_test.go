package sl

import (
	"testing"

	"github.com/holistics/anfra/shared/apperr"
)

func TestAddValidatesBeforeStartingNode(t *testing.T) {
	for input, field := range map[string]string{
		`{}`:                               "tables",
		`{"tables":[],"data_source":"pg"}`: "tables",
		`{"tables":["a"," "],"data_source":"pg"}`:        "tables[1]",
		`{"tables":["public.orders"]}`:                   "data_source",
		`{"tables":["public.orders"],"data_source":" "}`: "data_source",
	} {
		err := Add.Check([]byte(input))
		if details, ok := apperr.DetailsOf(err, apperr.ValidationFailed); !ok || len(details.Violations) != 1 || details.Violations[0].Field != field {
			t.Errorf("%s: %v, want a violation of %s", input, err, field)
		}
		if needs := Add.Needs([]byte(input)); needs.Node || needs.CanalQuery {
			t.Errorf("invalid input starts sidecars: %s", input)
		}
	}

	input := []byte(`{"tables":["Sales.Orders","Sales.Customers"],"data_source":"pg"}`)
	if err := Add.Check(input); err != nil {
		t.Fatal(err)
	}
	if needs := Add.Needs(input); !needs.Node || needs.CanalQuery {
		t.Fatalf("needs = %+v", needs)
	}
}
