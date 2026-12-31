package anfranode

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/sidecar"
)

// anfra-node keeps no repo identity of its own, so every repo-scoped request
// carries one. The client refuses before the request leaves the process — the
// sidecar enforces it too, but failing here puts the error in the caller's stack.
func TestClientRequiresRepoID(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}`))
	}))
	defer srv.Close()

	c := NewClientHTTP(srv.URL)

	t.Run("refused without a RepoID", func(t *testing.T) {
		_, err := c.CompileToSQL(context.Background(), CompileToSQLRequest{RepoPath: "/repos/a"})
		if err == nil {
			t.Fatal("CompileToSQL succeeded with an empty RepoID; want refusal")
		}
		if !strings.Contains(err.Error(), "RepoID is required") {
			t.Errorf("error = %v, want it to name the missing RepoID", err)
		}
		if calls != 0 {
			t.Errorf("sidecar saw %d request(s); the guard should short-circuit", calls)
		}
	})

	t.Run("allowed with a RepoID", func(t *testing.T) {
		calls = 0
		// The stub's reply is not a valid result for this RPC, so an error here is
		// expected and uninteresting — what matters is that the call got past the
		// guard and onto the wire.
		_, _ = c.CompileToSQL(context.Background(), CompileToSQLRequest{
			RepoPath: "/repos/a", Files: []string{}, RepoID: "acme/sales",
		})
		if calls != 1 {
			t.Errorf("sidecar saw %d request(s), want 1", calls)
		}
	})

	t.Run("validate RPCs are guarded too", func(t *testing.T) {
		calls = 0
		if _, err := c.ValidateAML(context.Background(), ValidateAMLRequest{RepoPath: "/repos/a"}); err == nil {
			t.Error("ValidateAML succeeded with an empty RepoID; want refusal")
		}
		if _, err := c.ValidateAQL(context.Background(), CompileToSQLRequest{RepoPath: "/repos/a"}); err == nil {
			t.Error("ValidateAQL succeeded with an empty RepoID; want refusal")
		}
		if calls != 0 {
			t.Errorf("sidecar saw %d request(s); both should short-circuit", calls)
		}
	})
}

// The rule is the same for a host-spawned sidecar: it serves one repo today, but
// the identity is the caller's to supply either way, so there is no second
// behaviour to reason about. Refused before any dial is attempted.
func TestUnixClientRequiresRepoIDToo(t *testing.T) {
	c := NewClientUnix("/nonexistent/anfra-test.sock")
	_, err := c.CompileToSQL(context.Background(), CompileToSQLRequest{RepoPath: "/repos/a"})
	if err == nil {
		t.Fatal("CompileToSQL succeeded with an empty RepoID; want refusal")
	}
	if !strings.Contains(err.Error(), "RepoID is required") {
		t.Errorf("error = %v, want the RepoID guard, not a dial error", err)
	}
}

// With Config.URL set the manager dials an existing sidecar: no binary is
// resolved, and Close leaves the process alone.
func TestExternalDoesNotSpawn(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	node := New(sidecar.Config{}, Config{URL: srv.URL})
	if err := node.Start(context.Background()); err != nil {
		t.Fatalf("Start against an external sidecar: %v", err)
	}
	if node.processSupervisor != nil {
		t.Error("a process was spawned for an external sidecar")
	}
	if node.Client() == nil {
		t.Fatal("Client() is nil")
	}
	node.Close(context.Background()) // must not panic with no process of its own
}

func TestExternalUnreachable(t *testing.T) {
	// Start must fail rather than fall back to spawning, and must give up when the
	// caller does: WaitReady has its own 10s deadline, so ignoring ctx blocks for
	// the full 10s.
	node := New(sidecar.Config{}, Config{URL: "http://127.0.0.1:1"})
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	start := time.Now()
	err := node.Start(ctx)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("Start succeeded against an unreachable sidecar")
	}
	if elapsed > 3*time.Second {
		t.Errorf("Start took %v; it should stop when the context does, not run the full deadline", elapsed)
	}
	if node.processSupervisor != nil {
		t.Error("a process was spawned after the external sidecar failed")
	}
}

// An anfra-node that does not answer is an outage, classified; a caller that
// gave up first is not, and its own error comes back.
func TestUnreachable(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "http://" + l.Addr().String()
	l.Close() // nothing listens there now

	node := NewClientHTTP(url)
	if _, err := node.Ping(context.Background()); !errors.Is(err, errcode.SidecarUnavailable) {
		t.Errorf("anfra-node down: %v, want sidecar_unavailable", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := node.Ping(ctx); errors.Is(err, errcode.SidecarUnavailable) || !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v, want the cancellation, unclassified", err)
	}
}

// A public error is -32602 with a code: its details decode for that code only,
// and nothing else anfra-node answers is one.
func TestPublicErrors(t *testing.T) {
	invalid := &RPCError{Code: RPCInvalidParams, Message: "No.", Data: jsontext.Value(`{"code":"query_invalid","details":{"diagnostics":[{"message":"No.","severity":"error","line":1,"column":3}]}}`)}
	wrapped := fmt.Errorf("compile: %w", invalid)

	if !IsPublic(wrapped) {
		t.Error("IsPublic: a wrapped query_invalid is public")
	}
	d, ok := DetailsOf[QueryDiagnostics](wrapped, QueryInvalid)
	if !ok || len(d.Diagnostics) != 1 || d.Diagnostics[0].Message != "No." || *d.Diagnostics[0].Line != 1 {
		t.Errorf("DetailsOf: got %+v (%v)", d, ok)
	}
	if _, ok := DetailsOf[QueryDiagnostics](wrapped, InvalidInput); ok {
		t.Error("DetailsOf: decoded the details of another code")
	}
	if _, ok := invalid.Path(); ok {
		t.Error("Path: query_invalid refuses no param")
	}

	for _, e := range []error{
		&RPCError{Code: -32603, Message: "boom"},
		&RPCError{Code: RPCInvalidParams, Message: "bad", Data: jsontext.Value(`{"path":"datasetFqn"}`)},
		errors.New("boom"),
	} {
		if IsPublic(e) {
			t.Errorf("IsPublic(%v): want false", e)
		}
	}
}

// A public error reads as its message alone; any other keeps its method and
// code.
func TestRPCErrorMessage(t *testing.T) {
	public := &RPCError{Method: "aql.compile_to_sql", Code: RPCInvalidParams, Message: "Field orders.amout not found",
		Data: jsontext.Value(`{"code":"query_invalid"}`)}
	if got := public.Error(); got != "Field orders.amout not found" {
		t.Errorf("public: %q", got)
	}
	failure := &RPCError{Method: "aql.compile_to_sql", Code: -32603, Message: "boom"}
	if got := failure.Error(); got != "rpc aql.compile_to_sql error -32603: boom" {
		t.Errorf("failure: %q", got)
	}
}

// An anfra-node at a URL that never turns healthy fails with the URL and the
// last check's failure, so the reader knows which anfra-node and why; one anfra
// spawned says it didn't start, as its own output has the reason.
func TestWaitReadyNamesTheLastFailure(t *testing.T) {
	defer func(w time.Duration) { readyWait = w }(readyWait)
	readyWait = 50 * time.Millisecond

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	err := NewClientHTTP(srv.URL).WaitReady(context.Background())
	want := "anfra-node at " + srv.URL + " didn't respond within 50ms: health check returned 503 Service Unavailable"
	if err == nil || err.Error() != want {
		t.Errorf("at a URL: %v, want %q", err, want)
	}

	err = NewClientUnix(t.TempDir() + "/none.sock").WaitReady(context.Background())
	if err == nil || err.Error() != "anfra-node didn't start within 50ms" {
		t.Errorf("spawned: %v, want it didn't start", err)
	}
}

// One that takes the health check and never answers it fails at the deadline
// too, so that a restart of it counts as failed and is tried again.
func TestWaitReadyEndsACheckThatHangs(t *testing.T) {
	defer func(w time.Duration) { readyWait = w }(readyWait)
	readyWait = 50 * time.Millisecond

	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := NewClientHTTP(srv.URL).WaitReady(ctx)
	want := "anfra-node at " + srv.URL + " didn't respond within 50ms: the health check got no answer"
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}
}

// anfra-node stops a request after 2 minutes unless told otherwise, so each
// request carries its caller's deadline, with a margin.
func TestCallSendsItsDeadline(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("anfra-timeout-ms")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}`))
	}))
	defer srv.Close()
	c := NewClientHTTP(srv.URL)

	for _, tc := range []struct {
		name     string
		timeout  time.Duration
		min, max int64 // the header, in milliseconds
	}{
		{"a deadline", 5 * time.Minute, 300_000, 305_000},
		{"a deadline past what anfra-node takes", 1000 * time.Hour, 2147483647, 2147483647},
		{"a deadline as far as a duration goes", math.MaxInt64, 2147483647, 2147483647},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), tc.timeout)
			defer cancel()
			if _, err := c.Ping(ctx); err != nil {
				t.Fatal(err)
			}
			ms, err := strconv.ParseInt(got, 10, 64)
			if err != nil || ms < tc.min || ms > tc.max {
				t.Errorf("anfra-timeout-ms = %q, want from %d to %d", got, tc.min, tc.max)
			}
		})
	}

	t.Run("no deadline", func(t *testing.T) {
		if _, err := c.Ping(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got != "" {
			t.Errorf("anfra-timeout-ms = %q, want it unset", got)
		}
	})
}
