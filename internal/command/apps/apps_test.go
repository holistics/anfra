package apps_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/app"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/command/apps"
	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/shared/apperr"
)

type dataApps struct {
	apps []command.DataAppEntry
	err  error
}

func (d dataApps) Definition(_ context.Context, path string) ([]byte, error) {
	if path != "apps/sales.html" || len(d.apps) == 0 {
		return nil, apperr.NotFound
	}
	return []byte("<title>Sales</title>"), nil
}

func (d dataApps) List(context.Context) ([]command.DataAppEntry, error) { return d.apps, d.err }

func TestList(t *testing.T) {
	list := func(d command.DataApps) (any, error) {
		return app.Invoke(t.Context(), command.CommandContext{DataPerms: dataperm.Ungoverned(), DataApps: d}, "apps.list", []byte(`{}`))
	}
	sales := []command.DataAppEntry{{Path: "apps/sales.html", Title: "Sales"}}
	for name, tc := range map[string]struct {
		has  dataApps
		want apps.AppsListResult
	}{
		"some": {dataApps{apps: sales}, apps.AppsListResult{Apps: sales}},
		"none": {dataApps{}, apps.AppsListResult{Apps: []command.DataAppEntry{}}},
	} {
		if got, err := list(tc.has); err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %+v, %v, want %+v", name, got, err, tc.want)
		}
	}
	failure := errors.New("unreadable")
	if _, err := list(dataApps{err: failure}); !errors.Is(err, failure) {
		t.Errorf("when they can't be read: %v", err)
	}
	if _, err := list(nil); err == nil {
		t.Error("a host that supplies no Data Apps answered as if there were none")
	}
}

func TestGet(t *testing.T) {
	sales := dataApps{apps: []command.DataAppEntry{{Path: "apps/sales.html", Title: "Sales"}}}
	get := func(d command.DataApps, path string) (any, error) {
		return app.Invoke(t.Context(), command.CommandContext{DataPerms: dataperm.Ungoverned(), DataApps: d}, "apps.get", []byte(`{"app": "`+path+`"}`))
	}
	want := apps.AppsGetResult{DataAppEntry: sales.apps[0], Definition: "<title>Sales</title>"}
	if got, err := get(sales, "apps/sales.html"); err != nil || got != want {
		t.Errorf("a Data App: %+v, %v, want %+v", got, err, want)
	}
	for _, tc := range []struct {
		has  dataApps
		says string
	}{
		{sales, "Use one of these paths: apps/sales.html."},
		{dataApps{}, "There are no Data Apps to open."},
	} {
		_, err := get(tc.has, "apps/gone.html")
		if !errors.Is(err, apperr.NotFound) || !strings.Contains(apperr.From(err).Message, tc.says) {
			t.Errorf("a path with none: %v, want not_found saying %q", err, tc.says)
		}
	}
}
