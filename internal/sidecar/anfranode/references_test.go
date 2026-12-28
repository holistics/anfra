package anfranode_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/sidecartest"
)

// Against the anfra-node ANFRA_NODE_BIN names, which make ci-sidecars sets to the release
// manifest.yml pins.
func TestAQLReferences(t *testing.T) {
	c := startNode(t)

	type name struct{ model, name, text string }
	type literal struct{ field, value, text string }
	type definition struct {
		kind               anfranode.AQLDefinitionKind
		model, name, field string
		text               string
	}
	cases := []struct {
		name        string
		aql         string
		options     *anfranode.AQLReferencesOptions
		names       []name
		literals    []literal
		definitions []definition
		problems    []anfranode.AQLReferencesProblemCode
	}{
		{
			name:  "a model piped to a metric",
			aql:   "orders | sum(orders.amount)",
			names: []name{{"", "orders", "orders"}, {"orders", "amount", "orders.amount"}},
		},
		{
			name: "a model filtered by a compared value",
			aql:  "orders | filter(orders.status == 'paid') | count(orders.id)",
			names: []name{
				{"", "orders", "orders"},
				{"orders", "status", "orders.status"},
				{"orders", "id", "orders.id"},
			},
			literals: []literal{{"orders.status", "paid", "'paid'"}},
		},
		{
			name: "text outside ASCII, before and inside the spans",
			aql:  "// Zürich ✓ 🚲\norders | filter(orders.city in ['Zürich', '🚲 東京']) | count(orders.id)",
			names: []name{
				{"", "orders", "orders"},
				{"orders", "city", "orders.city"},
				{"orders", "id", "orders.id"},
			},
			literals: []literal{{"orders.city", "Zürich", "'Zürich'"}, {"orders.city", "🚲 東京", "'🚲 東京'"}},
		},
		{
			name: "names the query defines",
			aql: "const k = 2;\nmetric big = sum(orders.amount) * k;\ndimension orders.tier = orders.status;\n" +
				"function twice(x) = x * 2;\nexplore { dimensions { orders.tier } measures { revenue: revenue, big } }",
			names: []name{
				{"orders", "amount", "orders.amount"},
				{"", "orders", "orders"},
				{"orders", "status", "orders.status"},
				{"", "orders", "orders"},
				{"", "revenue", "revenue"},
			},
			definitions: []definition{
				{anfranode.DefinedConst, "", "k", "", "k"},
				{anfranode.DefinedMetric, "", "big", "", "big"},
				{anfranode.DefinedDimension, "orders", "tier", "orders.status", "tier"},
				{anfranode.DefinedFunction, "", "twice", "", "twice"},
				{anfranode.DefinedParameter, "", "x", "", "x"},
				{anfranode.DefinedColumn, "", "revenue", "revenue", "revenue"},
			},
		},
		{
			name: "an alias a later measure names, read from the dataset by v2",
			aql:  "explore { measures { total: sum(orders.amount), half: total / 2 } }",
			names: []name{
				{"orders", "amount", "orders.amount"},
				{"", "total", "total"},
			},
			definitions: []definition{
				{anfranode.DefinedColumn, "", "total", "", "total"},
				{anfranode.DefinedColumn, "", "half", "", "half"},
			},
		},
		{
			name:    "an alias a later measure names, the query's own by v1",
			aql:     "explore { measures { total: sum(orders.amount), half: total / 2 } }",
			options: &anfranode.AQLReferencesOptions{UseV2Compiler: false},
			names:   []name{{"orders", "amount", "orders.amount"}},
			definitions: []definition{
				{anfranode.DefinedColumn, "", "total", "", "total"},
				{anfranode.DefinedColumn, "", "half", "", "half"},
			},
		},
		{
			name:  "a const of a name the query also reads from the dataset",
			aql:   "const revenue = 5;\nexplore { measures { a: orders.revenue, b: order_count * revenue } }",
			names: []name{{"orders", "revenue", "orders.revenue"}, {"", "order_count", "order_count"}},
			definitions: []definition{
				{anfranode.DefinedConst, "", "revenue", "", "revenue"},
				{anfranode.DefinedColumn, "", "a", "orders.revenue", "a"},
				{anfranode.DefinedColumn, "", "b", "", "b"},
			},
			problems: []anfranode.AQLReferencesProblemCode{anfranode.ProblemAmbiguousName},
		},
		{
			name:     "a name of the global module",
			aql:      "::revenue",
			problems: []anfranode.AQLReferencesProblemCode{anfranode.ProblemGlobalModule},
		},
		{
			name:     "a query that doesn't parse",
			aql:      "explore { dimensions {",
			problems: []anfranode.AQLReferencesProblemCode{anfranode.ProblemParseError},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := c.AQLReferences(context.Background(), anfranode.AQLReferencesRequest{AQL: tc.aql, Options: tc.options})
			if err != nil {
				t.Fatal(err)
			}
			text := func(s anfranode.Span) string { return tc.aql[s.Start:s.End] }
			var names []name
			for _, n := range res.Names {
				names = append(names, name{n.Model, n.Name, text(n.Span)})
			}
			var literals []literal
			for _, l := range res.Literals {
				literals = append(literals, literal{l.Field, l.Value, text(l.Span)})
			}
			var definitions []definition
			for _, d := range res.Definitions {
				definitions = append(definitions, definition{d.Kind, d.Model, d.Name, d.Field, text(d.Span)})
			}
			var problems []anfranode.AQLReferencesProblemCode
			for _, p := range res.Problems {
				if p.Message == "" || p.Line < 1 || p.Column < 1 {
					t.Errorf("problem without a message or a position: %+v", p)
				}
				problems = append(problems, p.Code)
			}
			if !slices.Equal(names, tc.names) {
				t.Errorf("names = %+v\nwant    %+v", names, tc.names)
			}
			if !slices.Equal(literals, tc.literals) {
				t.Errorf("literals = %+v\nwant       %+v", literals, tc.literals)
			}
			if !slices.Equal(definitions, tc.definitions) {
				t.Errorf("definitions = %+v\nwant          %+v", definitions, tc.definitions)
			}
			if !slices.Equal(problems, tc.problems) {
				t.Errorf("problems = %+v, want %v", res.Problems, tc.problems)
			}
		})
	}
}

