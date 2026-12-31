package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/cliui"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/templates"
)

// templateQuestions ask the user in a terminal: which parts to install, which
// datasets an explorer may use, and the mapping.
type templateQuestions struct {
	asker       asker
	interactive bool
}

// asker asks one question, as cliui's Select and Checklist do.
type asker interface {
	Select(context.Context, cliui.SelectOptions) (value string, skipped bool, err error)
	Checklist(ctx context.Context, title string, rows []cliui.ChecklistRow, check func(ticked []bool) string) ([]bool, error)
}

// terminalAsker asks at a terminal: it reads keys from in and draws on out.
type terminalAsker struct {
	in  io.Reader
	out io.Writer
}

func (a terminalAsker) Select(ctx context.Context, opts cliui.SelectOptions) (string, bool, error) {
	return cliui.Select(ctx, a.in, a.out, opts)
}

func (a terminalAsker) Checklist(ctx context.Context, title string, rows []cliui.ChecklistRow, check func([]bool) string) ([]bool, error) {
	return cliui.Checklist(ctx, a.in, a.out, title, rows, check)
}

// unanswered is err as add reports it: a question the user canceled is
// interrupted, and says that add wrote nothing.
func unanswered(ctx context.Context, err error) error {
	if errors.Is(err, context.Canceled) && ctx.Err() == nil {
		return apperr.New(clierr.Interrupted, "Canceled, so nothing was written.")
	}
	return err
}

func (q templateQuestions) checklist(ctx context.Context, title string, rows []cliui.ChecklistRow, check func([]bool) string) ([]bool, error) {
	ticked, err := q.asker.Checklist(ctx, title, rows, check)
	return ticked, unanswered(ctx, err)
}

// choose asks for a name, with the cursor on suggested, so that Enter takes
// it. With nothing suggested, the cursor is on the Skip row, if there is one.
// It returns "" for a name left unmapped.
func (q templateQuestions) choose(ctx context.Context, opts cliui.SelectOptions, suggested string) (string, error) {
	switch {
	case suggested == "":
		if opts.Skip != "" {
			opts.Selected = len(opts.Choices) + 1
		}
	case len(opts.Choices) == 0:
		opts.OtherText = suggested
	default:
		opts.Selected = slices.IndexFunc(opts.Choices, func(c cliui.Choice) bool { return c.Value == suggested })
		if opts.Selected < 0 {
			opts.Choices = append([]cliui.Choice{{Label: suggested, Value: suggested}}, opts.Choices...)
			opts.Selected = 0
		}
	}
	value, skipped, err := q.asker.Select(ctx, opts)
	if err != nil || skipped {
		return "", unanswered(ctx, err)
	}
	return value, nil
}

// leaveUnmapped is the row that leaves a name unmapped.
const leaveUnmapped = "Leave it unmapped"

// parts asks which parts of t to install, as a checklist starting with ticked.
// Data goes with Modeling, so one row stands for both.
func (q templateQuestions) parts(ctx context.Context, t templates.Template, ticked templates.Parts) (templates.Parts, error) {
	shipped := t.Shipped()
	var rows []cliui.ChecklistRow
	for _, a := range shipped.Apps {
		rows = append(rows, cliui.ChecklistRow{Label: a, Ticked: slices.Contains(ticked.Apps, a)})
	}
	stack := shipped.Modeling && shipped.Data
	if stack {
		rows = append(rows, cliui.ChecklistRow{Label: "Modeling and data", Note: "so the apps run on the template's data as they are", Ticked: ticked.Modeling})
	}
	answer, err := q.checklist(ctx, "Add "+cliui.SafeText(templateName(t))+"\nTick the parts to install.", rows, func(answer []bool) string {
		if !slices.Contains(answer, true) {
			return "Tick at least one app, or the modeling and data."
		}
		return ""
	})
	if err != nil {
		return templates.Parts{}, err
	}
	picked := templates.Parts{Modeling: ticked.Modeling, Data: ticked.Data}
	for i, a := range shipped.Apps {
		if answer[i] {
			picked.Apps = append(picked.Apps, a)
		}
	}
	if stack {
		picked.Modeling = answer[len(shipped.Apps)]
		picked.Data = picked.Modeling
	}
	slices.Sort(picked.Apps)
	return picked, nil
}

// datasets asks which of repo's datasets to tick, starting with ticked.
func (q templateQuestions) datasets(ctx context.Context, title string, repo, ticked []string) ([]string, error) {
	var rows []cliui.ChecklistRow
	for _, d := range repo {
		rows = append(rows, cliui.ChecklistRow{Label: d, Ticked: slices.Contains(ticked, d)})
	}
	answer, err := q.checklist(ctx, cliui.SafeText(title), rows, nil)
	if err != nil {
		return nil, err
	}
	var picked []string
	for i, d := range repo {
		if answer[i] {
			picked = append(picked, d)
		}
	}
	return picked, nil
}

