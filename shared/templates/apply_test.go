package templates_test

import (
	"context"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/sidecartest"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/repoformat"
	"github.com/holistics/anfra/shared/templates"
)

var node struct {
	once    sync.Once
	sidecar *anfranode.Sidecar
	err     error
}

func TestMain(m *testing.M) {
	code := m.Run()
	if node.sidecar != nil {
		node.sidecar.Close(context.Background())
	}
	os.Exit(code)
}

// mapper reads apps with the real anfra-node, started once for every test.
func mapper(t *testing.T) templates.Mapper {
	t.Helper()
	sidecartest.NeedNode(t)
	node.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		dir, err := os.MkdirTemp("", "templates-test")
		if err != nil {
			node.err = err
			return
		}
		n := anfranode.New(sidecar.Config{RepoID: "templates"}, anfranode.Config{CompileCachePath: dir})
		if node.err = n.Start(ctx); node.err == nil {
			node.sidecar = n
		}
	})
	if node.err != nil {
		t.Fatalf("start anfra-node: %v", node.err)
	}
	return templates.Mapper{Parser: node.sidecar.Client(), Compiler: node.sidecar.Client()}
}

// overviewMapping maps the ecommerce template's overview app onto a repo with
// other names: its sales dataset has an orders_fact model, and order_lines.
var overviewMapping = templates.Mapping{
	Datasets: map[string]string{"ecommerce": "sales"},
	Models:   map[string]string{"ecommerce_orders": "orders_fact"},
	Fields: map[string]string{
		"ecommerce_orders.created_at": "orders_fact.placed_at",
		"ecommerce_orders.status":     "orders_fact.order_status",
		"ecommerce_orders.id":         "order_lines.order_id",
		"revenue":                     "net_revenue",
		"total_orders":                "count(orders_fact.order_id)",
	},
	Values: map[string]map[string]string{"ecommerce_orders.status": {"completed": "Complete", "pending": "Pending"}},
}

var blockRe = regexp.MustCompile(`(?s)\n<script type="application/anfra-template">.*?</script>`)

// withoutBlock is an app without the block Apply wrote in it.
func withoutBlock(t *testing.T, app []byte) string {
	t.Helper()
	if len(blockRe.FindAll(app, -1)) != 1 {
		t.Fatalf("the app has no one template block:\n%s", app)
	}
	return blockRe.ReplaceAllString(string(app), "")
}

func apply(t *testing.T, tpl templates.Template, in templates.Install) templates.Changeset {
	t.Helper()
	cs, err := mapper(t).Apply(context.Background(), tpl, in)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	return cs
}

func TestApplyRewritesADeclarativeAppsNamesAndNothingElse(t *testing.T) {
	cs := apply(t, fixture(t, "ecommerce"), templates.Install{
		ID: "k7f3q9x2", Folder: "apps/ecommerce", Parts: templates.Parts{Apps: []string{"overview.html"}}, Mapping: overviewMapping,
	})
	want, err := os.ReadFile("testdata/mapped/overview.html")
	if err != nil {
		t.Fatal(err)
	}
	if got := withoutBlock(t, cs.Files["apps/ecommerce/overview.html"]); got != string(want) {
		t.Errorf("mapped app:\n%s\nwant:\n%s", got, want)
	}
	if len(cs.Unmapped) != 0 {
		t.Errorf("unmapped: %+v", cs.Unmapped)
	}
}

// replaced is s with each old text replaced by the new after it, each of which
// s must have.
func replaced(t *testing.T, s string, pairs ...string) string {
	t.Helper()
	for pair := range slices.Chunk(pairs, 2) {
		if !strings.Contains(s, pair[0]) {
			t.Fatalf("%q isn't in:\n%s", pair[0], s)
		}
		s = strings.ReplaceAll(s, pair[0], pair[1])
	}
	return s
}

// refundsMapping maps the ecommerce template's refunds onto a repo's returns
// dataset, whose refund model has other names.
var refundsMapping = templates.Mapping{
	Datasets: map[string]string{"ecommerce_refunds": "returns", "ecommerce": "sales"},
	Models:   map[string]string{"ecommerce_returns": "refund"},
	Fields: map[string]string{
		"ecommerce_returns.reason": "refund.cause",
		"ecommerce_returns.amount": "refund.value",
		"ecommerce_returns.id":     "refund.refund_id",
		"revenue":                  "net_revenue",
	},
	Values: map[string]map[string]string{"ecommerce_returns.reason": {"damaged": "Broken"}},
}

