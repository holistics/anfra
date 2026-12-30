package sl

import (
	"testing"

	"github.com/holistics/anfra/shared/apperr"
)

func TestUpdateValidatesBeforeStartingNode(t *testing.T) {
	for input, field := range map[string]string{
		`{}`:                        "models",
		`{"models":[]}`:             "models",
		`{"models":["orders"," "]}`: "models[1]",
	} {
		err := Update.Check([]byte(input))
		if details, ok := apperr.DetailsOf(err, apperr.ValidationFailed); !ok || len(details.Violations) != 1 || details.Violations[0].Field != field {
			t.Errorf("%s: %v, want a violation of %s", input, err, field)
		}
		if needs := Update.Needs([]byte(input)); needs.Node || needs.CanalQuery {
			t.Errorf("invalid input starts sidecars: %s", input)
		}
	}

	input := []byte(`{"models":["sales.orders","sales::customers"]}`)
	if err := Update.Check(input); err != nil {
		t.Fatal(err)
	}
	if needs := Update.Needs(input); !needs.Node || needs.CanalQuery {
		t.Fatalf("needs = %+v", needs)
	}
}

func TestResultMessage(t *testing.T) {
	for _, tc := range []struct {
		written, upToDate int
		want              string
	}{
		{1, 0, "Wrote 1 model."},
		{2, 0, "Wrote 2 models."},
		{0, 1, "1 model is up to date."},
		{0, 3, "3 models are up to date."},
		{2, 1, "Wrote 2 models. 1 model is up to date."},
	} {
		if got := message(tc.written, tc.upToDate); got != tc.want {
			t.Errorf("message(%d, %d) = %q, want %q", tc.written, tc.upToDate, got, tc.want)
		}
	}
}
