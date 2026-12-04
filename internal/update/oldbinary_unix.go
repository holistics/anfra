//go:build !windows

package update

// oldSavePath is "": selfupdate's default. Unix replaces a running binary in
// place, so nothing is left behind.
func oldSavePath(string) string { return "" }