func TestApplyRewritesAnImperativeAppsTemplateParamsAlone(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	cs := apply(t, tpl, templates.Install{ID: "k7f3q9x2", Folder: "apps/shop", Parts: templates.Parts{Apps: []string{"refunds.html"}}, Mapping: refundsMapping})
	want := replaced(t, string(tpl.Files["apps/refunds.html"]),
		`content="ecommerce_refunds"`, `content="returns"`,
		`"refunds": "ecommerce_refunds"`, `"refunds": "returns"`,
		`"returns": "ecommerce_returns"`, `"returns": "refund"`,
		`"reason": "ecommerce_returns.reason"`, `"reason": "refund.cause"`,
		`"amount": "ecommerce_returns.amount"`, `"amount": "refund.value"`,
		`"value": "damaged"`, `"value": "Broken"`,
	)
	if got := withoutBlock(t, cs.Files["apps/shop/refunds.html"]); got != want {
		t.Errorf("mapped app:\n%s\nwant:\n%s", got, want)
	}
	if len(cs.Unmapped) != 0 || len(cs.InCode) != 0 {
		t.Errorf("unmapped %+v, in code %+v", cs.Unmapped, cs.InCode)
	}
}

func TestApplyWritesAnExpressionInTemplateParamsInParentheses(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	mapping := refundsMapping
	mapping.Fields = maps.Clone(refundsMapping.Fields)
	mapping.Fields["ecommerce_returns.amount"] = "refund.value - refund.fee"
	cs := apply(t, tpl, templates.Install{ID: "k7f3q9x2", Folder: "apps/shop", Parts: templates.Parts{Apps: []string{"refunds.html"}}, Mapping: mapping})
	if got := string(cs.Files["apps/shop/refunds.html"]); !strings.Contains(got, `"amount": "(refund.value - refund.fee)"`) {
		t.Errorf("mapped app:\n%s", got)
	}
}

func TestApplyListsTheNamesAnAppWithoutABlockWritesInItsCode(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	cs := apply(t, tpl, templates.Install{ID: "k7f3q9x2", Folder: "apps/shop", Parts: templates.Parts{Apps: []string{"returns.html"}}, Mapping: refundsMapping})
	want := replaced(t, string(tpl.Files["apps/returns.html"]), `content="ecommerce_refunds"`, `content="returns"`)
	if got := withoutBlock(t, cs.Files["apps/shop/returns.html"]); got != want {
		t.Errorf("mapped app:\n%s\nwant:\n%s", got, want)
	}
	app := "apps/shop/returns.html"
	block := len(strings.Split(blockRe.FindString(string(cs.Files[app])), "\n")) - 1
	wantInCode := []templates.CodeName{
		{Name: templates.Name{Kind: templates.DatasetName, Name: "ecommerce_refunds"}, Target: "returns", App: app, Line: 8 + block},
		{Name: templates.Name{Kind: templates.FieldName, Name: "ecommerce_returns.reason"}, Target: "refund.cause", App: app, Line: 9 + block},
		{Name: templates.Name{Kind: templates.FieldName, Name: "ecommerce_returns.id"}, Target: "refund.refund_id", App: app, Line: 9 + block},
	}
	if !slices.Equal(cs.InCode, wantInCode) {
		t.Errorf("in code:\n%+v\nwant:\n%+v", cs.InCode, wantInCode)
	}
	lines := strings.Split(string(cs.Files[app]), "\n")
	for _, n := range cs.InCode {
		if !strings.Contains(lines[n.Line-1], n.Name.Name) {
			t.Errorf("line %d doesn't have %s: %s", n.Line, n.Name.Name, lines[n.Line-1])
		}
	}
}

func TestApplyRewritesBothKindsOfAppOnOnePage(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	cs := apply(t, tpl, templates.Install{ID: "k7f3q9x2", Folder: "apps/shop", Parts: templates.Parts{Apps: []string{"mixed.html"}}, Mapping: refundsMapping})
	want := replaced(t, string(tpl.Files["apps/mixed.html"]),
		`content="ecommerce ecommerce_refunds"`, `content="returns sales"`,
		`{ "dataset": "ecommerce", "aql": `+"`explore { measures { revenue: revenue } }`", `{ "dataset": "sales", "aql": `+"`explore { measures { revenue: net_revenue } }`",
		`"refunds": "ecommerce_refunds"`, `"refunds": "returns"`,
		`"amount": "ecommerce_returns.amount"`, `"amount": "refund.value"`,
	)
	if got := withoutBlock(t, cs.Files["apps/shop/mixed.html"]); got != want {
		t.Errorf("mapped app:\n%s\nwant:\n%s", got, want)
	}
}

