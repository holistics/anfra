package engine_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/apikit"

	"github.com/holistics/anfra/engine"
)

// The tests in this file deliberately import only the public package, exactly
// as a consumer in another module would. If any of them needs something from
// internal/, that is a signal the facade is missing something — not a reason to
// reach past it.

func TestCommandsReportsTheRegistryByNameOnly(t *testing.T) {
	names := engine.Commands()
	if len(names) == 0 {
		t.Fatal("Commands() returned nothing")
	}
	// version is the one command certain to exist and to need no sidecars.
	var found bool
	for _, n := range names {
		if n == "version" {
			found = true
		}
		if n == "" {
			t.Error("Commands() returned an empty name")
		}
	}
	if !found {
		t.Errorf("Commands() = %v, expected it to include \"version\"", names)
	}
}

// A caller must not be able to mutate the registry through the slice it is
// handed.
func TestCommandsReturnsACopy(t *testing.T) {
	first := engine.Commands()
	if len(first) == 0 {
		t.Fatal("Commands() returned nothing")
	}
	first[0] = "clobbered"
	if engine.Commands()[0] == "clobbered" {
		t.Error("mutating the returned slice changed the registry")
	}
}

// The headline guarantee of this package: a host that has not said what the
// caller may see gets nothing, for every command.
func TestDispatchRefusesUndecidedPermissions(t *testing.T) {
	for _, name := range engine.Commands() {
		_, err := engine.Dispatch(context.Background(), engine.Invocation{}, engine.Request{Command: name})
		if err == nil {
			t.Errorf("command %q ran with undecided DataPerms", name)
			continue
		}
		if !strings.Contains(err.Error(), "no data permissions") {
			t.Errorf("command %q: want a data-permissions refusal, got: %v", name, err)
		}
	}
}

func TestUngovernedLetsACommandRun(t *testing.T) {
	res, err := engine.Dispatch(context.Background(),
		engine.Invocation{DataPerms: engine.Ungoverned()},
		engine.Request{Command: "version"})
	if err != nil {
		t.Fatalf("version under Ungoverned: %v", err)
	}
	if res.Status != engine.StatusOK {
		t.Errorf("status = %q, want %q", res.Status, engine.StatusOK)
	}
}

func TestGovernedLetsACommandRun(t *testing.T) {
	inv := engine.Invocation{
		DataPerms:   engine.Governed(engine.Attributes{"region": "APAC"}),
		Attribution: engine.Attribution{"tenant": "acme", "user": "u-1"},
	}
	if _, err := engine.Dispatch(context.Background(), inv, engine.Request{Command: "version"}); err != nil {
		t.Fatalf("version under Governed: %v", err)
	}
}

// Naming the caller is not the same as saying what they may see, and the API
// must not let the two be confused.
func TestAttributionAloneIsNotEnough(t *testing.T) {
	inv := engine.Invocation{Attribution: engine.Attribution{"tenant": "acme", "user": "u-1"}}
	_, err := engine.Dispatch(context.Background(), inv, engine.Request{Command: "version"})
	if err == nil {
		t.Fatal("an Attribution was accepted in place of a permissions decision")
	}
}

func TestConnectRequiresBothURLs(t *testing.T) {
	for _, tc := range []struct{ node, canal string }{
		{"", ""},
		{"http://node:8080", ""},
		{"", "http://canal:11320"},
	} {
		_, _, err := engine.Connect(context.Background(), tc.node, tc.canal)
		if err == nil {
			t.Errorf("Connect(%q, %q) succeeded; both URLs are required", tc.node, tc.canal)
		}
	}
}

func TestManagedRepoReportsEachWriteFailure(t *testing.T) {
	r, err := engine.ManagedRepo("sales", "sales@"+strings.Repeat("a", 40))
	if err != nil {
		t.Fatal(err)
	}
	files := []engine.RepoFile{{Path: "a.aml"}, {Path: "b.aml"}}
	results := r.WriteFiles(files)
	if len(results) != len(files) {
		t.Fatalf("results = %+v", results)
	}
	for i, result := range results {
		if result.Path != files[i].Path || !errors.Is(result.Err, engine.RepoWriteFailed) {
			t.Errorf("result %d = %+v", i, result)
		}
	}
}

func TestOpenRepoResolvesIdentity(t *testing.T) {
	r := engine.OpenRepo(t.TempDir())
	if r.ID() == "" {
		t.Error("OpenRepo returned a repo with no ID")
	}
	if local, ok := r.Local(); !ok || local.Dir == "" {
		t.Error("OpenRepo returned a repo with no directory")
	}
}

// Describe covers what Commands lists, through the public API alone.
func TestDescribeMatchesCommands(t *testing.T) {
	specs := engine.Describe()
	names := engine.Commands()
	if len(specs) != len(names) {
		t.Fatalf("%d specs for %d commands", len(specs), len(names))
	}
	for i, s := range specs {
		if s.Name != names[i] || s.Short == "" || len(s.ErrorCodes) == 0 {
			t.Errorf("spec %d: %+v", i, s)
		}
	}
}

// Every ref names an op that takes its input, so a host mounting by it gets the
// op it typed its authorization for.
func TestRefsNameTheirOps(t *testing.T) {
	ops := engine.Ops()
	for name, err := range map[string]error{
		"QueryOp":         apikit.CheckRef(ops, engine.QueryOp),
		"QueryCompileOp":  apikit.CheckRef(ops, engine.QueryCompileOp),
		"QueryValidateOp": apikit.CheckRef(ops, engine.QueryValidateOp),
		"QueryExportOp":   apikit.CheckRef(ops, engine.QueryExportOp),
		"ShowOp":          apikit.CheckRef(ops, engine.ShowOp),
	} {
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A host tells from what it reads of a definition whether it declares no app, declares one with a
// mistake, or declares one.
func TestReadDataApp(t *testing.T) {
	const good = `<script type="application/anfra-app">{ "queries": { "q": { "dataset": "sales", "aql": "x" } } }</script>`

	none := engine.ReadDataApp([]byte(`<script>Anfra.createApp()</script>`))
	if none.Declared() != nil || len(none.DeclarationMistakes()) != 0 {
		t.Errorf("no app declaration: %+v, %+v", none.Declared(), none.DeclarationMistakes())
	}
	broken := engine.ReadDataApp([]byte("<p></p>\n" + strings.Replace(good, `"aql"`, `"AQL"`, 1)))
	if mistakes := broken.DeclarationMistakes(); broken.Declared() != nil || len(mistakes) != 1 || mistakes[0].Line != 2 {
		t.Errorf("a broken one: %+v, %+v, want one mistake on line 2", broken.Declared(), mistakes)
	}
	whole := engine.ReadDataApp([]byte(good))
	if d := whole.Declared(); d == nil || d.Queries["q"].AQL != "x" || len(whole.DeclarationMistakes()) != 0 {
		t.Errorf("a good one: %+v, %+v", d, whole.DeclarationMistakes())
	}
}
