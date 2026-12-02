// Package testbundle loads the SDK's declaration bundle for tests, from the SDK's build.
//
// It is the one way a Go test reaches the bundle: make ci-sdk-scripts finds the packages to test
// by which tests import this package, and the go job skips them through it. A test that read
// web/sdk/dist/declaration.js itself would fail in the go job, which builds no SDK.
package testbundle

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// SkipEnv, when set, skips the tests that load the bundle. Only make ci-go sets it: the go job
// builds no SDK, and make ci-sdk-scripts runs these tests instead.
const SkipEnv = "ANFRA_TEST_SKIP_SDK_SCRIPTS"

// Load is web/sdk/dist/declaration.js, which the SDK's build writes. It fails the test, rather
// than skipping it, when the build hasn't run, unless SkipEnv is set.
func Load(t testing.TB) []byte {
	t.Helper()
	if os.Getenv(SkipEnv) != "" {
		t.Skipf("%s is set: make ci-sdk-scripts runs the tests that load the SDK's declaration bundle", SkipEnv)
	}
	_, file, _, _ := runtime.Caller(0)
	path := filepath.Join(filepath.Dir(file), "..", "..", "..", "web", "sdk", "dist", "declaration.js")
	bundle, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the SDK's declaration bundle is missing (%v): run pnpm --filter @holistics/anfra-sdk build:declaration, or make ci-sdk-scripts, which builds it", err)
	}
	return bundle
}