// shop is a template whose one app, paid.html, has its names in an app
// declaration and a template params block.
func shop(app string) templates.Template {
	return templates.Template{
		ID: "acme/anfra-templates/shop", Version: "1.0.0", Commit: "abc1234", Models: []string{"orders"},
		Files: map[string][]byte{"anfra-template.json": []byte(`{}`), "models/orders.model.aml": []byte("Model orders {}"), "apps/paid.html": []byte(app)},
	}
}

const paidApp = `<!doctype html><html><head><meta name="anfra-datasets" content="shop">
<script type="application/anfra-app">
{ "queries": { "paid": { "dataset": "shop", "aql": ` + "`orders | filter(orders.status == 'paid') | count(orders.id)`" + ` } } }
</script>
<script type="application/anfra-template-params">
{ "fields": { "status": "orders.status" }, "values": { "paid": { "field": "status", "value": "paid" } } }
</script>
</head><body></body></html>
`

func paidMapping(dataset, paid string) templates.Mapping {
	return templates.Mapping{
		Datasets: map[string]string{"shop": dataset},
		Values:   map[string]map[string]string{"orders.status": {"paid": paid}},
	}
}

func TestApplyWritesNamesAndValuesSoTheAppReadsThemBack(t *testing.T) {
	m := mapper(t)
	ctx := context.Background()
	for _, c := range []struct{ dataset, value string }{
		{"sales", `Men's "best" & <b> \ ü 東京`},
		{"sales", "it's\\'"},
	} {
		cs, err := m.Apply(ctx, shop(paidApp), templates.Install{ID: "i1", Folder: "apps", Parts: templates.Parts{Apps: []string{"paid.html"}}, Mapping: paidMapping(c.dataset, c.value)})
		if err != nil {
			t.Fatalf("%q: %v", c.value, err)
		}
		app := cs.Files["apps/paid.html"]
		d, issues := repoformat.ReadAppDeclaration(app)
		if len(issues) > 0 {
			t.Fatalf("%q: %v\n%s", c.value, issues, app)
		}
		if got := d.Queries["paid"].Dataset; got != c.dataset {
			t.Errorf("dataset reads back as %q, want %q", got, c.dataset)
		}
		if got := repoformat.AppDatasets(app); !slices.Equal(got, strings.Fields(c.dataset)) {
			t.Errorf("anfra-datasets reads back as %q, want %q", got, c.dataset)
		}
		refs, err := m.Parser.AQLReferences(ctx, anfranode.AQLReferencesRequest{AQL: d.Queries["paid"].AQL})
		if err != nil || len(refs.Literals) != 1 || refs.Literals[0].Value != c.value {
			t.Errorf("the AQL %s reads back as %+v, %v; want the value %q", d.Queries["paid"].AQL, refs.Literals, err, c.value)
		}
		b, issues := repoformat.ReadTemplateParams(app)
		if len(issues) > 0 || b.Values["paid"].Value != c.value {
			t.Errorf("the template params block's value reads back as %+v, %v; want %q", b, issues, c.value)
		}
		if block, issue := templates.ReadAppBlock(app); issue != nil || block.Mapping.Values["orders.status"]["paid"] != c.value || block.Mapping.Datasets["shop"] != c.dataset {
			t.Errorf("the template block reads back as %+v, %v", block, issue)
		}
	}
}

func TestApplyRefusesAValueThatCantBeBetweenBackticks(t *testing.T) {
	for _, value := range []string{"a`b", "${x}", "x</script><script>alert(1)</script>", "<!--"} {
		_, err := mapper(t).Apply(context.Background(), shop(paidApp), templates.Install{ID: "i1", Folder: "apps", Parts: templates.Parts{Apps: []string{"paid.html"}}, Mapping: paidMapping("sales", value)})
		if err == nil || !strings.Contains(err.Error(), strconv.Quote(value)) {
			t.Errorf("%q: %v, want an error naming it", value, err)
		}
	}
}

