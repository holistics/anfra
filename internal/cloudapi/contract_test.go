package cloudapi

import (
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/jsonkit"
)

func TestKnownOp(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		readOnly, destructive, bearer bool
	}{
		{name: "data_sources.list", readOnly: true, bearer: true},
		{name: "data_sources.delete", destructive: true, bearer: true},
		{name: "core.query.export", bearer: true},    // changes things, only adding
		{name: "sessions.create", destructive: true}, // a browser's alone
	} {
		op, ok, err := KnownOp(tc.name)
		if err != nil || !ok {
			t.Fatalf("%s: ok %v, %v", tc.name, ok, err)
		}
		if op.Name != tc.name || op.Summary == "" || op.ReadOnly != tc.readOnly || op.Destructive != tc.destructive || op.AcceptsBearer != tc.bearer {
			t.Errorf("%s: %+v", tc.name, op)
		}
	}
	if _, ok, err := KnownOp("data_sources.nope"); ok || err != nil {
		t.Fatalf("an op the contract lacks: ok %v, %v", ok, err)
	}
}

// An op's schemas have every reference inlined, but one that recurs: AppEntry
// holds its children, AppEntry too, so it is kept once in $defs.
func TestKnownOpSchemasInlined(t *testing.T) {
	op, _, err := KnownOp("apps.list")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := jsonkit.Marshal(op.Output)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), schemaRef) {
		t.Fatalf("a reference to the contract left in: %s", raw)
	}
	entry, _ := dig(op.Output, "$defs", "AppEntry").(map[string]any)
	if entry == nil || dig(entry, "properties", "children", "items", "$ref") != "#/$defs/AppEntry" {
		t.Fatalf("AppEntry, in $defs, referring to itself: %s", raw)
	}
	if dig(entry, "properties", "app", "properties", "repo", "type") != "string" {
		t.Fatalf("AppRef, inlined in AppEntry: %s", raw)
	}
	if dig(entry, "properties", "app", "description") != "An app's reference, for apps.get." {
		t.Fatalf("a reference's own description kept over its target's: %s", raw)
	}

	op, _, err = KnownOp("data_sources.list")
	if err != nil {
		t.Fatal(err)
	}
	if op.Input["type"] != "object" || dig(op.Output, "properties", "data_sources", "type") != "array" || op.Output["$defs"] != nil {
		t.Fatalf("input %v, output %v", op.Input, op.Output)
	}
}
