package main

import (
	"slices"
	"testing"

	"github.com/spf13/cobra"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/usagestats"
)

// The committed lists are what the code has, so a new command or error code
// shows up in review as something anfra will send, and none is sent as "other"
// by accident.
func TestUsageStatsLists(t *testing.T) {
	var commands []string
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if usageStatsCommand(c) {
			commands = append(commands, dottedName(c))
		}
		if help := helpName(c); help != "" {
			commands = append(commands, help)
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(newRootCmd())
	sameList(t, "commands", commands)

	var codes []string
	for _, ns := range []apperr.Namespace{apperr.Generic, errcode.NS, clierr.NS} {
		for _, c := range apperr.Codes(ns) {
			codes = append(codes, c.String())
		}
	}
	sameList(t, "error_codes", codes)
}

func sameList(t *testing.T, name string, want []string) {
	t.Helper()
	slices.Sort(want)
	want = slices.Compact(want)
	got := usagestats.List(name)
	for _, v := range want {
		if !slices.Contains(got, v) {
			t.Errorf("shared/usagestats/lists/%s.txt lacks %s", name, v)
		}
	}
	for _, v := range got {
		if !slices.Contains(want, v) {
			t.Errorf("shared/usagestats/lists/%s.txt has %s, which anfra doesn't", name, v)
		}
	}
	if !slices.IsSorted(got) {
		t.Errorf("shared/usagestats/lists/%s.txt isn't sorted", name)
	}
}