// mapping asks for what given doesn't map, in order: a dataset of the user's
// for each template dataset, then a target for each field, then for each
// model, then for each value. Each but a dataset can be left unmapped. Each
// answer is planned again with replan, so the next questions recommend
// against it.
func (q templateQuestions) mapping(ctx context.Context, replan func(templates.Mapping) (templates.Plan, error), plan templates.Plan, given templates.Mapping) (templates.Mapping, error) {
	m := templates.Mapping{Datasets: map[string]string{}, Models: map[string]string{}, Fields: map[string]string{}, Values: map[string]map[string]string{}}
	maps.Copy(m.Datasets, given.Datasets)
	maps.Copy(m.Models, given.Models)
	maps.Copy(m.Fields, given.Fields)
	for f, values := range given.Values {
		m.Values[f] = maps.Clone(values)
	}
	for _, d := range plan.Datasets {
		if _, ok := m.Datasets[d.Dataset]; ok {
			continue
		}
		var choices []cliui.Choice
		for _, c := range d.Candidates {
			choices = append(choices, cliui.Choice{Label: c.Dataset, Note: fmt.Sprintf("has %d of the %s", c.Matched, count(d.Fields, "field")), Value: c.Dataset})
		}
		name := cliui.SafeText(d.Dataset)
		u, err := q.choose(ctx, cliui.SelectOptions{
			Title:   fmt.Sprintf("Your dataset for %s\nThe apps use %s of the template's dataset %s.", name, count(d.Fields, "field"), name),
			Choices: choices,
			Other:   "Type a dataset name…",
		}, d.Target)
		if err != nil {
			return templates.Mapping{}, err
		}
		m.Datasets[d.Dataset] = u
	}
	plan, err := replan(m)
	if err != nil {
		return templates.Mapping{}, err
	}
	for _, f := range plan.Fields {
		if _, ok := m.Fields[f.Field]; ok {
			continue
		}
		title := fmt.Sprintf("Your field for %s\nA %s %s", cliui.SafeText(f.Field), f.Type, f.Kind)
		if f.Description != "" {
			title += ": " + cliui.SafeText(f.Description)
		}
		opts := cliui.SelectOptions{Title: title, Other: "Type a field or AQL…", Skip: leaveUnmapped}
		if f.Control {
			opts.Title += "\nA filter or date drill uses it, so it takes a field of yours, not an expression."
			opts.Other = "Type a field…"
			opts.Check = func(typed string) string {
				if fieldNameRe.MatchString(typed) {
					return ""
				}
				return "That isn't a field's name. A filter or date drill takes a field, such as orders.status."
			}
		}
		for _, c := range f.Candidates {
			opts.Choices = append(opts.Choices, cliui.Choice{Label: c.Target, Note: "its " + c.Reason + " matches", Value: c.Target})
		}
		target, err := q.choose(ctx, opts, f.Target)
		if err != nil {
			return templates.Mapping{}, err
		}
		if target != "" {
			m.Fields[f.Field] = target
		}
	}
	if plan, err = replan(m); err != nil {
		return templates.Mapping{}, err
	}
	for _, mp := range plan.Models {
		if _, ok := m.Models[mp.Model]; ok {
			continue
		}
		name := cliui.SafeText(mp.Model)
		target, err := q.choose(ctx, cliui.SelectOptions{
			Title: fmt.Sprintf("Your model for %s\nThe apps' queries name the model %s.", name, name),
			Other: "Type a model name…",
			Skip:  leaveUnmapped,
		}, mp.Target)
		if err != nil {
			return templates.Mapping{}, err
		}
		if target != "" {
			m.Models[mp.Model] = target
		}
	}
	for _, v := range plan.Values {
		if _, ok := m.Values[v.Field][v.Value]; ok {
			continue
		}
		title := fmt.Sprintf("Your value for %q of %s", v.Value, cliui.SafeText(v.Field))
		if v.Meaning != "" {
			title += "\n" + cliui.SafeText(v.Meaning)
		}
		opts := cliui.SelectOptions{Title: title, Other: "Type a value…", Skip: leaveUnmapped}
		for _, c := range v.Choices {
			if c != "" { // an empty value maps nothing
				opts.Choices = append(opts.Choices, cliui.Choice{Label: c, Value: c})
			}
		}
		target, err := q.choose(ctx, opts, v.Target)
		if err != nil {
			return templates.Mapping{}, err
		}
		if target != "" {
			setValue(&m, v.Field, v.Value, target)
		}
	}
	return m, nil
}
