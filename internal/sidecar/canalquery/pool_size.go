package canalquery

// PoolSize is how many warehouse connections one of canal-query's pools holds.
// A zero count isn't set, and is then the default. canal-query applies it to a
// pool it creates, not to one it already has.
type PoolSize struct {
	// MaxTotal is the most connections the pool holds, in use and idle. It
	// doesn't cap the warehouse's connections: a query that finds them all in
	// use doesn't wait, but runs on a connection of its own, closed after it.
	MaxTotal int
	// MaxIdle is the most connections the pool keeps open unused. One returned
	// past it is closed. canal-query takes 0 as 1, so a data source that is to
	// keep none is Unpooled instead.
	MaxIdle int
}

// DefaultPoolSize is anfra's own, for what a data source doesn't set. It mirrors
// the monolith's.
var DefaultPoolSize = PoolSize{MaxTotal: 10, MaxIdle: 5}

// WithDefaults is s with each count it doesn't set taken from defaults.
func (s PoolSize) WithDefaults(defaults PoolSize) PoolSize {
	if s.MaxTotal == 0 {
		s.MaxTotal = defaults.MaxTotal
	}
	if s.MaxIdle == 0 {
		s.MaxIdle = defaults.MaxIdle
	}
	return s
}
