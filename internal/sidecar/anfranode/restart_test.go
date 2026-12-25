package anfranode

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/sidecartest"
)

// fakeNode makes this test program an anfra-node that answers every call with
// its process's id.
const fakeNode = "ANFRANODE_TEST_FAKE"

func TestMain(m *testing.M) {
	if os.Getenv(fakeNode) != "" {
		runFakeNode()
	}
	os.Exit(m.Run())
}

func runFakeNode() {
	socket, _ := strings.CutPrefix(os.Args[1], "--socket=")
	l, err := net.Listen("unix", socket)
	if err != nil {
		os.Exit(2)
	}
	_ = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { //nolint:gosec // a test's
		if r.URL.Path == "/rpc" {
			_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":1,"result":{"pid":%d}}`, os.Getpid())
		}
	}))
	os.Exit(1)
}

// A call that arrives after anfra-node was killed waits for its restart and runs
// under a server's policy; a one-shot command's fails. A health check never
// waits.
func TestRestart(t *testing.T) {
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANFRA_NODE_BIN", bin)
	t.Setenv(fakeNode, "1")

	call := func(node *Sidecar) (pid int, err error) {
		var res struct {
			PID int `json:"pid"`
		}
		err = node.Client().Call(t.Context(), "aql.validate", nil, &res)
		return res.PID, err
	}
	start := func(t *testing.T, policy sidecar.RestartPolicy) (*Sidecar, *sidecartest.Spawned) {
		t.Helper()
		var spawned sidecartest.Spawned
		node := New(sidecar.Config{Logger: spawned.Logger(), Restart: policy}, Config{})
		if err := node.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { node.Close(context.Background()) })
		if pid, err := call(node); err != nil || pid != spawned.PID() {
			t.Fatalf("before the kill: answered by %d, %v, want %d", pid, err, spawned.PID())
		}
		return node, &spawned
	}

	t.Run("server", func(t *testing.T) {
		node, spawned := start(t, sidecar.DefaultRestartPolicy)
		first := spawned.PID()
		spawned.Kill(t)
		time.Sleep(20 * time.Millisecond) // for the first call's idle connection to close
		if pid, err := call(node); err != nil || pid == first {
			t.Errorf("a call after the kill: answered by %d, %v, want a new anfra-node, not %d", pid, err, first)
		}
	})

	t.Run("one-shot command", func(t *testing.T) {
		node, spawned := start(t, sidecar.RestartPolicy{})
		spawned.Kill(t)
		time.Sleep(20 * time.Millisecond)
		if _, err := call(node); !errors.Is(err, errcode.SidecarUnavailable) {
			t.Errorf("a call after the kill: %v, want sidecar_unavailable", err)
		}
	})

	t.Run("health check", func(t *testing.T) {
		node, spawned := start(t, sidecar.DefaultRestartPolicy)
		t.Setenv("ANFRA_NODE_BIN", bin+".gone") // so that it stays down
		spawned.Kill(t)
		time.Sleep(20 * time.Millisecond)
		began := time.Now()
		if _, err := node.Client().Ping(t.Context()); err == nil || time.Since(began) > time.Second {
			t.Errorf("Ping: %v after %s, want it to fail at once", err, time.Since(began))
		}
		if _, err := node.Client().Info(t.Context()); err == nil || time.Since(began) > time.Second {
			t.Errorf("Info: %v after %s, want it to fail at once", err, time.Since(began))
		}
	})
}
