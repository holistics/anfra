package templates_test

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/templates"
)

// catalog is a user's repo from testdata/catalogs: its datasets, and each
// field's most common values.
type catalog struct {
	datasets []templates.CatalogDataset
	values   map[string][]string
}

func loadCatalog(t *testing.T, name string) *catalog {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "catalogs", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Datasets []struct {
			Name   string `json:"name"`
			Label  string `json:"label"`
			Fields []struct {
				templates.CatalogField
				Values []string `json:"values"`
			} `json:"fields"`
		} `json:"datasets"`
	}
	if err := jsonkit.Unmarshal(b, &file); err != nil {
		t.Fatal(err)
	}
	c := &catalog{values: map[string][]string{}}
	for _, d := range file.Datasets {
		ds := templates.CatalogDataset{Name: d.Name, Label: d.Label}
		for _, f := range d.Fields {
			ds.Fields = append(ds.Fields, f.CatalogField)
			c.values[d.Name+": "+f.Name] = f.Values
		}
		c.datasets = append(c.datasets, ds)
	}
	return c
}

func (c *catalog) List(context.Context) ([]templates.CatalogDataset, error) {
	return c.datasets, nil
}

func (c *catalog) Values(_ context.Context, dataset, field string) ([]string, error) {
	return c.values[dataset+": "+field], nil
}

