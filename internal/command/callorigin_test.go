package command

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
)

type originInput struct {
	CallOrigin *CallOrigin `json:"call_origin,omitempty" doc:"where the call started"`
}

func (originInput) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return ArgsSchema[originInput](s)
}

// A command that takes a call origin can't be defined without a check for each kind of it.
func TestACommandWithACallOriginNeedsItsChecks(t *testing.T) {
	define := func(checks CallOriginChecks[originInput]) (refusal any) {
		defer func() { refusal = recover() }()
		Define(Def[originInput, string]{
			Name: "x", Short: "x", CheckCallOrigin: checks,
			Run: func(context.Context, CommandContext, originInput) (string, error) { return "", nil },
		})
		return nil
	}
	if got, _ := define(CallOriginChecks[originInput]{}).(string); !strings.Contains(got, "CheckCallOrigin.DataApp") {
		t.Errorf("without a check: %q, want a panic naming it", got)
	}
	allow := func(context.Context, CommandContext, *CallingApp, originInput) error { return nil }
	if got := define(CallOriginChecks[originInput]{DataApp: allow}); got != nil {
		t.Errorf("with every check: %v", got)
	}
}

// Every kind of call origin has its check: a kind added to CallOrigin
// alone would otherwise go unheeded by every command.
func TestEveryKindOfCallOriginHasItsCheck(t *testing.T) {
	names := func(typ reflect.Type) []string {
		var names []string
		for _, f := range reflect.VisibleFields(typ) {
			names = append(names, f.Name)
		}
		return names
	}
	if kinds, checks := names(reflect.TypeFor[CallOrigin]()), names(reflect.TypeFor[CallOriginChecks[originInput]]()); !reflect.DeepEqual(kinds, checks) {
		t.Errorf("CallOrigin has the kinds %v, and CallOriginChecks checks %v", kinds, checks)
	}
}
