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

func TestAskAppsTicksAndUnticks(t *testing.T) {
	apps := []string{"overview.html", "refunds.html", "trends.html"}
	input, _ := answering("1, 3")
	got, err := askApps(&bytes.Buffer{}, input, "Map", apps, []string{"overview.html", "refunds.html"})
	if want := []string{"refunds.html", "trends.html"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("askApps() = %v, %v; want %v", got, err, want)
	}
	input, _ = answering("1,2,3")
	if _, err := askApps(&bytes.Buffer{}, input, "Add", apps, apps); err == nil {
		t.Errorf("unticking every app is no error")
	}
	input, _ = answering("4")
	if _, err := askApps(&bytes.Buffer{}, input, "Add", apps, apps); err == nil {
		t.Errorf("an app number out of range is no error")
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
