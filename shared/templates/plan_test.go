package templates_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/templates"
)

// catalog is a user's datasets, which records the values read from it.
type catalog struct {
	datasets []templates.CatalogDataset
	values   map[[2]string][]string
	read     [][2]string
}

func (c *catalog) List(context.Context) ([]templates.CatalogDataset, error) { return c.datasets, nil }

func (c *catalog) Values(_ context.Context, dataset, field string) ([]string, error) {
	c.read = append(c.read, [2]string{dataset, field})
	return c.values[[2]string{dataset, field}], nil
}

func dimension(name, label, typ string) templates.CatalogField {
	return templates.CatalogField{Name: name, Label: label, Kind: templates.Dimension, Type: typ}
}

func metric(name, label string) templates.CatalogField {
	return templates.CatalogField{Name: name, Label: label, Kind: templates.Metric, Type: "number"}
}

// usersCatalog has a sales dataset that fits the ecommerce template under
// other names, and a returns dataset that fits little of it.
func usersCatalog() *catalog {
	return &catalog{
		datasets: []templates.CatalogDataset{
			{Name: "returns", Fields: []templates.CatalogField{
				dimension("refund.statuses", "", "text"),
				dimension("refund.created_at", "", "date"),
			}},
			{Name: "sales", Fields: []templates.CatalogField{
				dimension("orders_fact.statuses", "Order statuses", "text"),
				dimension("orders_fact.status", "Status code", "number"),
				dimension("orders_fact.placed_at", "Created at", "datetime"),
				dimension("orders_fact.ID", "", "number"),
				dimension("orders_fact.note", "", "text"),
				metric("net_revenue", "Revenue"),
				metric("orderCount", ""),
				metric("margin", ""),
			}},
		},
		values: map[[2]string][]string{
			{"sales", "orders_fact.statuses"}: {"COMPLETED", "Pending", "pending ", "cancelled"},
			{"sales", "orders_fact.note"}:     {"completed", "pending"},
		},
	}
}

func overviewParts() templates.Parts {
	return templates.Parts{Apps: []string{"overview.html"}}
}

func TestPlanRecommendsNamesOfTheSameKindAndTypeThatMatch(t *testing.T) {
	c := usersCatalog()
	p, err := mapper(t).Plan(context.Background(), fixture(t, "ecommerce"), overviewParts(), c, templates.Mapping{})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Datasets) != 1 || p.Datasets[0].Dataset != "ecommerce" || p.Datasets[0].Target != "sales" ||
		!slices.Equal(p.Datasets[0].Candidates, []templates.DatasetCandidate{{Dataset: "sales", Matched: 5}, {Dataset: "returns", Matched: 1}}) {
		t.Errorf("datasets = %+v", p.Datasets)
	}
	want := map[string]string{
		"ecommerce_orders.status":     "orders_fact.statuses",  // a plural, not the number of the same name
		"ecommerce_orders.created_at": "orders_fact.placed_at", // the label
		"ecommerce_orders.id":         "orders_fact.ID",        // the case
		"revenue":                     "net_revenue",           // the label
		"total_orders":                "orderCount",            // the synonym "order count"
	}
	for _, f := range p.Fields {
		if f.Target != want[f.Field] {
			t.Errorf("%s is recommended %q (%+v), want %q", f.Field, f.Target, f.Candidates, want[f.Field])
		}
	}
	if len(p.Fields) != len(want) {
		t.Errorf("fields = %+v", p.Fields)
	}
	status := p.Fields[slices.IndexFunc(p.Fields, func(f templates.FieldPlan) bool { return f.Field == "ecommerce_orders.status" })]
	if !status.Control || !slices.Equal(status.Choices, []string{"orders_fact.note", "orders_fact.statuses"}) || status.Description == "" {
		t.Errorf("status = %+v", status)
	}
	if len(p.Models) != 1 || p.Models[0] != (templates.ModelPlan{Model: "ecommerce_orders", Target: "orders_fact", Fields: 3, Mapped: 3}) {
		t.Errorf("models = %+v", p.Models)
	}
	if len(c.read) != 0 {
		t.Errorf("read the values of %v, recommended but not confirmed", c.read)
	}

	confirmed := templates.Mapping{Datasets: map[string]string{"ecommerce": "sales"}, Fields: map[string]string{"ecommerce_orders.status": "orders_fact.statuses"}}
	if p, err = mapper(t).Plan(context.Background(), fixture(t, "ecommerce"), overviewParts(), c, confirmed); err != nil {
		t.Fatal(err)
	}
	wantValues := []templates.ValuePlan{
		{Field: "ecommerce_orders.status", Value: "completed", Meaning: "Order paid and delivered", Target: "COMPLETED", Choices: []string{"COMPLETED", "Pending", "pending ", "cancelled"}},
		{Field: "ecommerce_orders.status", Value: "pending", Target: "Pending", Choices: []string{"COMPLETED", "Pending", "pending ", "cancelled"}},
	}
	if !slices.EqualFunc(p.Values, wantValues, func(a, b templates.ValuePlan) bool {
		return a.Field == b.Field && a.Value == b.Value && a.Meaning == b.Meaning && a.Target == b.Target && slices.Equal(a.Choices, b.Choices)
	}) {
		t.Errorf("values = %+v", p.Values)
	}
	if !slices.Equal(c.read, [][2]string{{"sales", "orders_fact.statuses"}}) {
		t.Errorf("read the values of %v", c.read)
	}
	if len(p.Unmatched) != 0 {
		t.Errorf("unmatched = %+v", p.Unmatched)
	}
}

