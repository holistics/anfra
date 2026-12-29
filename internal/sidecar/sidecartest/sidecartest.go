// Package sidecartest lets a test run against the real sidecars.
//
// It is the one way a Go test asks for them: make ci-sidecars finds the packages to test by which
// tests import this package.
package sidecartest

import (
	"os"
	"testing"

	"github.com/holistics/anfra/internal/sidecar/anfracanal"
)

// RequireEnv, when set, fails the tests that need a sidecar whose binary isn't given, rather than
// skipping them. make ci-sidecars and make test-sidecars set it, so they can't pass without
// running these tests.
const RequireEnv = "ANFRA_TEST_REQUIRE_SIDECARS"

// nodeBinEnv names an anfra-node binary, for a build from source.
const nodeBinEnv = "ANFRA_NODE_BIN"

// NeedNode skips the test unless an anfra-node binary is given.
func NeedNode(t testing.TB) {
	t.Helper()
	if os.Getenv(nodeBinEnv) == "" {
		missing(t, nodeBinEnv)
	}
}

// NeedCanal skips the test unless each of services has a binary: anfra-canal's, which has them
// all, or its own.
func NeedCanal(t testing.TB, services ...anfracanal.Service) {
	t.Helper()
	if os.Getenv(anfracanal.BinEnv) != "" {
		return
	}
	for _, s := range services {
		if os.Getenv(s.BinEnv) == "" {
			missing(t, anfracanal.BinEnv)
		}
	}
}

func missing(t testing.TB, env string) {
	t.Helper()
	if os.Getenv(RequireEnv) != "" {
		t.Fatalf("%s isn't set, and %s is: run make ci-sidecars, which sets both", env, RequireEnv)
	}
	t.Skipf("set %s to run against the real sidecars, or run make ci-sidecars", env)
}
