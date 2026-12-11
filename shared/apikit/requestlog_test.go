package apikit_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"testing"

	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/jsonkit"

	"github.com/holistics/anfra/shared/apikit"
	"github.com/holistics/anfra/shared/httpkit"
)

// fromApp is an input that says where its call comes from, for the request's
// log record (apikit.RequestLogged).
type fromApp struct {
	App string `json:"app" minLength:"1"`
}

func (in fromApp) RequestLogAttrs() []slog.Attr { return []slog.Attr{slog.String("data_app", in.App)} }

func logged(name string) *apikit.Def[team, fromApp, struct{}] {
	return &apikit.Def[team, fromApp, struct{}]{
		Name: name, Summary: "Say where the call comes from.", HTTP: true, Errors: []apperr.AnyCode{notAllow},
		Handle: func(context.Context, team, fromApp) (struct{}, error) { return struct{}{}, nil },
	}
}

// logLine serves one request through h and answers its status and log record.
func logLine(t *testing.T, reg *apikit.Registry[request, string], path, user, body string) (int, map[string]any) {
	t.Helper()
	var logs bytes.Buffer
	h := httpkit.Wrap(adapter().Handler(runtime(), reg), httpkit.Config{Codes: codes, Logger: slog.New(slog.NewJSONHandler(&logs, nil))})
	w := do(h, http.MethodPost, path, user, body)
	var line map[string]any
	if err := jsonkit.Unmarshal(logs.Bytes(), &line); err != nil {
		t.Fatalf("log line: %v: %s", err, logs.String())
	}
	return w.Code, line
}

// What an input says of itself is on its request's log record, whether the op
// is the host's own or one it mounts, and when the host refuses the call
// after reading the input.
func TestRequestLogAttrs(t *testing.T) {
	lib := apikit.NewRegistry(apikit.RegistryConfig[team, team]{Namespace: libNS})
	lib.Group("core", "The library's commands.")
	apikit.Register(lib, apikit.Admission[team, team]{Admit: func(_ context.Context, t team) (team, error) { return t, nil }}, logged("core.logged"))

	reg := newRegistry()
	apikit.Mount(reg, lib, apikit.OpRef[fromApp]{Name: "core.logged"}, apikit.Mounting[request, string, team, fromApp]{
		Admit: admission.Admit,
		Authorize: func(_ context.Context, _ request, user string, _ fromApp) (string, error) {
			if user == "bob" {
				return "", notAllow
			}
			return user, nil
		},
		Bind: func(_ context.Context, caller string) (team, error) { return team(caller), nil },
	})

	for _, c := range []struct {
		name, user string
		status     int
	}{
		{"answered", "ann", http.StatusOK},
		{"refused by the host", "bob", http.StatusForbidden},
	} {
		t.Run(c.name, func(t *testing.T) {
			status, line := logLine(t, reg, "/api/core.logged", c.user, `{"app":"apps/sales.html"}`)
			if status != c.status || line["data_app"] != "apps/sales.html" {
				t.Errorf("got %d, log line %v", status, line)
			}
		})
	}
	t.Run("input that doesn't decode", func(t *testing.T) {
		_, line := logLine(t, reg, "/api/core.logged", "ann", `{"app":""}`)
		if _, ok := line["data_app"]; ok {
			t.Errorf("an input that isn't read says nothing: %v", line)
		}
	})
}
