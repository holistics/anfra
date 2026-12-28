package repoformat

import (
	"slices"
	"strings"
	"testing"
)

// writtenString is a string of a definition: its path in the script, and its text as the file has it.
type writtenString struct {
	path, text string
	raw        bool
}

// The page the span test reads: its lines end in CRLF, and there is non-ASCII text, a NUL and a
// lone CR before and inside the strings, so an offset counted in anything but the file's bytes
// is off.
const spanPage = "<title>Bán hàng 😀</title>\n" +
	"<!-- <script type=\"application/anfra-app\">{}</script> \x00 -->\n" +
	"<script type=\"application/anfra-names\">\n" +
	"{ \"datasets\": { \"cửa hàng\": \"ecommerce\" }, \"models\": { \"orders\" : \"đơn_hàng\" },\n" +
	"  \"fields\": { \"revenue\": `\n    (sum(orders.amount)\n     - 1)\n  `, \"status\"\n:\n\"orders.status\", \"q\": \"a \\\"b\\\" \\u00e9\" },\n" +
	"  \"values\": { \"done\": { \"field\": \"status\", \"value\": `đã\x00\rxong\n` }, \"none\": { \"value\": \"\", \"field\": `q` } } }\n" +
	"</script>\n" +
	"<script type=\"application/anfra-app\">\n" +
	"{ \"title\": \"é\", \"queries\": {\n" +
	"    \"a\": { \"dataset\": \"sales\", \"aql\": `\n  orders | select(\"é\\n\")\n` },\n" +
	"    \"b\": { \"dataset\": `sales`, \"aql\": \"x \\\\ ` y\" } },\n" +
	"  \"filters\": { \"f\": { \"dataset\": \"sales\", \"field\": \"orders.status\",\n" +
	"    \"default\": { \"operator\": \"is\", \"values\": [1, \"mới\", true, `cũ`] },\n" +
	"    \"suggestedOptions\": [{ \"value\": \"😀\" }, { \"value\": 5 }],\n" +
	"    \"appliesTo\": { \"a\": \"orders.status\", \"b\": { \"field\": `orders.x`, \"aggregation\": \"sum\" } } } },\n" +
	"  \"dateDrills\": { \"d\": { \"appliesTo\": { \"a\": \"orders.at\" } } } }\n" +
	"</script>\n"

func crlf(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }

// checkSpans requires the span of each of want to hold its text, and content to be the same after
// each text is written back in its span.
func checkSpans(t *testing.T, content string, want []writtenString, span func(path ...string) (Span, bool)) {
	t.Helper()
	spliced := content
	var spans []Span
	for _, w := range want {
		at, ok := span(strings.Split(w.path, "/")...)
		if !ok {
			t.Errorf("%s has no span", w.path)
			continue
		}
		if got := content[at.Start:at.End]; got != w.text || at.Raw != w.raw {
			t.Errorf("%s is at %q (raw %t), want %q (raw %t)", w.path, got, at.Raw, w.text, w.raw)
		}
		spliced = spliced[:at.Start] + w.text + spliced[at.End:]
		spans = append(spans, at)
	}
	if spliced != content {
		t.Error("each string written back in its own span gives another file")
	}
	slices.SortFunc(spans, func(a, b Span) int { return a.Start - b.Start })
	for i, at := range spans[1:] {
		if at.Start < spans[i].End {
			t.Errorf("spans %+v and %+v overlap", spans[i], at)
		}
	}
}

func TestEachStringOfAnAppDeclarationHasItsSpan(t *testing.T) {
	d, issues := ReadAppDeclaration([]byte(crlf(spanPage)))
	if d == nil {
		t.Fatal(issues)
	}
	checkSpans(t, crlf(spanPage), []writtenString{
		{"queries/a/dataset", "sales", false},
		{"queries/a/aql", crlf("\n  orders | select(\"é\\n\")\n"), true},
		{"queries/b/dataset", "sales", true},
		{"queries/b/aql", "x \\\\ ` y", false},
		{"filters/f/dataset", "sales", false},
		{"filters/f/field", "orders.status", false},
		{"filters/f/default/values/1", "mới", false},
		{"filters/f/default/values/3", "cũ", true},
		{"filters/f/suggestedOptions/0/value", "😀", false},
		{"filters/f/appliesTo/a", "orders.status", false},
		{"filters/f/appliesTo/b/field", "orders.x", true},
		{"dateDrills/d/appliesTo/a", "orders.at", false},
	}, d.Span)
	for _, path := range [][]string{{"filters", "f", "default", "values", "0"}, {"filters", "f", "appliesTo", "b"}, {"queries"}, {"queries", "gone", "aql"}} {
		if at, ok := d.Span(path...); ok {
			t.Errorf("%v has the span %+v, and it isn't a string", path, at)
		}
	}
}
