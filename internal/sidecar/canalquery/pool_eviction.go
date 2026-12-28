package canalquery

import (
	"fmt"
	"strings"
	"time"
)

// PoolEviction is when canal-query closes the idle warehouse connections in
// its pools. A zero duration isn't set: a data source's is then the server's
// (Config.PoolEviction), and the server's is the default.
type PoolEviction struct {
	// IdleTimeout is how long a connection may stay unused before it can be
	// closed: an hour by default, not canal-query's own 3 hours, so a pool whose
	// data source changed, or went unused, stops holding the warehouse's
	// connections sooner.
	IdleTimeout time.Duration
	// Interval is how often canal-query looks for such connections, so one may
	// outlive IdleTimeout by as much: 15 minutes by default, or IdleTimeout when
	// that is shorter, so that a short timeout is worth setting alone. Each time,
	// it also tests the idle connections it keeps, which on some warehouses runs
	// a query.
	Interval time.Duration
}

// defaultIdleTimeout and maxDefaultInterval are anfra's own, for what nothing
// else sets (withDefaults).
const (
	defaultIdleTimeout = time.Hour
	maxDefaultInterval = 15 * time.Minute
)

// PoolDurationRange is what one of PoolEviction's durations may be, in whole
// seconds. It is there to catch mistakes, most of all one in the unit: 10 meant
// as minutes, or 600000 as milliseconds.
type PoolDurationRange struct{ Min, Max time.Duration }

var (
	// PoolIdleTimeoutRange ends at a day, past which a connection is kept for
	// nobody.
	PoolIdleTimeoutRange = PoolDurationRange{Min: time.Minute, Max: 24 * time.Hour}
	// PoolIntervalRange keeps canal-query from testing idle connections
	// constantly, or so rarely that IdleTimeout means little.
	PoolIntervalRange = PoolDurationRange{Min: time.Minute, Max: time.Hour}
)

// Contains reports whether d is in r, and in whole seconds.
func (r PoolDurationRange) Contains(d time.Duration) bool {
	return d >= r.Min && d <= r.Max && d%time.Second == 0
}

// String is r as a person writes durations: "1m to 24h".
func (r PoolDurationRange) String() string {
	short := func(d time.Duration) string {
		return strings.TrimSuffix(strings.TrimSuffix(d.String(), "0s"), "0m")
	}
	return short(r.Min) + " to " + short(r.Max)
}

// Check refuses a duration that is set but out of its range.
func (e PoolEviction) Check() error {
	if e.IdleTimeout != 0 && !PoolIdleTimeoutRange.Contains(e.IdleTimeout) {
		return poolDurationError("IdleTimeout", e.IdleTimeout, PoolIdleTimeoutRange)
	}
	if e.Interval != 0 && !PoolIntervalRange.Contains(e.Interval) {
		return poolDurationError("Interval", e.Interval, PoolIntervalRange)
	}
	return nil
}

func poolDurationError(field string, d time.Duration, r PoolDurationRange) error {
	return fmt.Errorf("PoolEviction.%s is %s, but it must be a whole number of seconds, from %s, or 0 to leave it unset", field, d, r)
}

// ParsePoolDuration is raw, as a person writes a duration, as one in r.
func ParsePoolDuration(raw string, r PoolDurationRange) (time.Duration, error) {
	d, err := time.ParseDuration(raw)
	if err != nil || !r.Contains(d) {
		return 0, fmt.Errorf("must be a duration in whole seconds, from %s, such as 90s or 10m, not %q", r, raw)
	}
	return d, nil
}

// Or is e with each duration it doesn't set taken from fallback.
func (e PoolEviction) Or(fallback PoolEviction) PoolEviction {
	if e.IdleTimeout == 0 {
		e.IdleTimeout = fallback.IdleTimeout
	}
	if e.Interval == 0 {
		e.Interval = fallback.Interval
	}
	return e
}

// withDefaults is e with each duration it doesn't set at anfra's default.
func (e PoolEviction) withDefaults() PoolEviction {
	e = e.Or(PoolEviction{IdleTimeout: defaultIdleTimeout})
	return e.Or(PoolEviction{Interval: min(maxDefaultInterval, e.IdleTimeout)})
}
