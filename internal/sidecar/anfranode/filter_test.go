package anfranode

import (
	"testing"

	"github.com/holistics/anfra/shared/jsonkit"
)

// Each form is sent as it is: a filter on a field with its values even when
// empty, and an or filter with or alone, since anfra-node refuses any other
// key beside it.
func TestQueryFilterRoundTrips(t *testing.T) {
	for _, wire := range []string{
		`{"field":"users.region","operator":"is_null","values":[]}`,
		`{"field":"orders.amount","operator":"greater_than","values":["10"],"aggregation":"sum"}`,
		`{"or":[{"filters":[{"field":"users.region","operator":"is","values":["APAC"]},{"field":"users.region","operator":"is_null","values":[]}]}]}`,
	} {
		var f QueryFilter
		if err := jsonkit.Unmarshal([]byte(wire), &f); err != nil {
			t.Fatalf("%s: %v", wire, err)
		}
		got, err := jsonkit.Marshal(f)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != wire {
			t.Errorf("got %s\nwant %s", got, wire)
		}
	}
}

func TestQueryFilterRefusesAKeyBesideOr(t *testing.T) {
	var f QueryFilter
	if err := jsonkit.Unmarshal([]byte(`{"or":[{"filters":[]}],"field":"users.region"}`), &f); err == nil {
		t.Errorf("decoded %+v, want an error", f)
	}
}
