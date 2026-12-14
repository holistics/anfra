package main

import (
	"bytes"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/publish"
	"github.com/holistics/anfra/shared/templates"
)

// answering answers each question with the next of answers, and records
// the questions.
func answering(answers ...string) (publish.Input, *[]string) {
	var asked []string
	return func(q string) (string, bool) {
		asked = append(asked, q)
		if len(answers) == 0 {
			return "", true
		}
		a := answers[0]
		answers = answers[1:]
		return a, true
	}, &asked
}

// fields asks q for the targets, then the values, as installMapping does
// when the targets leave the plan's values as they are.
func fields(q mappingQuestions, p templates.Plan, prior, given templates.Mapping) (templates.Mapping, error) {
	m, err := q.targets(p, prior, given)
	if err != nil {
		return templates.Mapping{}, err
	}
	return q.values(p, prior, given, m), nil
}

var askedPlan = templates.Plan{
	Datasets: []templates.DatasetRanking{
		{Dataset: "ecommerce", Fields: 2, Candidates: []templates.DatasetCandidate{{Dataset: "sales", Covered: 2}, {Dataset: "shop", Covered: 1}}, Chosen: "sales"},
		{Dataset: "ecommerce_refunds", Fields: 1, Candidates: []templates.DatasetCandidate{{Dataset: "refunds", Covered: 1}}, Chosen: "refunds"},
	},
	Fields: []templates.FieldPlan{
		{Field: "aov", Kind: templates.Metric, Type: "number"},
		{Field: "ecommerce_orders.status", Kind: templates.Dimension, Type: "text",
			Candidates: []templates.Candidate{{Target: "orders.status", Score: 83}, {Target: "orders.state", Score: 60}},
			Values:     []templates.ValuePlan{{Literal: "completed", Match: "delivered"}, {Literal: "pending"}}, ValuesOf: "orders.status"},
		{Field: "revenue", Kind: templates.Metric, Type: "number", Candidates: []templates.Candidate{{Target: "net_revenue", Score: 70}}},
	},
}

func TestMappingQuestionsAskWhatTheFlagsLeave(t *testing.T) {
	input, asked := answering("2", "", "net_revenue / orders_count", "2", "", "open")
	q := mappingQuestions{out: &bytes.Buffer{}, input: input}
	given := templates.Mapping{Fields: map[string]string{"revenue": "gross"}}

	picked, replan, err := q.datasets(askedPlan, templates.Mapping{}, given)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"ecommerce": "shop", "ecommerce_refunds": "refunds"}; !maps.Equal(picked, want) || !replan {
		t.Errorf("picked %v (replan %v), want %v", picked, replan, want)
	}
	m, err := fields(q, askedPlan, templates.Mapping{}, given)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"aov": "net_revenue / orders_count", "ecommerce_orders.status": "orders.state", "revenue": "gross"}; !maps.Equal(m.Fields, want) {
		t.Errorf("fields %v, want %v", m.Fields, want)
	}
	if !valuesStale(askedPlan, m) {
		t.Errorf("orders.state, picked over orders.status, keeps the values matched among orders.status")
	}
	if want := map[string]string{"completed": "delivered", "pending": "open"}; !maps.Equal(m.Values["ecommerce_orders.status"], want) {
		t.Errorf("values %v, want %v", m.Values, want)
	}
	// The field with no candidate first; revenue, which a flag maps, never.
	if len(*asked) != 6 || !strings.Contains((*asked)[2], "aov") || slices.ContainsFunc(*asked, func(q string) bool { return strings.Contains(q, "revenue,") }) {
		t.Errorf("asked %q", *asked)
	}
}

// map asks again with the recorded answers as the defaults.
func TestMappingQuestionsDefaultToThePriorMapping(t *testing.T) {
	input, _ := answering()
	q := mappingQuestions{out: &bytes.Buffer{}, input: input}
	prior := templates.Mapping{
		Datasets: map[string]string{"ecommerce": "shop"},
		Fields:   map[string]string{"aov": "avg_order", "revenue": "gross"},
		Values:   map[string]map[string]string{"ecommerce_orders.status": {"completed": "done"}},
	}
	picked, _, err := q.datasets(askedPlan, prior, templates.Mapping{})
	if err != nil || picked["ecommerce"] != "shop" {
		t.Errorf("picked %v, %v", picked, err)
	}
	m, err := fields(q, askedPlan, prior, templates.Mapping{})
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"aov": "avg_order", "ecommerce_orders.status": "orders.status", "revenue": "gross"}; !maps.Equal(m.Fields, want) {
		t.Errorf("fields %v, want %v", m.Fields, want)
	}
	if want := map[string]string{"completed": "done"}; !maps.Equal(m.Values["ecommerce_orders.status"], want) {
		t.Errorf("values %v, want %v: pending, kept as it is, isn't recorded", m.Values, want)
	}
}

