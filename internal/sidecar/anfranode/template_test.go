package anfranode_test

import (
	"context"
	"encoding/json/jsontext"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/jsonkit"
)

// stubNode answers every call with result, and records the last request's params.
func stubNode(t *testing.T, result string) (*anfranode.Client, *jsontext.Value) {
	t.Helper()
	var params jsontext.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Params jsontext.Value `json:"params"`
		}
		if err := jsonkit.Unmarshal(body, &req); err != nil {
			t.Errorf("request: %v", err)
		}
		params = req.Params
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":` + result + `}`))
	}))
	t.Cleanup(srv.Close)
	return anfranode.NewClientHTTP(srv.URL), &params
}

// anfra-node reads "holes", even empty, as fragment mode, and reads its absence as
// a whole query. A fragment without holes must still send an array.
func TestAQLReferencesModeOnTheWire(t *testing.T) {
	c, params := stubNode(t, `{"references":[],"problems":[]}`)
	ctx := context.Background()

	for name, holes := range map[string][]anfranode.Span{"nil": nil, "empty": {}} {
		if _, err := c.AQLFragmentReferences(ctx, anfranode.AQLFragmentRequest{AQL: "a.b", Holes: holes}); err != nil {
			t.Fatal(err)
		}
		if got := string(*params); !strings.Contains(got, `"holes":[]`) {
			t.Errorf("fragment with %s holes sent %s, want \"holes\":[]", name, got)
		}
	}

	if _, err := c.AQLFragmentReferences(ctx, anfranode.AQLFragmentRequest{AQL: "a.b ${x}", Holes: []anfranode.Span{{Start: 4, End: 8}}}); err != nil {
		t.Fatal(err)
	}
	if got := string(*params); !strings.Contains(got, `"holes":[{"start":4,"end":8}]`) {
		t.Errorf("holes sent as %s", got)
	}

	if _, err := c.AQLReferences(ctx, anfranode.AQLQueryRequest{AQL: "a.b"}); err != nil {
		t.Fatal(err)
	}
	if got := string(*params); strings.Contains(got, "holes") || strings.Contains(got, "options") {
		t.Errorf("whole query sent %s, want neither holes nor options", got)
	}

	off := false
	if _, err := c.AQLReferences(ctx, anfranode.AQLQueryRequest{AQL: "a.b", Options: anfranode.AQLReferencesOptions{UseV2Compiler: &off}}); err != nil {
		t.Fatal(err)
	}
	if got := string(*params); !strings.Contains(got, `"useV2Compiler":false`) {
		t.Errorf("options sent as %s", got)
	}
}

func TestAQLReferencesResultSplitsKinds(t *testing.T) {
	c, _ := stubNode(t, `{"references":[
		{"kind":"field","model":"orders","name":"status","span":{"start":0,"end":13}},
		{"kind":"literal","value":"'x'","field":"orders.status","span":{"start":17,"end":20}},
		{"kind":"field","name":"revenue","span":{"start":22,"end":29}}
	],"problems":[{"code":"global_module","message":"m","line":1,"column":2}]}`)
	res, err := c.AQLReferences(context.Background(), anfranode.AQLQueryRequest{AQL: "x"})
	if err != nil {
		t.Fatal(err)
	}
	wantFields := []anfranode.FieldReference{
		{Model: "orders", Name: "status", Span: anfranode.Span{Start: 0, End: 13}},
		{Name: "revenue", Span: anfranode.Span{Start: 22, End: 29}},
	}
	if !slices.Equal(res.Fields, wantFields) {
		t.Errorf("fields = %+v", res.Fields)
	}
	if want := (anfranode.LiteralReference{Value: "'x'", Field: "orders.status", Span: anfranode.Span{Start: 17, End: 20}}); !slices.Equal(res.Literals, []anfranode.LiteralReference{want}) {
		t.Errorf("literals = %+v", res.Literals)
	}
	if len(res.Problems) != 1 || res.Problems[0].Code != anfranode.ProblemGlobalModule || res.Problems[0].Column != 2 {
		t.Errorf("problems = %+v", res.Problems)
	}
}

func TestAppExtractDistinguishesNameAbsentFromEmpty(t *testing.T) {
	c, _ := stubNode(t, `{"calls":[
		{"method":"createQuery","name":"","line":1,"args":[]},
		{"method":"createFilter","line":2,"args":[]}
	],"fragments":[],"datasets":[],"raws":[],"strict":false,"problems":[]}`)
	res, err := c.AppExtract(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Calls[0].Name == nil || *res.Calls[0].Name != "" {
		t.Errorf("an empty literal name is %v, want a pointer to \"\"", res.Calls[0].Name)
	}
	if res.Calls[1].Name != nil {
		t.Errorf("a missing name is %v, want nil", res.Calls[1].Name)
	}
}

func TestSpan(t *testing.T) {
	s := anfranode.Span{Start: 2, End: 5}
	if got := s.Of("abcdefg"); got != "cde" || s.Len() != 3 {
		t.Errorf("Of = %q, Len = %d", got, s.Len())
	}
	if got := s.Shifted(10).Shifted(-10); got != s {
		t.Errorf("Shifted round trip = %+v", got)
	}
}
