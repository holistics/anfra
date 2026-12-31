package main

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/cliui"
	"github.com/holistics/anfra/shared/templates"
)

// scriptedAsker answers questions in order, and records what each showed.
type scriptedAsker struct {
	t       *testing.T
	answers []func(*testing.T, cliui.SelectOptions) (string, bool, error)
	asked   []cliui.SelectOptions
	// ticks are a checklist's answer, nil to leave its rows as they are.
	ticks    []bool
	rows     []cliui.ChecklistRow
	problem  string
	canceled bool
}

// pressEnter answers with the row the cursor starts on, as Enter does.
func pressEnter(t *testing.T, o cliui.SelectOptions) (string, bool, error) {
	switch {
	case o.Selected < len(o.Choices):
		return o.Choices[o.Selected].Value, false, nil
	case o.Selected == len(o.Choices) && o.OtherText != "":
		return o.OtherText, false, nil
	case o.Selected == len(o.Choices)+1 && o.Skip != "":
		return "", true, nil
	}
	t.Errorf("Enter answers nothing on %q", o.Title)
	return "", false, context.Canceled
}

// pickRow answers with the choice labeled label.
func pickRow(label string) func(*testing.T, cliui.SelectOptions) (string, bool, error) {
	return func(t *testing.T, o cliui.SelectOptions) (string, bool, error) {
		for _, c := range o.Choices {
			if c.Label == label {
				return c.Value, false, nil
			}
		}
		t.Errorf("%q has no row %q", o.Title, label)
		return "", false, context.Canceled
	}
}

// typed answers with text typed at the entry, which its check accepts.
func typed(text string) func(*testing.T, cliui.SelectOptions) (string, bool, error) {
	return func(t *testing.T, o cliui.SelectOptions) (string, bool, error) {
		if o.Check != nil && o.Check(text) != "" {
			t.Errorf("%q refused %q: %s", o.Title, text, o.Check(text))
		}
		return text, false, nil
	}
}

func skip(*testing.T, cliui.SelectOptions) (string, bool, error) { return "", true, nil }

func (a *scriptedAsker) Select(_ context.Context, o cliui.SelectOptions) (string, bool, error) {
	a.asked = append(a.asked, o)
	if a.canceled {
		return "", false, context.Canceled
	}
	if len(a.answers) == 0 {
		return pressEnter(a.t, o)
	}
	answer := a.answers[0]
	a.answers = a.answers[1:]
	return answer(a.t, o)
}

func (a *scriptedAsker) Checklist(_ context.Context, _ string, rows []cliui.ChecklistRow, check func([]bool) string) ([]bool, error) {
	a.rows = rows
	ticked := a.ticks
	if ticked == nil {
		for _, r := range rows {
			ticked = append(ticked, r.Ticked)
		}
	}
	if check != nil {
		if a.problem = check(ticked); a.problem != "" {
			return nil, context.Canceled // Enter is refused, so the user gives up
		}
	}
	return ticked, nil
}

func TestTemplateQuestionsAskDatasetsFieldsModelsThenValues(t *testing.T) {
	plan := templates.Plan{
		Datasets: []templates.DatasetPlan{{Dataset: "ecommerce", Fields: 3, Candidates: []templates.DatasetCandidate{{Dataset: "sales", Matched: 2}}, Target: "sales"}},
		Fields: []templates.FieldPlan{
			{Field: "orders.status", Kind: templates.Dimension, Type: "text", Control: true, Candidates: []templates.Candidate{{Target: "orders_fact.order_status", Reason: "label"}}, Target: "orders_fact.order_status"},
			{Field: "revenue", Kind: templates.Metric, Type: "number"},
			{Field: "orders.id", Kind: templates.Dimension, Type: "number"},
		},
		Models: []templates.ModelPlan{{Model: "orders", Target: "orders_fact"}},
		Values: []templates.ValuePlan{{Field: "orders.status", Value: "completed", Choices: []string{"Complete", "Pending"}}},
	}
	asker := &scriptedAsker{t: t, answers: []func(*testing.T, cliui.SelectOptions) (string, bool, error){
		pressEnter,
		typed("orders_fact.status"),
		typed("sum(orders_fact.amount)"),
		skip,
		pressEnter,
		pickRow("Complete"),
	}}
	q := templateQuestions{asker: asker, interactive: true}
	var replanned []templates.Mapping
	m, err := q.mapping(context.Background(), func(m templates.Mapping) (templates.Plan, error) {
		replanned = append(replanned, m)
		return plan, nil
	}, plan, templates.Mapping{})
	if err != nil {
		t.Fatal(err)
	}
	want := templates.Mapping{
		Datasets: map[string]string{"ecommerce": "sales"},
		Models:   map[string]string{"orders": "orders_fact"},
		Fields:   map[string]string{"orders.status": "orders_fact.status", "revenue": "sum(orders_fact.amount)"},
		Values:   map[string]map[string]string{"orders.status": {"completed": "Complete"}},
	}
	if !maps.Equal(m.Datasets, want.Datasets) || !maps.Equal(m.Models, want.Models) || !maps.Equal(m.Fields, want.Fields) || !maps.Equal(m.Values["orders.status"], want.Values["orders.status"]) {
		t.Errorf("mapping %+v, want %+v", m, want)
	}
	if len(asker.asked) != 6 || len(replanned) != 2 || replanned[0].Datasets["ecommerce"] != "sales" {
		t.Fatalf("asked %+v, replanned %+v", asker.asked, replanned)
	}
	control := asker.asked[1]
	if !strings.Contains(control.Title, "A filter or date drill uses it") || control.Check == nil || !strings.Contains(control.Check("sum(x) + 1"), "That isn't a field's name") {
		t.Errorf("a control's field asked as %+v", control)
	}
	if metric := asker.asked[2]; metric.Check != nil {
		t.Errorf("a metric takes AQL, but %q checks what is typed", metric.Title)
	}

	canceled := &scriptedAsker{t: t, canceled: true}
	q.asker = canceled
	_, err = q.mapping(context.Background(), func(templates.Mapping) (templates.Plan, error) {
		t.Error("replanned after a canceled dataset")
		return plan, nil
	}, plan, templates.Mapping{})
	if err == nil || !strings.Contains(err.Error(), "nothing was written") || len(canceled.asked) != 1 {
		t.Errorf("a canceled question gave %v after %d questions", err, len(canceled.asked))
	}
}