func TestMappingQuestionsFailOnAFieldLeftWithNoTarget(t *testing.T) {
	input, _ := answering("")
	q := mappingQuestions{out: &bytes.Buffer{}, input: input}
	if _, err := fields(q, askedPlan, templates.Mapping{}, templates.Mapping{}); err == nil || !strings.Contains(err.Error(), "--field aov=") {
		t.Errorf("fields() = %v, want it to name aov and its flag", err)
	}
}

func TestAskPartsTicksAndUnticks(t *testing.T) {
	stack := map[string][]byte{"models/m.model.aml": nil, "example-data/d.duckdb": make([]byte, 2048)}
	tpl := func(apps ...string) templates.Template {
		files := maps.Clone(stack)
		for _, a := range apps {
			files["apps/"+a] = nil
		}
		return templates.Template{Files: files}
	}
	full := tpl("overview.html", "refunds.html", "trends.html")
	ask := func(answer string, ticked templates.Parts) (templates.Parts, string, error) {
		input, _ := answering(answer)
		var out bytes.Buffer
		got, err := askParts(&out, input, "Add", full, ticked)
		return got, out.String(), err
	}
	some := templates.Parts{Apps: []string{"overview.html", "refunds.html"}}

	got, out, err := ask("1, 3", some)
	if err != nil || !slices.Equal(got.Apps, []string{"refunds.html", "trends.html"}) || got.Modeling {
		t.Errorf("askParts() = %+v, %v", got, err)
	}
	if !strings.Contains(out, "[ ] 4. Modeling   models/m.model.aml") || !strings.Contains(out, "[ ] 5. Data       example-data/d.duckdb (2 KB), needs Modeling") || !strings.Contains(out, "phase 2") {
		t.Errorf("the checklist:\n%s", out)
	}
	if got, _, err := ask("4,5", some); err != nil || !got.Modeling || !got.Data {
		t.Errorf("ticking Modeling and Data: %+v, %v", got, err)
	}
	whole := templates.Parts{Apps: full.Shipped().Apps, Modeling: true, Data: true}
	if got, _, err := ask("4", whole); err != nil || got.Modeling || got.Data {
		t.Errorf("unticking Modeling leaves %+v, %v; want Data unticked too", got, err)
	}
	if got, _, err := ask("1,2,3", whole); err != nil || len(got.Apps) != 0 || !got.Modeling {
		t.Errorf("the stack alone: %+v, %v", got, err)
	}
	for answer, ticked := range map[string]templates.Parts{
		"1,2":     some,  // nothing ticked
		"4":       some,  // modeling alone: phase 2
		"5":       whole, // modeling alone: phase 2
		"6":       some,  // out of range
		"1,2,3,4": whole, // nothing ticked: Modeling's untick takes Data
	} {
		if got, _, err := ask(answer, ticked); err == nil {
			t.Errorf("%q from %+v is no error: %+v", answer, ticked, got)
		}
	}
}

// A literal with no match in the user's data is flagged, never guessed.
func TestMappingQuestionsFlagAValueWithNoMatch(t *testing.T) {
	input, asked := answering("x", "x", "x")
	q := mappingQuestions{out: &bytes.Buffer{}, input: input}
	if _, err := fields(q, askedPlan, templates.Mapping{}, templates.Mapping{}); err != nil {
		t.Fatal(err)
	}
	var completed, pending string
	for _, a := range *asked {
		switch {
		case strings.Contains(a, "'completed'"):
			completed = a
		case strings.Contains(a, "'pending'"):
			pending = a
		}
	}
	if !strings.Contains(pending, "no match in your data") || strings.Contains(completed, "no match") {
		t.Errorf("asked %q and %q", completed, pending)
	}
}