var names = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)?`)

// Field reads a field of dataset, or an expression over its metrics, which
// is a number metric.
func (c *catalog) Field(_ context.Context, dataset, expr string) (templates.Field, error) {
	i := slices.IndexFunc(c.datasets, func(d templates.CatalogDataset) bool { return d.Name == dataset })
	if i < 0 {
		return templates.Field{}, fmt.Errorf("no dataset %s", dataset)
	}
	field := func(name string) (templates.CatalogField, bool) {
		j := slices.IndexFunc(c.datasets[i].Fields, func(f templates.CatalogField) bool { return f.Name == name })
		if j < 0 {
			return templates.CatalogField{}, false
		}
		return c.datasets[i].Fields[j], true
	}
	if f, ok := field(expr); ok {
		return templates.Field{Kind: f.Kind, Type: f.Type}, nil
	}
	for _, name := range names.FindAllString(expr, -1) {
		if f, ok := field(name); !ok || f.Kind != templates.Metric {
			return templates.Field{}, fmt.Errorf("%s is not a metric of %s", name, dataset)
		}
	}
	return templates.Field{Kind: templates.Metric, Type: "number"}, nil
}

func plan(t *testing.T, tpl templates.Template, parts templates.Parts, c templates.Catalog) templates.Plan {
	t.Helper()
	p, err := mapper(t, nil).Plan(context.Background(), tpl, parts, c, templates.Mapping{})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

var bothApps = templates.Parts{Apps: []string{"overview.html", "refunds.html"}}

func fieldPlan(t *testing.T, p templates.Plan, key string) templates.FieldPlan {
	t.Helper()
	i := slices.IndexFunc(p.Fields, func(f templates.FieldPlan) bool { return f.Field == key })
	if i < 0 {
		t.Fatalf("the plan has no field %s", key)
	}
	return p.Fields[i]
}

func top(f templates.FieldPlan) string {
	if len(f.Candidates) == 0 {
		return ""
	}
	return f.Candidates[0].Target
}

// The weights are tuned on these: three repos named in different styles,
// each with a dataset or two the template has nothing to do with.
func TestPlanRecommendsOnRealisticRepos(t *testing.T) {
	tests := []struct {
		catalog  string
		datasets map[string]string
		fields   map[string]string
		values   map[string]map[string]string
	}{
		{
			catalog:  "snake",
			datasets: map[string]string{"ecommerce": "sales", "ecommerce_refunds": "sales"},
			fields: map[string]string{
				"ecommerce_orders.status":     "orders.status",
				"ecommerce_orders.created_at": "orders.placed_at",
				"ecommerce_orders.total":      "orders.amount",
				"revenue":                     "net_revenue",
				"total_orders":                "orders_count",
				"aov":                         "(net_revenue) / (orders_count)",
				"ecommerce_returns.reason":    "returns.cause",
				"ecommerce_returns.id":        "returns.id",
				"ecommerce_returns.amount":    "returns.refund_amount",
			},
			values: map[string]map[string]string{
				"ecommerce_orders.status":  {"completed": "delivered"},
				"ecommerce_returns.reason": {"damaged": "damaged", "late": ""},
			},
		},
		{
			catalog:  "camel",
			datasets: map[string]string{"ecommerce": "shopOrders", "ecommerce_refunds": "shopRefunds"},
			fields: map[string]string{
				"ecommerce_orders.status":     "shopOrders.orderStatus",
				"ecommerce_orders.created_at": "shopOrders.createdAt",
				"ecommerce_orders.total":      "shopOrders.grandTotal",
				"revenue":                     "totalRevenue",
				"total_orders":                "orderCount",
				"aov":                         "avgOrderValue",
				"ecommerce_returns.reason":    "shopRefunds.refundReason",
				"ecommerce_returns.id":        "shopRefunds.refundId",
				"ecommerce_returns.amount":    "shopRefunds.refundAmount",
			},
			values: map[string]map[string]string{
				"ecommerce_orders.status":  {"completed": "Completed"},
				"ecommerce_returns.reason": {"damaged": "Damaged", "late": "Late delivery"},
			},
		},
		{
			catalog:  "terse",
			datasets: map[string]string{"ecommerce": "core", "ecommerce_refunds": "core"},
			fields: map[string]string{
				"ecommerce_orders.status":     "fct_orders.ord_status",
				"ecommerce_orders.created_at": "fct_orders.ord_ts",
				"ecommerce_orders.total":      "fct_orders.ord_amt",
				"revenue":                     "gmv",
				"total_orders":                "n_orders",
				"aov":                         "(gmv) / (n_orders)",
				"ecommerce_returns.reason":    "fct_returns.rtn_reason_cd",
				"ecommerce_returns.id":        "fct_returns.rtn_id",
				"ecommerce_returns.amount":    "fct_returns.rtn_amt",
			},
			values: map[string]map[string]string{
				"ecommerce_orders.status":  {"completed": "complete"},
				"ecommerce_returns.reason": {"damaged": "", "late": "LATE"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.catalog, func(t *testing.T) {
			p := plan(t, fixture(t, "ecommerce"), bothApps, loadCatalog(t, tt.catalog))
			for _, d := range p.Datasets {
				if len(d.Candidates) == 0 || d.Candidates[0].Dataset != tt.datasets[d.Dataset] {
					t.Errorf("template dataset %s ranks %+v first, want %s", d.Dataset, d.Candidates, tt.datasets[d.Dataset])
				}
			}
			if len(p.Datasets) != len(tt.datasets) {
				t.Errorf("ranked %d template datasets, want %d", len(p.Datasets), len(tt.datasets))
			}
			for key, want := range tt.fields {
				if got := fieldPlan(t, p, key); top(got) != want {
					t.Errorf("%s: top candidate %q, want %q; candidates %+v", key, top(got), want, got.Candidates)
				}
			}
			for key, literals := range tt.values {
				f := fieldPlan(t, p, key)
				for literal, want := range literals {
					i := slices.IndexFunc(f.Values, func(v templates.ValuePlan) bool { return v.Literal == literal })
					if i < 0 {
						t.Errorf("%s: no plan for the literal %q", key, literal)
						continue
					}
					if got := f.Values[i]; got.Match != want {
						t.Errorf("%s: %q matches %q (%s), want %q", key, literal, got.Match, got.Reason, want)
					}
				}
			}
		})
	}
}

func TestPlanPlansAFieldBothDatasetsUseOnce(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	status := tpl.Fields["ecommerce_orders.status"]
	status.Datasets = []string{"ecommerce", "ecommerce_refunds"}
	tpl.Fields["ecommerce_orders.status"] = status

	p := plan(t, tpl, bothApps, loadCatalog(t, "camel"))
	var ranked []string
	for _, d := range p.Datasets {
		ranked = append(ranked, d.Dataset+": "+d.Candidates[0].Dataset)
	}
	if want := []string{"ecommerce: shopOrders", "ecommerce_refunds: shopRefunds"}; !slices.Equal(ranked, want) {
		t.Errorf("ranked %v, want %v", ranked, want)
	}
	n := 0
	for _, f := range p.Fields {
		if f.Field == "ecommerce_orders.status" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("ecommerce_orders.status planned %d times", n)
	}
	f := fieldPlan(t, p, "ecommerce_orders.status")
	if !slices.Equal(f.Datasets, []string{"ecommerce", "ecommerce_refunds"}) {
		t.Errorf("ecommerce_orders.status is used in %v", f.Datasets)
	}
	// shopRefunds.refundStatus reads only in shopRefunds, not in shopOrders.
	var targets []string
	for _, c := range f.Candidates {
		targets = append(targets, c.Target)
	}
	if !slices.Equal(targets, []string{"shopOrders.orderStatus"}) {
		t.Errorf("candidates %v, want only shopOrders.orderStatus", targets)
	}
}

func TestPlanListsControlValuesToCheckAfterInstall(t *testing.T) {
	p := plan(t, fixture(t, "ecommerce"), bothApps, loadCatalog(t, "snake"))
	want := templates.ControlValue{Field: "ecommerce_orders.status", Control: templates.Control{App: "overview.html", Call: "createFilter", Value: "pending"}}
	if !slices.Equal(p.CheckAfterInstall, []templates.ControlValue{want}) {
		t.Errorf("check after install %+v, want %+v", p.CheckAfterInstall, want)
	}
	var literals []string
	for _, v := range fieldPlan(t, p, "ecommerce_orders.status").Values {
		literals = append(literals, v.Literal)
	}
	if !slices.Equal(literals, []string{"completed"}) {
		t.Errorf("mapped the literals %v, want only completed, which the AQL writes", literals)
	}
}

func TestPlanNeverRecommendsAnotherKindOrType(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	for _, name := range []string{"snake", "camel", "terse"} {
		c := loadCatalog(t, name)
		p := plan(t, tpl, bothApps, c)
		for _, f := range p.Fields {
			for _, cand := range f.Candidates {
				for _, d := range c.datasets {
					got, err := c.Field(context.Background(), d.Name, cand.Target)
					if err != nil {
						continue
					}
					if got.Kind != f.Kind || got.Type != f.Type && (f.Type != "date" || got.Type != "datetime") {
						t.Errorf("%s: %s, a %s %s, is recommended %s, a %s %s in %s", name, f.Field, f.Type, f.Kind, cand.Target, got.Type, got.Kind, d.Name)
					}
				}
			}
		}
	}
	// The snake repo's orders.revenue is named as the template's revenue,
	// but is a dimension.
	p := plan(t, tpl, bothApps, loadCatalog(t, "snake"))
	for _, cand := range fieldPlan(t, p, "revenue").Candidates {
		if cand.Target == "orders.revenue" {
			t.Errorf("recommended the dimension orders.revenue for the metric revenue")
		}
	}
}

func TestPlanGivesTheSamePlanEachRun(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	c := loadCatalog(t, "camel")
	first, err := jsonkit.Marshal(plan(t, tpl, bothApps, c))
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(c.datasets)
	for _, d := range c.datasets {
		slices.Reverse(d.Fields)
	}
	second, err := jsonkit.Marshal(plan(t, tpl, templates.Parts{Apps: []string{"refunds.html", "overview.html"}}, c))
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Errorf("the plans differ:\n%s\n%s", first, second)
	}
}

func TestPlanPlansOnlyTheChosenApps(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	p := plan(t, tpl, templates.Parts{Apps: []string{"refunds.html"}}, loadCatalog(t, "camel"))
	var fields, datasets []string
	for _, f := range p.Fields {
		fields = append(fields, f.Field)
	}
	for _, d := range p.Datasets {
		datasets = append(datasets, d.Dataset)
	}
	if !slices.Equal(fields, []string{"ecommerce_returns.amount"}) || !slices.Equal(datasets, []string{"ecommerce_refunds"}) {
		t.Errorf("planned the fields %v of the datasets %v, want refunds.html's only", fields, datasets)
	}
	if len(p.CheckAfterInstall) != 0 {
		t.Errorf("listed overview.html's controls: %+v", p.CheckAfterInstall)
	}
	for _, f := range p.Parts {
		if want := f.Path == "apps/refunds.html"; f.Selected != want {
			t.Errorf("%s selected: %v", f.Path, f.Selected)
		}
	}
}

func TestPlanIsEmptyForModelingAndData(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	for _, parts := range []templates.Parts{
		{Modeling: true, Data: true},
		{Apps: []string{"overview.html"}, Modeling: true, Data: true},
	} {
		p := plan(t, tpl, parts, loadCatalog(t, "snake"))
		if len(p.Datasets)+len(p.Fields)+len(p.Unmatched)+len(p.CheckAfterInstall) != 0 {
			t.Errorf("%+v planned %+v", parts, p)
		}
		var selected []string
		for _, f := range p.Parts {
			if f.Selected {
				selected = append(selected, f.Part+" "+f.Path)
			}
		}
		if len(selected) != len(parts.Apps)+6 { // 4 modeling files, the DuckDB file and its data source
			t.Errorf("%+v selects %v", parts, selected)
		}
	}
}

// A dataset the user picked for a template dataset is the one its fields are
// planned against, whatever the ranking recommends.
func TestPlanPlansFieldsAgainstThePickedDatasets(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	p, err := mapper(t, nil).Plan(context.Background(), tpl, bothApps, loadCatalog(t, "camel"), templates.Mapping{Datasets: map[string]string{"ecommerce": "shopRefunds"}})
	if err != nil {
		t.Fatal(err)
	}
	var chosen []string
	for _, d := range p.Datasets {
		chosen = append(chosen, d.Dataset+": "+d.Chosen)
	}
	if want := []string{"ecommerce: shopRefunds", "ecommerce_refunds: shopRefunds"}; !slices.Equal(chosen, want) {
		t.Errorf("chose %v, want %v", chosen, want)
	}
	if got := top(fieldPlan(t, p, "revenue")); got == "totalRevenue" {
		t.Errorf("revenue recommends totalRevenue, which shopRefunds doesn't have")
	}
	if got := top(fieldPlan(t, p, "ecommerce_orders.status")); got != "shopOrders.orderStatus" {
		t.Errorf("ecommerce_orders.status recommends %q, want shopOrders.orderStatus, which shopRefunds has", got)
	}
}

// A field's literals are matched among the values of the target the user
// gave it, not its top candidate's, and --yes never takes a match made
// among another target's values.
func TestPlanMatchesValuesAmongTheGivenTarget(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	given := templates.Mapping{Fields: map[string]string{"ecommerce_orders.status": "customers.status"}}
	p, err := mapper(t, nil).Plan(context.Background(), tpl, bothApps, loadCatalog(t, "snake"), given)
	if err != nil {
		t.Fatal(err)
	}
	status := fieldPlan(t, p, "ecommerce_orders.status")
	if top(status) != "orders.status" || status.ValuesOf != "customers.status" {
		t.Errorf("top %q, values of %q", top(status), status.ValuesOf)
	}
	if len(status.Values) != 1 || status.Values[0].Match != "" {
		t.Errorf("values %+v, want completed unmatched among active and churned", status.Values)
	}
	m, left := p.Complete(given)
	if _, ok := m.Values["ecommerce_orders.status"]; ok || !slices.Contains(left.Values, "ecommerce_orders.status: completed") {
		t.Errorf("values %v, left %v", m.Values, left.Values)
	}

	m, left = plan(t, tpl, bothApps, loadCatalog(t, "snake")).Complete(given)
	if _, ok := m.Values["ecommerce_orders.status"]; ok || !slices.Contains(left.Values, "ecommerce_orders.status: completed") {
		t.Errorf("a plan matched among orders.status: values %v, left %v", m.Values, left.Values)
	}
}

func TestPlanRefusesAPickOfNoDataset(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	for picked, want := range map[string]string{
		"ecommerce=nosuch":    "nosuch",
		"ecommerce_refunds=x": "x",
	} {
		d, u, _ := strings.Cut(picked, "=")
		_, err := mapper(t, nil).Plan(context.Background(), tpl, bothApps, loadCatalog(t, "camel"), templates.Mapping{Datasets: map[string]string{d: u}})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want an error naming %s", picked, err, want)
		}
	}
}

// A pick for a template dataset the chosen apps don't use, such as one map
// recorded for an app it drops, is ignored.
func TestPlanIgnoresAPickTheAppsDontUse(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	refunds := templates.Parts{Apps: []string{"refunds.html"}}
	p, err := mapper(t, nil).Plan(context.Background(), tpl, refunds, loadCatalog(t, "camel"), templates.Mapping{Datasets: map[string]string{"ecommerce": "nosuch"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Datasets) != 1 || p.Datasets[0].Dataset != "ecommerce_refunds" {
		t.Errorf("datasets %+v", p.Datasets)
	}
}

// Complete settles what the user left open with the plan's confident
// recommendations, and leaves the rest to the user.
func TestCompleteTakesOnlyConfidentMatches(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	snake := plan(t, tpl, bothApps, loadCatalog(t, "snake"))
	m, left := snake.Complete(templates.Mapping{})
	if want := map[string]string{"ecommerce": "sales", "ecommerce_refunds": "sales"}; !maps.Equal(m.Datasets, want) {
		t.Errorf("datasets %v, want %v", m.Datasets, want)
	}
	if m.Fields["aov"] != "(net_revenue) / (orders_count)" || m.Fields["ecommerce_returns.reason"] != "returns.cause" || len(m.Fields) != 9 {
		t.Errorf("fields %v", m.Fields)
	}
	if m.Values["ecommerce_orders.status"]["completed"] != "delivered" {
		t.Errorf("values %v", m.Values)
	}
	if want := (templates.Unsettled{Values: []string{"ecommerce_returns.reason: late"}}); !reflect.DeepEqual(left, want) {
		t.Errorf("left %+v, want %+v", left, want)
	}

	// camel's grandTotal and totalRevenue are the right targets, but weak
	// ones: the user settles them. What the user gave is kept.
	camel := plan(t, tpl, bothApps, loadCatalog(t, "camel"))
	m, left = camel.Complete(templates.Mapping{Fields: map[string]string{"revenue": "refundTotal"}})
	if !slices.Equal(left.Fields, []string{"ecommerce_orders.total"}) || len(left.Datasets)+len(left.Values) != 0 {
		t.Errorf("left %+v, want only ecommerce_orders.total", left)
	}
	if _, ok := m.Fields["ecommerce_orders.total"]; ok || m.Fields["revenue"] != "refundTotal" {
		t.Errorf("fields %v", m.Fields)
	}
}

// The plan says which datasets each chosen app will list once installed, so
// the access it needs is known before the install: the user's datasets its
// template datasets map onto, the template's own with modeling, and those
// picked for an apps-only template.
func TestPlanListsEachAppsDatasets(t *testing.T) {
	tpl := fixture(t, "ecommerce")
	given := templates.Mapping{Datasets: map[string]string{"ecommerce": "sales", "ecommerce_refunds": "marketing"}}
	catalog := loadCatalog(t, "snake")
	appDatasets := func(p templates.Plan) map[string][]string {
		got := map[string][]string{}
		for _, f := range p.Parts {
			if f.Selected && f.Part == "apps" {
				got[f.Path] = f.Datasets
			}
		}
		return got
	}

	p, err := mapper(t, nil).Plan(context.Background(), tpl, bothApps, catalog, given)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := appDatasets(p), map[string][]string{"apps/overview.html": {"marketing", "sales"}, "apps/refunds.html": {"marketing"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("mapped, the apps list %v, want %v", got, want)
	}

	p = plan(t, tpl, templates.Parts{Apps: []string{"refunds.html"}, Modeling: true, Data: true}, catalog)
	if got, want := appDatasets(p), map[string][]string{"apps/refunds.html": {"ecommerce_refunds"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("with modeling, the apps list %v, want %v", got, want)
	}

	apps := templates.Template{ID: "acme/anfra-templates/catalog", Files: map[string][]byte{"apps/catalog.html": []byte(`<meta name="anfra-datasets" content="">`)}}
	p, err = mapper(t, nil).Plan(context.Background(), apps, templates.Parts{Apps: []string{"catalog.html"}}, catalog, templates.Mapping{Listed: []string{"sales", "finance"}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := appDatasets(p), map[string][]string{"apps/catalog.html": {"finance", "sales"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("apps only, the apps list %v, want %v", got, want)
	}
}