func TestApplyRefusesADatasetOrModelThatIsntAName(t *testing.T) {
	for _, dataset := range []string{`sales"</script><!--&`, "sales finance", ""} {
		_, err := mapper(t).Apply(context.Background(), shop(paidApp), templates.Install{ID: "i1", Folder: "apps", Parts: templates.Parts{Apps: []string{"paid.html"}}, Mapping: paidMapping(dataset, "Paid")})
		if err == nil || !strings.Contains(err.Error(), strconv.Quote(dataset)) {
			t.Errorf("%q: %v, want an error naming it", dataset, err)
		}
	}
	mapping := paidMapping("sales", "Paid")
	mapping.Models = map[string]string{"orders": "orders | x"}
	if _, err := mapper(t).Apply(context.Background(), shop(paidApp), templates.Install{ID: "i1", Folder: "apps", Parts: templates.Parts{Apps: []string{"paid.html"}}, Mapping: mapping}); err == nil || !strings.Contains(err.Error(), `"orders | x"`) {
		t.Errorf("a model's expression: %v", err)
	}
}

func TestApplyKeepsAMappedValueFromEndingTheScript(t *testing.T) {
	blockOnly := regexp.MustCompile("(?s)<script type=\"application/anfra-app\">.*?</script>\n").ReplaceAllString(paidApp, "")
	value := "x</script><script>alert(1)</script><!--"
	cs := apply(t, shop(blockOnly), templates.Install{ID: "i1", Folder: "apps", Parts: templates.Parts{Apps: []string{"paid.html"}}, Mapping: paidMapping("sales", value)})
	app := cs.Files["apps/paid.html"]
	if strings.Contains(string(app), "alert(1)</script>") || len(repoformat.AppScripts(app)) != 2 {
		t.Errorf("the value ends a script:\n%s", app)
	}
	if b, issues := repoformat.ReadTemplateParams(app); len(issues) > 0 || b.Values["paid"].Value != value {
		t.Errorf("the template params block reads back as %+v, %v", b, issues)
	}
}

func TestApplyMapsAModelAndItsFieldOntoDifferentModels(t *testing.T) {
	mapping := paidMapping("sales", "Paid")
	mapping.Models = map[string]string{"orders": "sales_orders"}
	mapping.Fields = map[string]string{"orders.id": "order_lines.order_id", "orders.status": "sales_orders.state"}
	cs := apply(t, shop(paidApp), templates.Install{ID: "i1", Folder: "apps", Parts: templates.Parts{Apps: []string{"paid.html"}}, Mapping: mapping})
	d, _ := repoformat.ReadAppDeclaration(cs.Files["apps/paid.html"])
	if want := "sales_orders | filter(sales_orders.state == 'Paid') | count(order_lines.order_id)"; d.Queries["paid"].AQL != want {
		t.Errorf("AQL = %s, want %s", d.Queries["paid"].AQL, want)
	}
}

func TestApplyRefusesAnExpressionForAFieldAControlNames(t *testing.T) {
	for _, field := range []string{"ecommerce_orders.status", "ecommerce_orders.created_at"} {
		mapping := overviewMapping
		mapping.Fields = maps.Clone(overviewMapping.Fields)
		mapping.Fields[field] = "lower(orders_fact.x)"
		_, err := mapper(t).Apply(context.Background(), fixture(t, "ecommerce"), templates.Install{ID: "i1", Folder: "apps", Parts: templates.Parts{Apps: []string{"overview.html"}}, Mapping: mapping})
		if err == nil || !strings.Contains(err.Error(), field) || !strings.Contains(err.Error(), "no expression") {
			t.Errorf("%s: %v, want an error naming it", field, err)
		}
	}
}

func TestApplyMarksAnUnmappedFieldAFilterNames(t *testing.T) {
	cs := apply(t, fixture(t, "ecommerce"), templates.Install{ID: "i1", Folder: "apps/shop", Parts: templates.Parts{Apps: []string{"overview.html"}}, Mapping: templates.Mapping{
		Datasets: map[string]string{"ecommerce": "sales"},
	}})
	controls := map[int]bool{}
	for _, u := range cs.Unmapped {
		if u.Name == (templates.Name{Kind: templates.FieldName, Name: "ecommerce_orders.status"}) {
			controls[u.Line] = u.Control
		}
		if u.Control && u.Kind != templates.FieldName {
			t.Errorf("%+v is marked a control's", u)
		}
	}
	lines := strings.Split(string(cs.Files["apps/shop/overview.html"]), "\n")
	for line, control := range controls {
		if inAQL := strings.Contains(lines[line-1], "=="); control == inAQL {
			t.Errorf("line %d (%s) marked a control's: %v", line, lines[line-1], control)
		}
	}
	if len(controls) < 2 {
		t.Errorf("the status field's lines: %v", controls)
	}
}

