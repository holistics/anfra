package main

import (
	"bytes"
	"strings"
	"testing"
)

// A build without its notices, as a test's is, says so and fails: a released
// anfra has them.
func TestLicensesWithoutNotices(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(t.Context(), []string{"licenses"}, &stdout, &stderr, runOptions{})
	if code == 0 || !strings.Contains(stderr.String(), "built without its third-party notices") || stdout.Len() != 0 {
		t.Errorf("exit %d, stdout %q, stderr %s", code, &stdout, &stderr)
	}
	resetOutput()
}
