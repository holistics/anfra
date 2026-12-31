package main

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/cliui"
	"github.com/holistics/anfra/internal/publish"
	"github.com/holistics/anfra/shared/templates"
)

// templateQuestions ask the user in a terminal: which parts to install, which
// datasets an explorer may use, and the mapping.
type templateQuestions struct {
	out         io.Writer
	input       publish.Input
	interactive bool
}

// unmappedAnswer is what the user types to leave a name unmapped.
const unmappedAnswer = "-"

// toggled are the rows of a checklist an answer ticks or unticks, by number
// from 1 to last.
func toggled(answer string, last int) ([]int, error) {
	var rows []int
	for _, n := range strings.FieldsFunc(answer, func(r rune) bool { return r == ',' || r == ' ' }) {
		i, err := strconv.Atoi(n)
		if err != nil || i < 1 || i > last {
			return nil, clierr.Precondition("%s isn't the number of a row, so nothing was changed. The rows are 1 to %d.", n, last)
		}
		rows = append(rows, i)
	}
	return rows, nil
}

func mark(on bool) string {
	if on {
		return "[x]"
	}
	return "[ ]"
}

// parts shows the parts of t as a checklist, starting with ticked, and asks
// which to tick or untick. Data goes with Modeling: unticking one unticks the
// other.
func (q templateQuestions) parts(t templates.Template, ticked templates.Parts) (templates.Parts, error) {
	shipped := t.Shipped()
	fmt.Fprintf(q.out, "Add %s\n  Apps\n", cliui.SafeText(templateName(t)))
	for i, a := range shipped.Apps {
		fmt.Fprintf(q.out, "    %s %d. %s\n", mark(slices.Contains(ticked.Apps, a)), i+1, cliui.SafeText(a))
	}
	stackRow := 0
	if shipped.Modeling && shipped.Data {
		stackRow = len(shipped.Apps) + 1
		fmt.Fprintf(q.out, "  %s %d. Modeling and data, so the apps run on the template's data as they are\n", mark(ticked.Modeling), stackRow)
	}
	answer, _ := q.input("Parts to tick or untick, by number, such as 2 or 1,3 (Enter: as they are):")
	rows, err := toggled(answer, max(stackRow, len(shipped.Apps)))
	if err != nil {
		return templates.Parts{}, err
	}
	picked := templates.Parts{Apps: slices.Clone(ticked.Apps), Modeling: ticked.Modeling, Data: ticked.Data}
	for _, i := range rows {
		if i == stackRow {
			picked.Modeling, picked.Data = !picked.Modeling, !picked.Modeling
			continue
		}
		if j := slices.Index(picked.Apps, shipped.Apps[i-1]); j >= 0 {
			picked.Apps = slices.Delete(picked.Apps, j, j+1)
		} else {
			picked.Apps = append(picked.Apps, shipped.Apps[i-1])
		}
	}
	slices.Sort(picked.Apps)
	if len(picked.Apps) == 0 && !picked.Modeling {
		return templates.Parts{}, clierr.Precondition("Nothing is ticked, so nothing was installed. Tick at least one app, or the modeling and data.")
	}
	return picked, nil
}

// datasets shows repo's datasets as a checklist, starting with ticked, and
// asks which to tick or untick.
func (q templateQuestions) datasets(title string, repo, ticked []string) ([]string, error) {
	fmt.Fprintf(q.out, "%s\n", cliui.SafeText(title))
	for i, d := range repo {
		fmt.Fprintf(q.out, "  %s %d. %s\n", mark(slices.Contains(ticked, d)), i+1, cliui.SafeText(d))
	}
	answer, _ := q.input("Datasets to tick or untick, by number, such as 2 or 1,3 (Enter: as they are):")
	rows, err := toggled(answer, len(repo))
	if err != nil {
		return nil, err
	}
	picked := slices.Clone(ticked)
	for _, i := range rows {
		if j := slices.Index(picked, repo[i-1]); j >= 0 {
			picked = slices.Delete(picked, j, j+1)
		} else {
			picked = append(picked, repo[i-1])
		}
	}
	return slices.Compact(slices.Sorted(slices.Values(picked))), nil
}

