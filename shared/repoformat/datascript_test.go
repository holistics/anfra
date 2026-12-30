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

// The page both span tests read: its lines end in CRLF, and there is non-ASCII text, a NUL and a
// lone CR before and inside the strings, so an offset counted in anything but the file's bytes
// is off.
const spanPage = "<title>Bán hàng 😀</title>\n" +
	"<!-- <script type=\"application/anfra-app\">{}</script> \x00 -->\n" +
	"<script type=\"application/anfra-template-params\">\n" +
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

func TestEachStringOfTemplateParamsHasItsSpan(t *testing.T) {
	b, issues := ReadTemplateParams([]byte(crlf(spanPage)))
	if b == nil {
		t.Fatal(issues)
	}
	checkSpans(t, crlf(spanPage), []writtenString{
		{"datasets/cửa hàng", "ecommerce", false},
		{"models/orders", "đơn_hàng", false},
		{"fields/revenue", crlf("\n    (sum(orders.amount)\n     - 1)\n  "), true},
		{"fields/status", "orders.status", false},
		{"fields/q", `a \"b\" \u00e9`, false},
		{"values/done/field", "status", false},
		{"values/done/value", "đã\x00\rxong\r\n", true},
		{"values/none/field", "q", true},
		{"values/none/value", "", false},
	}, b.Span)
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

// A name written over a span is the name read next, whatever is around it.
func TestAStringWrittenInItsSpanIsRead(t *testing.T) {
	content := crlf(spanPage)
	for _, path := range [][]string{{"datasets", "cửa hàng"}, {"fields", "revenue"}, {"fields", "status"}, {"values", "done", "value"}, {"values", "none", "value"}} {
		b, issues := ReadTemplateParams([]byte(content))
		if b == nil {
			t.Fatal(issues)
		}
		at, _ := b.Span(path...)
		content = content[:at.Start] + "tên mới" + content[at.End:]
	}
	b, issues := ReadTemplateParams([]byte(content))
	if b == nil {
		t.Fatal(issues)
	}
	if b.Datasets["cửa hàng"] != "tên mới" || b.Fields["revenue"] != "tên mới" || b.Fields["status"] != "tên mới" ||
		b.Values["done"] != (NamedValue{"status", "tên mới"}) || b.Values["none"] != (NamedValue{"q", "tên mới"}) || b.Models["orders"] != "đơn_hàng" {
		t.Errorf("read %+v", b)
	}
	if d, issues := ReadAppDeclaration([]byte(content)); d == nil {
		t.Errorf("the app declaration beside it: %v", issues)
	}
}