func startNode(t *testing.T) *anfranode.Client {
	t.Helper()
	sidecartest.NeedNode(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	node := anfranode.New(sidecar.Config{RepoID: "references"}, anfranode.Config{CompileCachePath: t.TempDir()})
	if err := node.Start(ctx); err != nil {
		t.Fatalf("start anfra-node: %v", err)
	}
	t.Cleanup(func() { node.Close(context.Background()) })
	return node.Client()
}

func TestAQLReferencesRefusesInvalidUTF8(t *testing.T) {
	c := stubNode(t, `{"references":[],"definitions":[],"problems":[]}`)
	_, err := c.AQLReferences(context.Background(), anfranode.AQLReferencesRequest{AQL: "orders | filter(orders.city == 'Z\xfcrich')"})
	if err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Errorf("error = %v, want one that names UTF-8", err)
	}
}

func TestAQLReferencesRefusesAnUnknownKind(t *testing.T) {
	c := stubNode(t, `{"references":[{"kind":"model","name":"orders","span":{"start":0,"end":6}}],"definitions":[],"problems":[]}`)
	_, err := c.AQLReferences(context.Background(), anfranode.AQLReferencesRequest{AQL: "orders"})
	if err == nil || !strings.Contains(err.Error(), `"model"`) {
		t.Errorf("error = %v, want one that names the kind", err)
	}
}

// stubNode answers every call with result.
func stubNode(t *testing.T, result string) *anfranode.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":` + result + `}`))
	}))
	t.Cleanup(srv.Close)
	return anfranode.NewClientHTTP(srv.URL)
}
