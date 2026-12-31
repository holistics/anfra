package main

import (
	"bytes"
	"context"
	"maps"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/templates"
)

// answering is an Input that gives answers in order, and records each
// question.
func answering(answers ...string) (func(string) (string, bool), *[]string) {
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
	var out bytes.Buffer
	input, asked := answering("", "sum(x) + 1", "orders_fact.status", "sum(orders_fact.amount)", "-", "", "1")
	q := templateQuestions{out: &out, input: input, interactive: true}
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
	if !strings.Contains(out.String(), "A filter or date drill uses it") || !strings.Contains(out.String(), "That isn't a field's name") {
		t.Errorf("asked:\n%s", out.String())
	}
	if len(*asked) != 7 || len(replanned) != 2 || replanned[0].Datasets["ecommerce"] != "sales" {
		t.Errorf("asked %q, replanned %+v", *asked, replanned)
	}

	none := plan
	none.Datasets = []templates.DatasetPlan{{Dataset: "ecommerce"}}
	input, _ = answering("")
	q.input = input
	if _, err := q.mapping(context.Background(), func(templates.Mapping) (templates.Plan, error) { return none, nil }, none, templates.Mapping{}); err == nil {
		t.Error("a dataset left unmapped")
	}
}

func TestTemplateQuestionsTakeANumberAsAValueWhenAValueIsOne(t *testing.T) {
	plan := templates.Plan{Values: []templates.ValuePlan{
		{Field: "orders.priority", Value: "high", Choices: []string{"3", "1", "2"}},
		{Field: "orders.status", Value: "completed", Choices: []string{"Complete", "Pending"}},
	}}
	var out bytes.Buffer
	input, asked := answering("1", "2")
	q := templateQuestions{out: &out, input: input, interactive: true}
	m, err := q.mapping(context.Background(), func(templates.Mapping) (templates.Plan, error) { return plan, nil }, plan, templates.Mapping{})
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Values["orders.priority"]["high"]; got != "1" {
		t.Errorf("1 for a priority listed as 3, 1, 2 mapped onto %q, want 1", got)
	}
	if got := m.Values["orders.status"]["completed"]; got != "Pending" {
		t.Errorf("2 for a status mapped onto %q, want the second choice, Pending", got)
	}
	if strings.Contains((*asked)[0], "by number") || !strings.Contains((*asked)[1], "by number") {
		t.Errorf("asked %q", *asked)
	}
}
