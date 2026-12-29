package command_test

import (
	"errors"
	"log/slog"
	"slices"
	"testing"

	"github.com/holistics/anfra/shared/apperr"

	"github.com/holistics/anfra/internal/command"
)

// A call from a Data App is logged as its id, and what in it the call is for:
// the app's place, the kind and the name, the name last, slashes and all.
func TestDataAppCallLogAttrs(t *testing.T) {
	for _, c := range []struct {
		name string
		call *command.DataAppCall
		want []slog.Attr
	}{
		{"none", nil, nil},
		{"a query", &command.DataAppCall{ID: "apps/hr.html", Query: "byDept"},
			[]slog.Attr{slog.String("data_app", "apps/hr.html"), slog.String("data_app_call", "query/byDept")}},
		{"a filter of an app with a name", &command.DataAppCall{ID: "apps/hr.html", App: "builder", Filter: "region"},
			[]slog.Attr{slog.String("data_app", "apps/hr.html"), slog.String("data_app_call", "builder/filter/region")}},
		{"the Data App alone", &command.DataAppCall{ID: "apps/hr.html"},
			[]slog.Attr{slog.String("data_app", "apps/hr.html")}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := c.call.LogAttrs(); !slices.EqualFunc(got, c.want, slog.Attr.Equal) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

// A call is for one query or one filter control, never both.
func TestDataAppCallNamesOneThing(t *testing.T) {
	if err := (&command.DataAppCall{ID: "a", Query: "q", Filter: "f"}).Check("data_app"); !errors.Is(err, apperr.ValidationFailed) {
		t.Errorf("both: got %v", err)
	}
	for _, ok := range []*command.DataAppCall{nil, {ID: "a"}, {ID: "a", Query: "q"}, {ID: "a", Filter: "f"}} {
		if err := ok.Check("data_app"); err != nil {
			t.Errorf("%+v: %v", ok, err)
		}
	}
}

// A call origin says where its call started, and is checked and logged as
// what it holds; none says nothing.
func TestCallOrigin(t *testing.T) {
	var none *command.CallOrigin
	if none.Check() != nil || none.LogAttrs() != nil {
		t.Error("no call origin is checked and logged as nothing")
	}
	both := &command.CallOrigin{DataApp: &command.DataAppCall{ID: "a", Query: "q", Filter: "f"}}
	v, ok := apperr.DetailsOf(both.Check(), apperr.ValidationFailed)
	if !ok || len(v.Violations) != 1 || v.Violations[0].Field != "call_origin.data_app.filter" {
		t.Errorf("both: got %+v", v)
	}
	page := &command.CallOrigin{DataApp: &command.DataAppCall{ID: "apps/hr.html"}}
	if got := page.LogAttrs(); !slices.EqualFunc(got, []slog.Attr{slog.String("data_app", "apps/hr.html")}, slog.Attr.Equal) {
		t.Errorf("page: got %v", got)
	}
}

// A parent call origin is checked as a call origin is, and logged as a call opened from its Data App.
func TestParentCallOrigin(t *testing.T) {
	var none *command.ParentCallOrigin
	if none.Check() != nil || none.LogAttrs() != nil {
		t.Error("no parent is checked and logged as nothing")
	}
	both := &command.ParentCallOrigin{DataApp: &command.DataAppCall{ID: "a", Query: "q", Filter: "f"}}
	v, ok := apperr.DetailsOf(both.Check(), apperr.ValidationFailed)
	if !ok || len(v.Violations) != 1 || v.Violations[0].Field != "parent_call_origin.data_app.filter" {
		t.Errorf("both: got %+v", v)
	}
	parentOrigin := &command.ParentCallOrigin{DataApp: &command.DataAppCall{ID: "apps/hr.html", Query: "trend"}}
	want := []slog.Attr{slog.String("data_app", "apps/hr.html"), slog.String("data_app_call", "query/trend"), slog.Bool("data_app_exploratory", true)}
	if got := parentOrigin.LogAttrs(); !slices.EqualFunc(got, want, slog.Attr.Equal) {
		t.Errorf("got %v, want %v", got, want)
	}
}
