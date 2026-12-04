package anfranode_test

import (
	"cmp"
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/anfranode/anfranodetest"
)

// replacement is a span of an app's HTML and the text that takes its place.
type replacement struct {
	span anfranode.Span
	text string
}

// splice is html with each replacement made. The spans must not overlap.
func splice(t *testing.T, html string, rs []replacement) string {
	t.Helper()
	slices.SortFunc(rs, func(a, b replacement) int { return cmp.Compare(a.span.Start, b.span.Start) })
	var out strings.Builder
	at := 0
	for _, r := range rs {
		if r.span.Start < at {
			t.Fatalf("span %+v overlaps the one before it", r.span)
		}
		out.WriteString(html[at:r.span.Start])
		out.WriteString(r.text)
		at = r.span.End
	}
	out.WriteString(html[at:])
	return out.String()
}

// fragmentReferences lists a fragment's references as the mapper does: the
// fragment's text is the HTML at its span, its holes are rebased onto that
// text, and each reference's span is rebased back onto the HTML.
func fragmentReferences(ctx context.Context, t *testing.T, c *anfranode.Client, html string, f anfranode.ExtractedFragment) anfranode.AQLReferencesResult {
	t.Helper()
	res, err := c.AQLFragmentReferences(ctx, anfranode.AQLFragmentRequest{AQL: f.Span.Of(html), Holes: f.HoleSpans()})
	if err != nil {
		t.Fatalf("fragment at line %d: %v", f.Line, err)
	}
	for i := range res.Fields {
		res.Fields[i].Span = res.Fields[i].Span.Shifted(f.Span.Start)
	}
	for i := range res.Literals {
		res.Literals[i].Span = res.Literals[i].Span.Shifted(f.Span.Start)
	}
	return res
}

