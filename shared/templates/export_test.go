package templates

import (
	"testing"
	"time"
)

// Limits are the fetch limits a test may lower.
type Limits struct {
	Index, Tarball, Unpacked int64
	Entries, AML             int
	Idle, Request            time.Duration
}

// LowerLimits sets the limits l gives, for the rest of t.
func LowerLimits(t *testing.T, l Limits) {
	saved := limits
	t.Cleanup(func() { limits = saved })
	set := func(dst *int64, v int64) {
		if v != 0 {
			*dst = v
		}
	}
	set(&limits.index, l.Index)
	set(&limits.tarball, l.Tarball)
	set(&limits.unpacked, l.Unpacked)
	if l.Entries != 0 {
		limits.entries = l.Entries
	}
	if l.AML != 0 {
		limits.aml = l.AML
	}
	if l.Idle != 0 {
		limits.idle = l.Idle
	}
	if l.Request != 0 {
		limits.request = l.Request
	}
}
