package main

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/spf13/pflag"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/shared/apikit"
)

// restrictToEnv is --restrict-to, when the flag isn't given.
const restrictToEnv = "ANFRA_RESTRICT_TO"

// restriction is what anfra serve's callers are limited to (--restrict-to),
// for a server other people reach. "" for none.
type restriction string

// usingDatasets limits callers to looking at and querying datasets, in AQL,
// with nothing that deletes or overwrites anything on the server.
const usingDatasets restriction = "using-datasets"

// restrictions are the values --restrict-to takes.
var restrictions = []restriction{usingDatasets}

// restrictTo is --restrict-to when given, and otherwise ANFRA_RESTRICT_TO: the
// flag wins, so a command line can turn off what the environment turns on,
// with --restrict-to= (empty). It refuses a value it doesn't know, naming
// where it came from.
func restrictTo(flags *pflag.FlagSet) (restriction, error) {
	from, raw := restrictToEnv, os.Getenv(restrictToEnv)
	if flags.Changed("restrict-to") {
		from, raw = "--restrict-to", flags.Lookup("restrict-to").Value.String()
	}
	r := restriction(strings.TrimSpace(raw))
	if r == "" {
		return "", nil
	}
	for _, known := range restrictions {
		if r == known {
			return r, nil
		}
	}
	names := make([]string, len(restrictions))
	for i, known := range restrictions {
		names[i] = string(known)
	}
	return "", refused(strings.TrimPrefix(from, "--"), "invalid",
		fmt.Sprintf("%s must be %s, not %q.", from, strings.Join(names, " or "), raw))
}

// usingDatasetsOps are the ops a server restricted to using-datasets serves:
// those that look at or query datasets, or say how the server is, and
// nothing that deletes or overwrites (cache.clean, catalog.ingest). An op
// not listed isn't served, so a new op is refused to restricted callers
// until it's added here: add it only if it reaches nothing below datasets (a
// data source, a table, a model on its own) and changes nothing.
var usingDatasetsOps = []string{
	"version", "status",
	"query", "query.compile", "query.validate", "query.export",
	"show", "lineage",
	// TODO: narrow search to the datasets: it also finds warehouse tables no
	// dataset uses.
	"search",
	"validate", "cache.status",
}

// allows reports whether a server restricted to r serves the op m. A listed
// op that may delete or overwrite something isn't served either, should one
// become so.
func (r restriction) allows(m apikit.Meta) bool {
	switch r {
	case "":
		return true
	case usingDatasets:
		return !m.Destructive && slices.ContainsFunc(usingDatasetsOps, func(name string) bool { return command.OpName(name) == m.Name })
	}
	return false
}

// restrictedOps are the ops a server restricted to "to" serves: what its API,
// MCP and discovery list and run.
type restrictedOps struct {
	all apikit.OpSet[command.CommandContext]
	to  restriction
}

func (s restrictedOps) Ops() []apikit.Op[command.CommandContext] {
	var ops []apikit.Op[command.CommandContext]
	for _, o := range s.all.Ops() {
		if s.to.allows(o.Meta()) {
			ops = append(ops, o)
		}
	}
	return ops
}

func (s restrictedOps) Lookup(name string) (apikit.Op[command.CommandContext], bool) {
	o, ok := s.all.Lookup(name)
	if !ok || !s.to.allows(o.Meta()) {
		return nil, false
	}
	return o, true
}

func (s restrictedOps) GroupSummary(group string) string { return s.all.GroupSummary(group) }
