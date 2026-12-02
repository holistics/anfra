// Package sdkscripttest loads the SDK's scripts for tests, from the SDK's build (web/sdk/dist).
//
// It is the one way a Go test reaches them: make ci-sdk-scripts finds the packages to test by
// which tests import this package, and the go job skips them through it. A test that read
// web/sdk/dist itself would fail in the go job, which builds no SDK.
package sdkscripttest

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// SkipEnv, when set, skips the tests that load the SDK's scripts. Only make ci-go sets it: the go
// job builds no SDK, and make ci-sdk-scripts runs these tests instead.
const SkipEnv = "ANFRA_TEST_SKIP_SDK_SCRIPTS"

// Declaration is the SDK's declaration bundle, the script internal/appdeclaration runs.
const Declaration = "declaration.js"

// Load is the SDK script named name, in web/sdk/dist, which the SDK's build writes. It fails the
// test, rather than skipping it, when the build hasn't run, unless SkipEnv is set.
func Load(t testing.TB, name string) []byte {
	t.Helper()
	if os.Getenv(SkipEnv) != "" {
		t.Skipf("%s is set: make ci-sdk-scripts runs the tests that load the SDK's scripts", SkipEnv)
	}
	_, file, _, _ := runtime.Caller(0)
	path := filepath.Join(filepath.Dir(file), "..", "..", "..", "web", "sdk", "dist", name)
	script, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the SDK's script %s is missing (%v): run make ci-sdk-scripts, which builds it", name, err)
	}
	return script
}