func TestTemplateQuestionsEnterTakesTheSuggestion(t *testing.T) {
	plan := templates.Plan{
		Fields: []templates.FieldPlan{
			{Field: "revenue", Kind: templates.Metric, Type: "number", Candidates: []templates.Candidate{{Target: "sales.total", Reason: "label"}}, Target: "sales.net"},
			{Field: "cost", Kind: templates.Metric, Type: "number", Candidates: []templates.Candidate{{Target: "sales.cost", Reason: "name"}}},
		},
		Models: []templates.ModelPlan{{Model: "orders", Target: "orders_fact"}, {Model: "users"}},
		Values: []templates.ValuePlan{{Field: "orders.status", Value: "completed", Choices: []string{"Pending", "Complete"}, Target: "Complete"}},
	}
	q := templateQuestions{asker: &scriptedAsker{t: t}, interactive: true}
	m, err := q.mapping(context.Background(), func(templates.Mapping) (templates.Plan, error) { return plan, nil }, plan, templates.Mapping{})
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(m.Fields, map[string]string{"revenue": "sales.net"}) || !maps.Equal(m.Models, map[string]string{"orders": "orders_fact"}) || m.Values["orders.status"]["completed"] != "Complete" {
		t.Errorf("Enter at each question mapped %+v", m)
	}
}

func TestTemplateQuestionsTakeANumberAsTheValuePicked(t *testing.T) {
	plan := templates.Plan{Values: []templates.ValuePlan{
		{Field: "orders.priority", Value: "high", Choices: []string{"3", "1", "2"}},
	}}
	q := templateQuestions{asker: &scriptedAsker{t: t, answers: []func(*testing.T, cliui.SelectOptions) (string, bool, error){pickRow("1")}}, interactive: true}
	m, err := q.mapping(context.Background(), func(templates.Mapping) (templates.Plan, error) { return plan, nil }, plan, templates.Mapping{})
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Values["orders.priority"]["high"]; got != "1" {
		t.Errorf("picking 1 of 3, 1, 2 mapped onto %q", got)
	}
}

func TestTemplateQuestionsTickPartsAndDatasets(t *testing.T) {
	tmpl := templates.Template{ID: "acme/templates/sales", Files: map[string][]byte{
		"apps/a.html": nil, "apps/b.html": nil, "models/m.model.aml": nil, "example-data/d.duckdb": nil,
	}}
	shipped := tmpl.Shipped()
	if len(shipped.Apps) != 2 || !shipped.Modeling || !shipped.Data {
		t.Fatalf("the template ships %+v", shipped)
	}
	asker := &scriptedAsker{t: t, ticks: []bool{false, true, true}}
	q := templateQuestions{asker: asker, interactive: true}
	parts, err := q.parts(context.Background(), tmpl, templates.Parts{Apps: shipped.Apps})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(parts.Apps, []string{"b.html"}) || !parts.Modeling || !parts.Data {
		t.Errorf("parts %+v", parts)
	}

	asker.ticks = []bool{false, false, false}
	if _, err := q.parts(context.Background(), tmpl, parts); err == nil || !strings.Contains(asker.problem, "Tick at least one app") {
		t.Errorf("nothing ticked gave %v, and showed %q", err, asker.problem)
	}

	asker.ticks = []bool{true, false}
	got, err := q.datasets(context.Background(), "Datasets", []string{"finance", "sales"}, []string{"sales"})
	if err != nil || !slices.Equal(got, []string{"finance"}) {
		t.Errorf("datasets %v, %v", got, err)
	}
}