func TestPlanTakesTheGivenTargetsAndReadsOnlyTheirValues(t *testing.T) {
	c := usersCatalog()
	p, err := mapper(t).Plan(context.Background(), fixture(t, "ecommerce"), overviewParts(), c, templates.Mapping{
		Datasets: map[string]string{"ecommerce": "sales"},
		Fields:   map[string]string{"ecommerce_orders.status": "orders_fact.note"},
		Models:   map[string]string{"ecommerce_orders": "lines"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.read, [][2]string{{"sales", "orders_fact.note"}}) {
		t.Errorf("read the values of %v", c.read)
	}
	if p.Values[0].Target != "completed" || p.Models[0].Target != "lines" {
		t.Errorf("values %+v, models %+v", p.Values, p.Models)
	}
}

func TestPlanLeavesWhatNothingMatchesUnmatched(t *testing.T) {
	c := &catalog{datasets: []templates.CatalogDataset{{Name: "hr", Fields: []templates.CatalogField{dimension("people.name", "", "text")}}}}
	p, err := mapper(t).Plan(context.Background(), fixture(t, "ecommerce"), overviewParts(), c, templates.Mapping{})
	if err != nil {
		t.Fatal(err)
	}
	if p.Datasets[0].Target != "" || len(c.read) != 0 {
		t.Errorf("datasets %+v, read %v", p.Datasets, c.read)
	}
	if !slices.Contains(p.Unmatched, templates.Name{Kind: templates.DatasetName, Name: "ecommerce"}) ||
		!slices.Contains(p.Unmatched, templates.Name{Kind: templates.FieldName, Name: "revenue"}) ||
		!slices.Contains(p.Unmatched, templates.Name{Kind: templates.ModelName, Name: "ecommerce_orders"}) ||
		!slices.Contains(p.Unmatched, templates.Name{Kind: templates.ValueName, Name: "pending", Field: "ecommerce_orders.status"}) {
		t.Errorf("unmatched = %+v", p.Unmatched)
	}
}

func TestPlanListsThePartsAloneForAnInstallThatMapsNothing(t *testing.T) {
	p, err := templates.Mapper{}.Plan(context.Background(), fixture(t, "ecommerce"), templates.Parts{Apps: []string{"overview.html"}, Modeling: true, Data: true}, usersCatalog(), templates.Mapping{})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Datasets)+len(p.Fields)+len(p.Models)+len(p.Values) != 0 || len(p.Parts) == 0 {
		t.Errorf("plan = %+v", p)
	}
}

func TestPlanReadsTheValuesOfAFewFieldsAtMost(t *testing.T) {
	const n = 40
	var conditions []string
	fields := map[string]templates.Field{}
	given := templates.Mapping{Datasets: map[string]string{"shop": "warehouse"}, Fields: map[string]string{}}
	c := &catalog{datasets: []templates.CatalogDataset{{Name: "warehouse"}}}
	for i := range n {
		f := fmt.Sprintf("orders.c%d", i)
		conditions = append(conditions, f+" == 'v'")
		fields[f] = templates.Field{Kind: templates.Dimension, Type: "text", Datasets: []string{"shop"}}
		c.datasets[0].Fields = append(c.datasets[0].Fields, dimension(fmt.Sprintf("big.c%d", i), "", "text"))
		given.Fields[f] = fmt.Sprintf("big.c%d", i)
	}
	app := `<!doctype html><html><head><meta name="anfra-datasets" content="shop">
<script type="application/anfra-app">
{ "queries": { "q": { "dataset": "shop", "aql": ` + "`orders | filter(" + strings.Join(conditions, " and ") + ")`" + ` } } }
</script></head><body></body></html>`
	tpl := shop(app)
	tpl.Fields = fields
	if _, err := mapper(t).Plan(context.Background(), tpl, templates.Parts{Apps: []string{"paid.html"}}, c, given); err != nil {
		t.Fatal(err)
	}
	if len(c.read) != 20 {
		t.Errorf("one plan read the values of %d fields", len(c.read))
	}
}
