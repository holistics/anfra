package command

import (
	"context"
	"errors"
	"reflect"
)

// CallOriginChecks are what a command refuses for where a call started: a check for each kind of
// CallOrigin, by the same name, all of them required (Define). So a kind added to CallOrigin stops
// every command that takes one from being defined until it says what it does for that kind. A check
// that allows everything says so by returning nil.
type CallOriginChecks[In any] struct {
	// DataApp refuses what the Data App app may not do. It runs before Run, for a
	// call from a Data App only, or one opened from it (CallingApp.Exploratory).
	DataApp func(ctx context.Context, cc CommandContext, app *CallingApp, in In) error
}

// missing are the kinds that have no check.
func (c CallOriginChecks[In]) missing() []string {
	var names []string
	v := reflect.ValueOf(c)
	for i := range v.NumField() {
		if v.Field(i).IsNil() {
			names = append(names, v.Type().Field(i).Name)
		}
	}
	return names
}

// check runs the check for the kind of origin or parent, whichever the call has. It answers cc with
// what it read of it, for Run.
func (c CallOriginChecks[In]) check(ctx context.Context, cc CommandContext, origin *CallOrigin, parentOrigin *ParentCallOrigin, in In) (CommandContext, error) {
	exploratory := parentOrigin != nil && *parentOrigin != ParentCallOrigin{}
	if exploratory {
		// The conversion stops compiling when the two don't have the same kinds.
		from := CallOrigin(*parentOrigin)
		origin = &from
	}
	switch {
	case origin == nil || *origin == CallOrigin{}:
		return cc, nil
	case origin.DataApp != nil:
		app, err := cc.readCallingApp(ctx, *origin.DataApp)
		if err != nil {
			return cc, err
		}
		app.Exploratory = exploratory
		cc.callingApp = app
		return cc, c.DataApp(ctx, cc, app, in)
	}
	return cc, errors.New("a call origin of a kind that CallOriginChecks.check doesn't handle")
}

// originField is the index of in's field that is an *Origin, nil without one.
func originField[Origin CallOrigin | ParentCallOrigin](in reflect.Type) []int {
	if in.Kind() != reflect.Struct {
		return nil
	}
	for _, f := range reflect.VisibleFields(in) {
		if f.Type == reflect.TypeFor[*Origin]() {
			return f.Index
		}
	}
	return nil
}

// originOf is in's origin, at the index originField gave.
func originOf[Origin CallOrigin | ParentCallOrigin](in any, field []int) *Origin {
	if field == nil {
		return nil
	}
	return reflect.ValueOf(in).FieldByIndex(field).Interface().(*Origin)
}

// checkOrigins refuses an origin or a parent that isn't right, and a call with both.
func checkOrigins(origin *CallOrigin, parentOrigin *ParentCallOrigin) error {
	if err := origin.Check(); err != nil {
		return err
	}
	if err := parentOrigin.Check(); err != nil {
		return err
	}
	if origin != nil && parentOrigin != nil {
		return InvalidArg("parent_call_origin", "invalid", "a call can't have both call_origin and parent_call_origin, because only a call from the app itself is held to the queries it declares")
	}
	return nil
}
