package canalquery

import (
	"fmt"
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
	// outlive IdleTimeout by as much: 15 minutes by default. Each time, it also
	// tests the idle connections it keeps.
	Interval time.Duration
}

// DefaultPoolEviction is anfra's own, for what nothing else sets.
var DefaultPoolEviction = PoolEviction{IdleTimeout: time.Hour, Interval: 15 * time.Minute}

// Check refuses a duration canal-query can't be given: it takes whole seconds.
func (e PoolEviction) Check() error {
	if err := checkPoolDuration("IdleTimeout", e.IdleTimeout); err != nil {
		return err
	}
	return checkPoolDuration("Interval", e.Interval)
}

func checkPoolDuration(field string, d time.Duration) error {
	if d < 0 || d%time.Second != 0 {
		return fmt.Errorf("PoolEviction.%s is %s, but it must be a whole number of seconds, or 0 to leave it unset", field, d)
	}
	return nil
}

// ParsePoolDuration is raw as one of PoolEviction's durations, as a person
// writes it. It refuses 0, which could be meant as "never" or "at once" and
// would be neither.
func ParsePoolDuration(raw string) (time.Duration, error) {
	d, err := time.ParseDuration(raw)
	if err != nil || d < time.Second || d%time.Second != 0 {
		return 0, fmt.Errorf("must be a duration in whole seconds, at least 1s, such as 90s, 10m or 1h, not %q", raw)
	}
	return d, nil
}

// WithDefaults is e with each duration it doesn't set taken from defaults.
func (e PoolEviction) WithDefaults(defaults PoolEviction) PoolEviction {
	if e.IdleTimeout == 0 {
		e.IdleTimeout = defaults.IdleTimeout
	}
	if e.Interval == 0 {
		e.Interval = defaults.Interval
	}
	return e
}
