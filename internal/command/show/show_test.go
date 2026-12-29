package show

import (
	"errors"
	"testing"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/jsonkit"
)

// anfra-node refusing what to show lands on the arg at fault; anything else
// stays as it is.
func TestRefused(t *testing.T) {
	refusal := func(path, msg string) error {
		data, _ := jsonkit.Marshal(map[string]string{"code": anfranode.InvalidInput, "path": path})
		return &anfranode.RPCError{Method: "aml.show", Code: anfranode.RPCInvalidParams, Message: msg, Data: data}
	}
	for _, tc := range []struct {
		name string
		err  error
		want *apperr.Violation
	}{
		{"an fqn found nothing at", refusal("fqn", `No dataset "x" in the repo.`),
			&apperr.Violation{Field: "fqn", Code: "invalid", Message: `No dataset "x" in the repo.`}},
		{"a type not shown", refusal("type", "Showing a aml.model isn't supported yet; only aml.dataset."),
			&apperr.Violation{Field: "type", Code: "invalid", Message: "Showing a aml.model isn't supported yet; only aml.dataset."}},
		{"a detail not known", refusal("detail", `detail is "full" or "index", not "outline".`),
			&apperr.Violation{Field: "detail", Code: "invalid", Message: `detail is "full" or "index", not "outline".`}},
		{"digests of one dataset", refusal("digests", "digests are only for the whole repo."),
			&apperr.Violation{Field: "digests", Code: "invalid", Message: "digests are only for the whole repo."}},
		{"another path", refusal("dataSources", "bad"), nil},
		{"invalid params with no path", &anfranode.RPCError{Code: anfranode.RPCInvalidParams, Message: "bad"}, nil},
		{"not an RPC error", errors.New("boom"), nil},
		{"no error", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := refused(tc.err)
			switch {
			case tc.want == nil && ok:
				t.Errorf("got %+v, want it left as it is", got)
			case tc.want != nil && (!ok || got != *tc.want):
				t.Errorf("got %+v (%v), want %+v", got, ok, *tc.want)
			}
		})
	}
}

// A ShowObject travels as the object it holds, tagged by kind, both ways; a
// kind this anfra does not know is refused rather than dropped.
func TestShowObjectJSON(t *testing.T) {
	for _, raw := range []string{
		`{"kind":"repo","datasets":[{"kind":"dataset","fqn":"sales","name":"sales"}]}`,
		`{"kind":"dataset","fqn":"sales","name":"sales","models":[{"fqn":"orders","name":"orders","fields":[]}]}`,
		// At the index detail: the repo with its models, and a dataset, each with where it's defined.
		`{"kind":"repo","datasets":[{"kind":"dataset","fqn":"sales","name":"sales","location":{"file":"datasets/sales.dataset.aml"}}],` +
			`"models":[{"kind":"model","fqn":"orders","name":"orders","location":{"file":"models/orders.model.aml"}}]}`,
		`{"kind":"dataset","fqn":"sales","name":"sales","location":{"file":"datasets/sales.dataset.aml"}}`,
		// With digests: a resource with what it reads data from, and a file.
		`{"kind":"repo","datasets":[],"digests":{"version":"1-9.12.2","resources":[` +
			`{"kind":"dataset","id":"sales","path":"datasets/sales.dataset.aml","contents":{"rest":"a1"},"runtimeDeps":[{"kind":"data_source","id":"demo","usage":"c1"}]}],` +
			`"files":[{"path":"lib/regions.aml","rest":"e1"}]}}`,
	} {
		var o anfranode.ShowObject
		if err := jsonkit.Unmarshal([]byte(raw), &o); err != nil {
			t.Fatal(err)
		}
		back, err := jsonkit.Marshal(o)
		if err != nil || string(back) != raw {
			t.Errorf("round trip: %s, %v; want %s", back, err, raw)
		}
	}
	var o anfranode.ShowObject
	if err := jsonkit.Unmarshal([]byte(`{"kind":"model","fqn":"orders"}`), &o); err == nil {
		t.Error("an unknown kind was accepted")
	}
}