// The template calls against a real anfra-node that has them, which the release manifest.yml pins
// may not yet:
//
//	ANFRA_NODE_BIN=<anfra-node built from its branch> go test ./internal/sidecar/anfranode -run TestTemplateCalls
//
// Without it they are skipped.
func TestTemplateCallsStrictApp(t *testing.T) {
	c := anfranodetest.Start(t)
	ctx := context.Background()
	raw, err := os.ReadFile("testdata/strict-app.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(raw)

	app, err := c.AppExtract(ctx, html)
	if err != nil {
		t.Fatal(err)
	}

	if !app.Strict {
		t.Error("strict: createApp has strict: true")
	}
	var handles []string
	for _, d := range app.Datasets {
		handles = append(handles, d.Span.Of(html))
	}
	if !slices.Equal(handles, []string{"ecommerce", "inventory"}) {
		t.Errorf("dataset handles = %v", handles)
	}
	if len(app.Raws) != 1 || !strings.HasPrefix(app.Raws[0].Span.Of(html), "aql.raw(") {
		t.Errorf("raws = %+v", app.Raws)
	}
	if len(app.Problems) != 0 {
		t.Errorf("a strict app built from handles and fragments has problems: %+v", app.Problems)
	}

	// Each fragment by its own text: the references it lists, and its holes' kinds.
	type want struct {
		text   string
		fields []string
		holes  []anfranode.HoleKind
	}
	wants := []want{
		{"sum(ecommerce_orders.total)", []string{"ecommerce_orders.total"}, nil},
		{"ecommerce_orders.status", []string{"ecommerce_orders.status"}, nil},
		{"ecommerce_orders.placed_at | month()", []string{"ecommerce_orders.placed_at"}, nil},
		{"${REVENUE}, n: count(ecommerce_orders.id)", []string{"ecommerce_orders.id"}, []anfranode.HoleKind{anfranode.HoleOther}},
		{"ecommerce_orders | where(${cond})", []string{"ecommerce_orders"}, []anfranode.HoleKind{anfranode.HoleOther}},
		{"ecommerce_orders.status == ${DONE}", []string{"ecommerce_orders.status"}, []anfranode.HoleKind{anfranode.HoleConstString}},
		{"ecommerce_orders.status == ${'shipped'}", []string{"ecommerce_orders.status"}, []anfranode.HoleKind{anfranode.HoleStringLiteral}},
		{"${done} and ecommerce_orders.total > ${MIN}", []string{"ecommerce_orders.total"}, []anfranode.HoleKind{anfranode.HoleOther, anfranode.HoleOther}},
		{"stock.sku", []string{"stock.sku"}, nil},
	}
	if len(app.Fragments) != len(wants) {
		t.Fatalf("%d fragments, want %d", len(app.Fragments), len(wants))
	}
	var rs []replacement
	for _, d := range app.Datasets {
		rs = append(rs, replacement{d.Span, d.Span.Of(html)})
	}
	var all []anfranode.FieldReference
	for i, f := range app.Fragments {
		w := wants[i]
		if f.Span.Of(html) != w.text {
			t.Errorf("fragment %d text = %q, want %q", i, f.Span.Of(html), w.text)
		}
		if len(f.Chunks) != len(f.Holes)+1 {
			t.Errorf("fragment %d: %d chunks for %d holes", i, len(f.Chunks), len(f.Holes))
		}
		var kinds []anfranode.HoleKind
		for _, h := range f.Holes {
			kinds = append(kinds, h.Kind)
			if !strings.HasPrefix(h.Span.Of(html), "${") || !strings.HasSuffix(h.Span.Of(html), "}") {
				t.Errorf("fragment %d: hole %q is not a ${...}", i, h.Span.Of(html))
			}
		}
		if !slices.Equal(kinds, w.holes) {
			t.Errorf("fragment %d hole kinds = %v, want %v", i, kinds, w.holes)
		}

		res := fragmentReferences(ctx, t, c, html, f)
		if len(res.Problems) != 0 || len(res.Literals) != 0 {
			t.Errorf("fragment %d: problems %+v, literals %+v", i, res.Problems, res.Literals)
		}
		var names []string
		for _, r := range res.Fields {
			names = append(names, r.Span.Of(html))
			if r.Model != "" && r.Model+"."+r.Name != r.Span.Of(html) {
				t.Errorf("fragment %d: %s.%s spans %q in the HTML", i, r.Model, r.Name, r.Span.Of(html))
			}
			rs = append(rs, replacement{r.Span, r.Span.Of(html)})
		}
		if !slices.Equal(names, w.fields) {
			t.Errorf("fragment %d fields = %v, want %v", i, names, w.fields)
		}
		all = append(all, res.Fields...)
	}

	// Splicing every span with its own text gives the app back, byte for byte.
	if got := splice(t, html, slices.Clone(rs)); got != html {
		t.Error("splicing each span with its own text changed the app")
	}

	// A real rewrite: each dataset and model name mapped to the user's. The
	// result is an app the same calls read again, with nothing of the template's.
	rs = rs[:0]
	for _, d := range app.Datasets {
		rs = append(rs, replacement{d.Span, map[string]string{"ecommerce": "sales", "inventory": "warehouse"}[d.Span.Of(html)]})
	}
	models := strings.NewReplacer("ecommerce_orders", "sales_orders", "stock", "sales_stock")
	for _, r := range all {
		rs = append(rs, replacement{r.Span, models.Replace(r.Span.Of(html))})
	}
	rewritten := splice(t, html, rs)
	if strings.Contains(rewritten, "ecommerce") || strings.Contains(rewritten, "inventory") {
		t.Errorf("template names left after the rewrite:\n%s", rewritten)
	}
	again, err := c.AppExtract(ctx, rewritten)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Fragments) != len(app.Fragments) || len(again.Datasets) != 2 || !again.Strict || len(again.Problems) != len(app.Problems) {
		t.Errorf("the rewritten app reads differently: %+v", again)
	}
}

func TestTemplateCallsFragmentCases(t *testing.T) {
	c := anfranodetest.Start(t)
	ctx := context.Background()
	hole := func(text string) []anfranode.Span {
		var spans []anfranode.Span
		for at := 0; ; {
			i := strings.Index(text[at:], "${")
			if i < 0 {
				return spans
			}
			j := strings.Index(text[at+i:], "}")
			spans = append(spans, anfranode.Span{at + i, at + i + j + 1})
			at += i + j + 1
		}
	}
	cases := []struct {
		name     string
		aql      string
		fields   []string
		literals []string
		problems []anfranode.AQLReferencesProblemCode
	}{
		{"measure list", "sum(o.total), n: count(o.id)", []string{"o.total", "o.id"}, nil, nil},
		{"condition", "o.status == ${k} and o.total > ${n}", []string{"o.status", "o.total"}, nil, nil},
		{"literal next to a field", "o.status in ['a', 'b']", []string{"o.status"}, []string{"'a'", "'b'"}, nil},
		{"hole inside a quoted string", "o.status == 'a${k}b'", []string{"o.status"}, nil, []anfranode.AQLReferencesProblemCode{anfranode.ProblemMisplacedHole}},
		{"hole as a model name", "${m}.status", nil, nil, []anfranode.AQLReferencesProblemCode{anfranode.ProblemHoleInName}},
		{"unparsable", "dimensions {{ )", nil, nil, []anfranode.AQLReferencesProblemCode{anfranode.ProblemUnparsableFragment}},
		{"no holes", "o.id", []string{"o.id"}, nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := c.AQLFragmentReferences(ctx, anfranode.AQLFragmentRequest{AQL: tc.aql, Holes: hole(tc.aql)})
			if err != nil {
				t.Fatal(err)
			}
			var fields, literals []string
			for _, r := range res.Fields {
				fields = append(fields, r.Span.Of(tc.aql))
			}
			for _, r := range res.Literals {
				literals = append(literals, r.Span.Of(tc.aql))
			}
			var problems []anfranode.AQLReferencesProblemCode
			for _, p := range res.Problems {
				problems = append(problems, p.Code)
			}
			if !slices.Equal(fields, tc.fields) || !slices.Equal(literals, tc.literals) || !slices.Equal(problems, tc.problems) {
				t.Errorf("fields %v, literals %v, problems %v; want %v, %v, %v", fields, literals, problems, tc.fields, tc.literals, tc.problems)
			}
		})
	}
}

