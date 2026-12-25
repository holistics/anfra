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
	// call from a Data App only.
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

// check runs the check for origin's kind. It answers cc with what it read of the origin, for Run.
func (c CallOriginChecks[In]) check(ctx context.Context, cc CommandContext, origin *CallOrigin, in In) (CommandContext, error) {
	switch {
	case origin == nil || *origin == CallOrigin{}:
		return cc, nil
	case origin.DataApp != nil:
		app, err := cc.readCallingApp(ctx, *origin.DataApp)
		if err != nil {
			return cc, err
		}
		cc.callingApp = app
		return cc, c.DataApp(ctx, cc, app, in)
	}
	return cc, errors.New("a call origin of a kind that CallOriginChecks.check doesn't handle")
}

// callOriginField is the index of in's field that is a CallOrigin, nil without one.
func callOriginField(in reflect.Type) []int {
	if in.Kind() != reflect.Struct {
		return nil
	}
	for _, f := range reflect.VisibleFields(in) {
		if f.Type == reflect.TypeFor[*CallOrigin]() {
			return f.Index
		}
	}
	return nil
}

// callOriginOf is in's call origin, at the index callOriginField gave.
func callOriginOf(in any, field []int) *CallOrigin {
	if field == nil {
		return nil
	}
	return reflect.ValueOf(in).FieldByIndex(field).Interface().(*CallOrigin)
}