func TestApplyKeepsAndListsAnUnmappedFieldModelAndValue(t *testing.T) {
	cs := apply(t, fixture(t, "ecommerce"), templates.Install{ID: "i1", Folder: "apps/shop", Parts: templates.Parts{Apps: []string{"overview.html"}}, Mapping: templates.Mapping{
		Datasets: map[string]string{"ecommerce": "sales"},
		Fields:   map[string]string{"ecommerce_orders.status": "orders_fact.order_status"},
	}})
	app := string(cs.Files["apps/shop/overview.html"])
	if !strings.Contains(app, "`ecommerce_orders | count(ecommerce_orders.id)`") || !strings.Contains(app, `"suggestedOptions": [{ "value": "completed" }`) {
		t.Errorf("the unmapped names aren't kept:\n%s", app)
	}
	lines := strings.Split(app, "\n")
	got := map[templates.Name]bool{}
	for _, u := range cs.Unmapped {
		got[u.Name] = true
		if u.App != "apps/shop/overview.html" || !strings.Contains(lines[u.Line-1], u.Name.Name) {
			t.Errorf("%+v isn't on its line: %s", u, lines[u.Line-1])
		}
	}
	for _, want := range []templates.Name{
		{Kind: templates.ModelName, Name: "ecommerce_orders"},
		{Kind: templates.FieldName, Name: "ecommerce_orders.id"},
		{Kind: templates.FieldName, Name: "revenue"},
		{Kind: templates.ValueName, Name: "pending", Field: "ecommerce_orders.status"},
	} {
		if !got[want] {
			t.Errorf("%+v isn't listed: %+v", want, cs.Unmapped)
		}
	}

	_, err := mapper(t).Apply(context.Background(), fixture(t, "ecommerce"), templates.Install{ID: "i1", Folder: "apps", Parts: templates.Parts{Apps: []string{"overview.html"}}})
	if err == nil || !strings.Contains(err.Error(), "dataset ecommerce") {
		t.Errorf("an unmapped dataset: %v", err)
	}
}

