//go:build !windows

package usagestats

// machinePath is where the machine's file is.
func machinePath() string { return "/etc/anfra/usage-stats" }