func TestTemplateCallsWholeQuery(t *testing.T) {
	c := anfranodetest.Start(t)
	aql := "orders.status == 'completed' and ::revenue > 1"
	res, err := c.AQLReferences(context.Background(), anfranode.AQLQueryRequest{AQL: aql})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Fields) != 1 || res.Fields[0].Span.Of(aql) != "orders.status" ||
		len(res.Literals) != 1 || res.Literals[0].Span.Of(aql) != "'completed'" || res.Literals[0].Field != "orders.status" {
		t.Errorf("references = %+v", res)
	}
	if len(res.Problems) != 1 || res.Problems[0].Code != anfranode.ProblemGlobalModule {
		t.Errorf("problems = %+v", res.Problems)
	}

	res, err = c.AQLReferences(context.Background(), anfranode.AQLQueryRequest{AQL: "orders.status =="})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Problems) != 1 || res.Problems[0].Code != anfranode.ProblemParseError {
		t.Errorf("a query that does not parse: %+v", res)
	}
}

func TestTemplateCallsAppFlags(t *testing.T) {
	c := anfranodetest.Start(t)
	ctx := context.Background()
	for name, tc := range map[string]struct {
		html   string
		strict bool
	}{
		"strict true":   {"<script>Anfra.createApp({ strict: true })</script>", true},
		"strict absent": {"<script>Anfra.createApp({})</script>", false},
		"no createApp":  {"<script>Anfra.dataset('a')</script>", false},
		"strict: false": {"<script>Anfra.createApp({ strict: false })</script>", false},
		"no script":     {"<p>é</p>", false},
	} {
		res, err := c.AppExtract(ctx, tc.html)
		if err != nil {
			t.Fatal(name, err)
		}
		if res.Strict != tc.strict {
			t.Errorf("%s: strict = %v", name, res.Strict)
		}
	}

	res, err := c.AppExtract(ctx, "<script>Anfra.dataset(x); const f = Anfra.aql; </script>")
	if err != nil {
		t.Fatal(err)
	}
	var codes []anfranode.AppExtractProblemCode
	for _, p := range res.Problems {
		codes = append(codes, p.Code)
	}
	if !slices.Contains(codes, anfranode.ProblemDynamicDataset) || !slices.Contains(codes, anfranode.ProblemAliasedSDKName) {
		t.Errorf("problems = %v, want dynamic_dataset and aliased_sdk_name", codes)
	}
}

func TestTemplateCallsLiteralArgument(t *testing.T) {
	c := anfranodetest.Start(t)
	html := "<script>const app = Anfra.createApp({});\n" +
		"app.createQuery('q', { dataset: 'sales', aql: `orders | select(orders.id)` });\n" +
		"app.createFilter('f', { field: 'orders.status' });\n" +
		"app.mapControl(f, q, { field: 'orders.status' });\n" +
		"app.createQuery('ok', { dataset: Anfra.dataset('sales'), aql: Anfra.aql`orders` });</script>"
	res, err := c.AppExtract(context.Background(), html)
	if err != nil {
		t.Fatal(err)
	}
	var lines []int
	for _, p := range res.Problems {
		if p.Code != anfranode.ProblemLiteralArgument {
			t.Errorf("problem %+v, want only %s", p, anfranode.ProblemLiteralArgument)
		}
		lines = append(lines, p.Line)
	}
	if !slices.Equal(lines, []int{2, 2, 3, 4}) {
		t.Errorf("literal_argument lines = %v, want [2 2 3 4]", lines)
	}
}