func TestApplyGivesTheSameBytesAndEachAppTheMappingItUses(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	mapping := templates.Mapping{
		Datasets: maps.Clone(refundsMapping.Datasets), Models: maps.Clone(overviewMapping.Models),
		Fields: maps.Clone(overviewMapping.Fields), Values: maps.Clone(overviewMapping.Values),
	}
	maps.Copy(mapping.Models, refundsMapping.Models)
	maps.Copy(mapping.Fields, refundsMapping.Fields)
	maps.Copy(mapping.Values, refundsMapping.Values)
	in := templates.Install{ID: "k7f3q9x2", Folder: "apps/shop", Parts: templates.Parts{Apps: []string{"overview.html", "refunds.html"}}, Mapping: mapping}
	first, second := apply(t, tpl, in), apply(t, tpl, in)
	if !maps.EqualFunc(first.Files, second.Files, slices.Equal) {
		t.Errorf("two runs gave different bytes")
	}

	overview, _ := templates.ReadAppBlock(first.Files["apps/shop/overview.html"])
	refunds, _ := templates.ReadAppBlock(first.Files["apps/shop/refunds.html"])
	if overview.Install != "k7f3q9x2" || refunds.Install != "k7f3q9x2" {
		t.Errorf("installs %s and %s", overview.Install, refunds.Install)
	}
	if !maps.Equal(overview.Mapping.Datasets, map[string]string{"ecommerce": "sales"}) || overview.Mapping.Fields["ecommerce_returns.reason"] != "" {
		t.Errorf("overview's mapping: %+v", overview.Mapping)
	}
	wantRefunds := templates.Mapping{
		Datasets: map[string]string{"ecommerce_refunds": "returns"},
		Models:   map[string]string{"ecommerce_returns": "refund"},
		Fields:   map[string]string{"ecommerce_returns.reason": "refund.cause", "ecommerce_returns.amount": "refund.value"},
		Values:   map[string]map[string]string{"ecommerce_returns.reason": {"damaged": "Broken"}},
	}
	if got, _ := jsonkit.Marshal(refunds.Mapping); string(got) != string(must(jsonkit.Marshal(wantRefunds))) {
		t.Errorf("refunds' mapping: %s", got)
	}

	for p, block := range map[string]*templates.AppBlock{"apps/shop/overview.html": overview, "apps/shop/refunds.html": refunds} {
		again := apply(t, tpl, templates.Install{ID: block.Install, Folder: "apps/shop", Parts: templates.Parts{Apps: []string{path.Base(block.File)}}, Mapping: block.Mapping})
		if !slices.Equal(again.Files[p], first.Files[p]) {
			t.Errorf("Apply with %s's block gives:\n%s\nwant:\n%s", p, again.Files[p], first.Files[p])
		}
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestApplyCopiesTheAppsOfAnInstallWithModelingAndData(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	cs, err := mapper(t).Apply(context.Background(), tpl, templates.Install{ID: "i1", Folder: "apps/shop", Parts: templates.Parts{Apps: []string{"overview.html"}, Modeling: true, Data: true}})
	if err != nil {
		t.Fatal(err)
	}
	if got := withoutBlock(t, cs.Files["apps/shop/overview.html"]); got != string(tpl.Files["apps/overview.html"]) {
		t.Errorf("the app was changed:\n%s", got)
	}
	block, _ := templates.ReadAppBlock(cs.Files["apps/shop/overview.html"])
	if !slices.Equal(block.Parts, []string{"apps", "modeling", "data"}) || block.Hash != templates.Hash(tpl.Files["apps/overview.html"]) {
		t.Errorf("block: %+v", block)
	}
	if cs.Files["models/ecommerce/orders.model.aml"] == nil || len(cs.DataSources) != 1 {
		t.Errorf("modeling and data: %v, %+v", slices.Sorted(maps.Keys(cs.Files)), cs.DataSources)
	}
}

func TestApplyFromALocalFolderWritesNoPath(t *testing.T) {
	abs, err := filepath.Abs("testdata/ecommerce")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{abs, "testdata/ecommerce", "./testdata/../testdata/ecommerce/"} {
		tpl, err := templates.ReadLocalTemplate(dir)
		if err != nil {
			t.Fatal(err)
		}
		tpl.Models = []string{"ecommerce_orders"}
		cs := apply(t, tpl, templates.Install{ID: "i1", Folder: "apps/shop", Parts: templates.Parts{Apps: []string{"overview.html"}}, Mapping: overviewMapping})
		app := cs.Files["apps/shop/overview.html"]
		block, issue := templates.ReadAppBlock(app)
		if issue != nil || block.Template != "local:ecommerce" || block.Version != "" || block.Commit != "" {
			t.Errorf("%s: block %+v, %v", dir, block, issue)
		}
		for _, p := range []string{abs, "testdata", filepath.Dir(abs)} {
			if strings.Contains(string(app), p) {
				t.Errorf("%s: the app holds %s", dir, p)
			}
		}
	}
}

func TestApplyListsThePickedDatasetsInAnExplorer(t *testing.T) {
	explorer := templates.Template{ID: "acme/t/explorer", Version: "1.0.0", Commit: "abc1234", Files: map[string][]byte{
		"anfra-template.json": []byte("{}"), "apps/explore.html": []byte(`<!doctype html><html><head><meta name="anfra-datasets" content=""></head><body></body></html>`),
	}}
	cs, err := templates.Mapper{}.Apply(context.Background(), explorer, templates.Install{ID: "i1", Folder: "apps/explore", Parts: templates.Parts{Apps: []string{"explore.html"}}, Mapping: templates.Mapping{Listed: []string{"sales", "returns"}}})
	if err != nil {
		t.Fatal(err)
	}
	app := cs.Files["apps/explore/explore.html"]
	if got := repoformat.AppDatasets(app); !slices.Equal(got, []string{"returns", "sales"}) {
		t.Errorf("lists %v", got)
	}
	if block, _ := templates.ReadAppBlock(app); !slices.Equal(block.Mapping.Listed, []string{"returns", "sales"}) {
		t.Errorf("block: %+v", block)
	}
}

func TestApplyCopiesAnAppThatListsOnlyTheTemplatesDatasets(t *testing.T) {
	for _, p := range []string{"datasets/hr.dataset.aml", "datasets/hr.AML", "datasets/fake.txt", "datasets/.x/hr.aml", "models/node_modules/hr.aml", ""} {
		tpl := fixture(t, "ecommerce")
		tpl.Files["apps/overview.html"] = []byte(strings.Replace(string(tpl.Files["apps/overview.html"]), `content="ecommerce"`, `content="ecommerce hr_salaries"`, 1))
		if p == "datasets/hr.dataset.aml" {
			tpl.Files[p] = []byte("/*\nDataset hr_salaries {\n*/\n")
		} else if p != "" {
			tpl.Files[p] = []byte("Dataset hr_salaries {\n}\n")
		}
		_, err := mapper(t).Apply(context.Background(), tpl, templates.Install{ID: "i1", Folder: "apps/shop", Parts: templates.Parts{Apps: []string{"overview.html"}, Modeling: true, Data: true}})
		if err == nil {
			t.Errorf("%q: an app listing hr_salaries was copied", p)
		}
	}
}

func TestApplyListsNoDatasetInAnExplorerWithNonePicked(t *testing.T) {
	explorer := templates.Template{ID: "acme/t/explorer", Version: "1.0.0", Commit: "abc1234", Files: map[string][]byte{
		"anfra-template.json": []byte("{}"), "apps/explore.html": []byte(`<!doctype html><html><head><meta name="anfra-datasets" content="hr_salaries"></head><body></body></html>`),
	}}
	cs, err := templates.Mapper{}.Apply(context.Background(), explorer, templates.Install{ID: "i1", Folder: "apps/explore", Parts: templates.Parts{Apps: []string{"explore.html"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got, listed := repoformat.AppDatasetList(cs.Files["apps/explore/explore.html"]); len(got) != 0 || !listed {
		t.Errorf("lists %v (%v)", got, listed)
	}
}

func TestApplyRefusesAValueWithAControlCharacter(t *testing.T) {
	for _, value := range []string{"a\nb", "a\rb", "a\u2028b", "a\u2029b", "a\x00b", "a\tb", "a\xffb"} {
		_, err := mapper(t).Apply(context.Background(), shop(paidApp), templates.Install{ID: "i1", Folder: "apps", Parts: templates.Parts{Apps: []string{"paid.html"}}, Mapping: paidMapping("sales", value)})
		if err == nil || !strings.Contains(err.Error(), strconv.Quote(value)) {
			t.Errorf("%q: %v, want an error naming it", value, err)
		}
	}
}

func TestApplyListsTheValuesItWritesInPlaceOfTheTemplates(t *testing.T) {
	for target, listed := range map[string]bool{"Paid": true, "paid": false} {
		cs := apply(t, shop(paidApp), templates.Install{ID: "i1", Folder: "apps", Parts: templates.Parts{Apps: []string{"paid.html"}}, Mapping: paidMapping("sales", target)})
		want := []templates.MappedValue{{Name: templates.Name{Kind: templates.ValueName, Name: "paid", Field: "orders.status"}, Target: target, App: "apps/paid.html"}}
		if !listed {
			want = nil
		}
		if !slices.Equal(cs.Values, want) {
			t.Errorf("%q: values %+v", target, cs.Values)
		}
	}
}

func TestApplyRefusesAPickedDatasetThatIsntAName(t *testing.T) {
	explorer := templates.Template{ID: "acme/t/explorer", Version: "1.0.0", Commit: "abc1234", Files: map[string][]byte{
		"anfra-template.json": []byte("{}"), "apps/explore.html": []byte(`<!doctype html><html><head></head><body></body></html>`),
	}}
	for _, listed := range []string{"sales finance", `sales"><script>`, ""} {
		_, err := templates.Mapper{}.Apply(context.Background(), explorer, templates.Install{ID: "i1", Folder: "apps/explore", Parts: templates.Parts{Apps: []string{"explore.html"}}, Mapping: templates.Mapping{Listed: []string{listed}}})
		if err == nil || !strings.Contains(err.Error(), strconv.Quote(listed)) {
			t.Errorf("%q: %v", listed, err)
		}
	}
}

func TestModelingModelsAreTheModelsTheTemplateDefines(t *testing.T) {
	models, err := mapper(t).ModelingModels(context.Background(), fixture(t, "ecommerce"))
	if err != nil || !slices.Equal(models, []string{"ecommerce_orders", "ecommerce_returns"}) {
		t.Errorf("ModelingModels() = %v, %v", models, err)
	}
}
