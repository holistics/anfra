package main

import (
	"cmp"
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

// askApps shows a template's apps as a checklist, all ticked, and asks which
// to leave out.
func askApps(out io.Writer, input publish.Input, title string, apps, ticked []string) ([]string, error) {
	fmt.Fprintf(out, "%s\n  Apps\n", cliui.SafeText(title))
	for i, a := range apps {
		mark := "[ ]"
		if slices.Contains(ticked, a) {
			mark = "[x]"
		}
		fmt.Fprintf(out, "    %s %d. %s\n", mark, i+1, cliui.SafeText(a))
	}
	answer, _ := input("Apps to tick or untick, by number, such as 2 or 1,3 (Enter: as they are):")
	picked := slices.Clone(ticked)
	for _, n := range strings.FieldsFunc(answer, func(r rune) bool { return r == ',' || r == ' ' }) {
		i, err := strconv.Atoi(n)
		if err != nil || i < 1 || i > len(apps) {
			return nil, clierr.Precondition("%s isn't the number of an app: they are 1 to %d.", n, len(apps))
		}
		if j := slices.Index(picked, apps[i-1]); j >= 0 {
			picked = slices.Delete(picked, j, j+1)
		} else {
			picked = append(picked, apps[i-1])
		}
	}
	if len(picked) == 0 {
		return nil, clierr.Precondition("No app is ticked, so nothing was changed. Tick at least one.")
	}
	slices.Sort(picked)
	return picked, nil
}

// mappingQuestions ask the user for a mapping, from a plan: a dataset of
// theirs for each template dataset, then a target for each field, then a
// value for each literal. What given maps isn't asked; what prior maps is
// the default answer, else the plan's recommendation.
type mappingQuestions struct {
	out   io.Writer
	input publish.Input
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

// datasets asks for a dataset of the user's for each template dataset, and
// reports whether any differs from the one the plan's fields were planned
// against.
func (q mappingQuestions) datasets(p templates.Plan, prior, given templates.Mapping) (map[string]string, bool, error) {
	picked := map[string]string{}
	maps.Copy(picked, given.Datasets)
	replan := false
	for _, d := range p.Datasets {
		if u, ok := given.Datasets[d.Dataset]; ok {
			replan = replan || u != d.Chosen
			continue
		}
		def := cmp.Or(prior.Datasets[d.Dataset], d.Chosen)
		var choices []string
		fmt.Fprintf(q.out, "\nTemplate dataset %s (%s):\n", cliui.SafeText(d.Dataset), count(d.Fields, "field"))
		for i, c := range d.Candidates {
			choices = append(choices, c.Dataset)
			fmt.Fprintf(q.out, "  %d. %s: %d of %d fields\n", i+1, cliui.SafeText(c.Dataset), c.Covered, d.Fields)
		}
		question := "Your dataset for " + d.Dataset + ", by number or name"
		if def != "" {
			question += " (Enter: " + def + ")"
		}
		answer, _ := q.input(question + ":")
		u := pick(answer, choices, def)
		if u == "" {
			return nil, false, clierr.Precondition("No dataset of yours for the template dataset %s, so nothing was changed. Run again and name one, or pass --dataset %s=<your dataset>.", d.Dataset, d.Dataset)
		}
		picked[d.Dataset] = u
		replan = replan || u != d.Chosen
	}
	return picked, replan, nil
}

// targets asks for a target for each field, fields with no candidate first.
func (q mappingQuestions) targets(p templates.Plan, prior, given templates.Mapping) (templates.Mapping, error) {
	m := merged(templates.Mapping{}, given)
	order := slices.Clone(p.Fields)
	slices.SortStableFunc(order, func(a, b templates.FieldPlan) int {
		return cmpBool(len(a.Candidates) > 0, len(b.Candidates) > 0)
	})
	for _, f := range order {
		if _, ok := given.Fields[f.Field]; ok {
			continue
		}
		var choices []string
		def := prior.Fields[f.Field]
		fmt.Fprintf(q.out, "\nField %s, a %s %s", cliui.SafeText(f.Field), f.Type, f.Kind)
		if f.Description != "" {
			fmt.Fprintf(q.out, ": %s", cliui.SafeText(f.Description))
		}
		fmt.Fprintln(q.out)
		for i, c := range f.Candidates {
			choices = append(choices, c.Target)
			fmt.Fprintf(q.out, "  %d. %s  %d, %s\n", i+1, cliui.SafeText(c.Target), c.Score, cliui.SafeText(c.Reason))
		}
		if len(choices) == 0 {
			fmt.Fprintln(q.out, "  No field of yours matches it.")
		}
		if def == "" && len(choices) > 0 {
			def = choices[0]
		}
		question := "Target for " + f.Field + ", by number, or AQL"
		if def != "" {
			question += " (Enter: " + def + ")"
		}
		answer, _ := q.input(question + ":")
		target := pick(answer, choices, def)
		if target == "" {
			return templates.Mapping{}, clierr.Precondition("No target for the field %s, so nothing was changed. Run again and type AQL for it, or pass --field %s=<target>.", f.Field, f.Field)
		}
		m.Fields[f.Field] = target
	}
	return m, nil
}

// valuesStale reports whether a field of m has a target other than the one
// p matched its values among, so a plan against m's targets matches them.
func valuesStale(p templates.Plan, m templates.Mapping) bool {
	return slices.ContainsFunc(p.Fields, func(f templates.FieldPlan) bool {
		return len(f.Values) > 0 && m.Fields[f.Field] != f.ValuesOf
	})
}

// values asks, into m, for each value the apps' AQL compares a field with,
// offering p's match among the values of the field's target.
func (q mappingQuestions) values(p templates.Plan, prior, given, m templates.Mapping) templates.Mapping {
	for _, f := range p.Fields {
		for _, v := range f.Values {
			if _, ok := given.Values[f.Field][v.Literal]; ok {
				continue
			}
			def := cmp.Or(prior.Values[f.Field][v.Literal], v.Match, v.Literal)
			question := fmt.Sprintf("Your value for %s's '%s'", f.Field, v.Literal)
			if v.Match == "" {
				question += ", which has no match in your data"
			}
			answer, _ := q.input(fmt.Sprintf("%s (Enter: %s):", question, def))
			value := cmp.Or(answer, def)
			if value == v.Literal && prior.Values[f.Field][v.Literal] == "" {
				continue
			}
			if m.Values[f.Field] == nil {
				m.Values[f.Field] = map[string]string{}
			}
			m.Values[f.Field][v.Literal] = value
		}
	}
	return m
}

func cmpBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}