// pick is an answer to a question listing choices: a choice by number, or
// what the user typed; def when they typed nothing.
func pick(answer string, choices []string, def string) string {
	if answer == "" {
		return def
	}
	if i, err := strconv.Atoi(answer); err == nil && i >= 1 && i <= len(choices) {
		return choices[i-1]
	}
	return answer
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
		var choices []string
		fmt.Fprintf(q.out, "\nTemplate dataset %s, %s the apps use:\n", cliui.SafeText(d.Dataset), count(d.Fields, "field"))
		for i, c := range d.Candidates {
			choices = append(choices, c.Dataset)
			fmt.Fprintf(q.out, "  %d. %s, which has %d of them\n", i+1, cliui.SafeText(c.Dataset), c.Matched)
		}
		ask := "Your dataset for " + d.Dataset + ", by number or name:"
		if d.Target != "" {
			ask = question("Your dataset for "+d.Dataset+", by number or name", d.Target)
		}
		answer, _ := q.input(ask)
		u := pick(answer, choices, d.Target)
		if u == "" || u == unmappedAnswer {
			return templates.Mapping{}, clierr.Precondition("No dataset of yours for the template's dataset %s, so nothing was written. Every template dataset must map onto one of yours. Run add again and name one, or pass --dataset %s=<your dataset>.", d.Dataset, d.Dataset)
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
		fmt.Fprintf(q.out, "\nField %s, a %s %s", cliui.SafeText(f.Field), f.Type, f.Kind)
		if f.Description != "" {
			fmt.Fprintf(q.out, ": %s", cliui.SafeText(f.Description))
		}
		fmt.Fprintln(q.out)
		if f.Control {
			fmt.Fprintln(q.out, "  A filter or date drill uses it, so it takes a field of yours, not an expression.")
		}
		var choices []string
		for i, c := range f.Candidates {
			choices = append(choices, c.Target)
			fmt.Fprintf(q.out, "  %d. %s, its %s matches\n", i+1, cliui.SafeText(c.Target), cliui.SafeText(c.Reason))
		}
		ask := "Your field for " + f.Field + ", by number or name"
		if !f.Control {
			ask += ", or AQL"
		}
		for {
			answer, _ := q.input(question(ask+", or - to leave it unmapped", f.Target))
			target := pick(answer, choices, f.Target)
			if target == "" || target == unmappedAnswer {
				break
			}
			if f.Control && !fieldNameRe.MatchString(target) {
				fmt.Fprintln(q.out, "  That isn't a field's name. A filter or date drill takes a field, such as orders.status.")
				continue
			}
			m.Fields[f.Field] = target
			break
		}
	}
	if plan, err = replan(m); err != nil {
		return templates.Mapping{}, err
	}
	for _, mp := range plan.Models {
		if _, ok := m.Models[mp.Model]; ok {
			continue
		}
		answer, _ := q.input(question(fmt.Sprintf("\nThe apps' queries name the model %s. Your model for it, or - to leave it unmapped", mp.Model), mp.Target))
		if target := pick(answer, nil, mp.Target); target != "" && target != unmappedAnswer {
			m.Models[mp.Model] = target
		}
	}
	for _, v := range plan.Values {
		if _, ok := m.Values[v.Field][v.Value]; ok {
			continue
		}
		fmt.Fprintf(q.out, "\nValue %q of %s", v.Value, cliui.SafeText(v.Field))
		if v.Meaning != "" {
			fmt.Fprintf(q.out, ": %s", cliui.SafeText(v.Meaning))
		}
		fmt.Fprintln(q.out)
		// A number is a value when any value is one, never a row.
		numbered := !slices.ContainsFunc(v.Choices, isInt)
		for i, c := range v.Choices {
			if numbered {
				fmt.Fprintf(q.out, "  %d. %s\n", i+1, cliui.SafeText(c))
			} else {
				fmt.Fprintf(q.out, "  - %s\n", cliui.SafeText(c))
			}
		}
		ask, choices := "Your value for it, as it is", []string(nil)
		if numbered {
			ask, choices = "Your value for it, by number or as it is", v.Choices
		}
		answer, _ := q.input(question(ask+", or - to leave it unmapped", v.Target))
		if target := pick(answer, choices, v.Target); target != "" && target != unmappedAnswer {
			setValue(&m, v.Field, v.Value, target)
		}
	}
	return m, nil
}

// isInt is whether s is a whole number, which a question's answer would read
// as a row.
func isInt(s string) bool {
	_, err := strconv.Atoi(s)
	return err == nil
}

// question is ask, with def as the answer Enter gives, if there's one.
func question(ask, def string) string {
	if def == "" {
		return ask + " (Enter: leave it unmapped):"
	}
	return ask + " (Enter: " + def + "):"
}
