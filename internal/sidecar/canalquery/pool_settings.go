package canalquery

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// PoolSettings are what one source says of canal-query's connection pools: a
// data source's settings, or a server's environment. A field left at zero isn't
// set, and is another source's to say (Or), or else the default. canal-query
// applies all but Enabled to a pool it creates, not to one it already has.
type PoolSettings struct {
	// Enabled is whether connections are kept between queries: true by default,
	// except on a DuckDB file (pooledByDefault). True doesn't pool what is never
	// pooled otherwise (poolFor).
	Enabled *bool
	// MaxTotal is the most connections a pool holds, in use and idle: 10 by
	// default, as the monolith's. It doesn't cap the warehouse's connections: a
	// query that finds them all in use doesn't wait, but runs on a connection of
	// its own, closed after it.
	MaxTotal int
	// MaxIdle is the most connections a pool keeps open unused: 5 by default, as
	// the monolith's. One over MaxTotal is no error: MaxTotal then holds.
	MaxIdle int
	// IdleTimeout is how long a connection may stay unused before it can be
	// closed: an hour by default, not canal-query's own 3 hours, so a pool whose
	// data source changed, or went unused, stops holding the warehouse's
	// connections sooner.
	IdleTimeout time.Duration
	// EvictionInterval is how often canal-query looks for such connections, so
	// one may outlive IdleTimeout by as much: 15 minutes by default, or
	// IdleTimeout when that is shorter, so that a short timeout is worth setting
	// alone. Each time, it also tests the idle connections it keeps, which on
	// some warehouses runs a query.
	EvictionInterval time.Duration
}

// Or is s with each setting it doesn't have taken from fallback.
func (s PoolSettings) Or(fallback PoolSettings) PoolSettings {
	if s.Enabled == nil {
		s.Enabled = fallback.Enabled
	}
	if s.MaxTotal == 0 {
		s.MaxTotal = fallback.MaxTotal
	}
	if s.MaxIdle == 0 {
		s.MaxIdle = fallback.MaxIdle
	}
	if s.IdleTimeout == 0 {
		s.IdleTimeout = fallback.IdleTimeout
	}
	if s.EvictionInterval == 0 {
		s.EvictionInterval = fallback.EvictionInterval
	}
	return s
}

// pooledByDefault is whether a data source of dbtype is pooled when nothing says.
//
// A DuckDB file isn't. All its connections share one DuckDB instance, open until
// the last closes, so even one idle connection keeps the file locked against
// other processes' writes, and the data it read in memory. A pool never idle
// long enough to close also goes on answering from a file since replaced by
// another. Opening a local file costs little next to that.
//
// Nor would a pool save memory for concurrent queries: a pooled connection serves
// one query at a time. What they share, they share unpooled too, through DuckDB's
// instance cache: its Go driver has one a process, keyed by the file's path, so
// opening a file already open joins its instance.
//
// MotherDuck is a type of its own ("motherduck"), and is pooled.
func pooledByDefault(dbtype string) bool { return dbtype != "duckdb" }

// withDefaults is s with each setting it doesn't have at anfra's default for a
// data source of dbtype.
func (s PoolSettings) withDefaults(dbtype string) PoolSettings {
	enabled := pooledByDefault(dbtype)
	s = s.Or(PoolSettings{Enabled: &enabled, MaxTotal: 10, MaxIdle: 5, IdleTimeout: time.Hour})
	return s.Or(PoolSettings{EvictionInterval: min(15*time.Minute, s.IdleTimeout)})
}

// options is s as canal-query's pool_options, for a data source of dbtype.
func (s PoolSettings) options(dbtype string) map[string]any {
	s = s.withDefaults(dbtype)
	if !*s.Enabled {
		return map[string]any{"enabled": false}
	}
	return map[string]any{
		"enabled":              true,
		"max_total":            s.MaxTotal,
		"max_idle":             s.MaxIdle,
		"min_evictable_idle_s": int(s.IdleTimeout / time.Second),
		"evict_interval_s":     int(s.EvictionInterval / time.Second),
	}
}

// poolSettingPrefix is what every pool setting's key starts with, and none of
// canal-query's own settings.
const poolSettingPrefix = "pool_"

const poolEnabledKey = "pool_enabled"

// poolSettings are the pool settings there are, by their key in a data source's
// settings. set is s with the setting at v, as YAML or JSON reads it.
//
// Their ranges are there to catch mistakes, not to ration anything: a duration
// in the wrong unit (10 meant as minutes, 600000 as milliseconds), or one pool
// keeping most of a warehouse's connections idle (a Postgres server takes 100 in
// all by default). A platform whose tenants share a canal-query sets its own.
var poolSettings = []struct {
	key string
	set func(s *PoolSettings, v any) error
}{
	{poolEnabledKey, func(s *PoolSettings, v any) error {
		enabled, ok := v.(bool)
		if !ok {
			return fmt.Errorf("must be true or false, not %#v", v)
		}
		s.Enabled = &enabled
		return nil
	}},
	{"pool_max_total", func(s *PoolSettings, v any) (err error) {
		s.MaxTotal, err = connections(v, 100)
		return err
	}},
	{"pool_max_idle", func(s *PoolSettings, v any) (err error) {
		if s.MaxIdle, err = connections(v, 50); err != nil {
			return fmt.Errorf("%w. To keep no connections open, turn the pool off instead (%s)", err, poolEnabledKey)
		}
		return nil
	}},
	{"pool_idle_timeout_s", func(s *PoolSettings, v any) (err error) {
		s.IdleTimeout, err = seconds(v, 24*time.Hour, "1 day")
		return err
	}},
	{"pool_eviction_interval_s", func(s *PoolSettings, v any) (err error) {
		s.EvictionInterval, err = seconds(v, time.Hour, "1 hour")
		return err
	}},
}

// connections is v, a number of connections up to most.
func connections(v any, most int) (int, error) {
	n, ok := wholeNumber(v, 1, most)
	if !ok {
		return 0, fmt.Errorf("must be a whole number of connections, from 1 to %d, not %#v", most, v)
	}
	return n, nil
}

// seconds is v, a number of seconds, as a duration from a minute to most, which
// people call mostText.
func seconds(v any, most time.Duration, mostText string) (time.Duration, error) {
	n, ok := wholeNumber(v, 60, int(most/time.Second))
	if !ok {
		return 0, fmt.Errorf("must be a whole number of seconds, from 60 (1 minute) to %d (%s), not %#v", int(most/time.Second), mostText, v)
	}
	return time.Duration(n) * time.Second, nil
}

// wholeNumber is v, a number as YAML or JSON reads one, as an int; not ok
// unless it is whole, and from least to most.
func wholeNumber(v any, least, most int) (n int, ok bool) {
	var f float64
	switch v := v.(type) {
	case int:
		f = float64(v)
	case int64:
		f = float64(v)
	case float64:
		f = v
	default:
		return 0, false
	}
	if !(f >= float64(least) && f <= float64(most)) || f != math.Trunc(f) {
		return 0, false
	}
	return int(f), true
}

// SplitPoolSettings is a data source's settings as canal-query takes them: those
// of its pool, and the others, its dbsetting. settings itself is left as it is.
func SplitPoolSettings(settings map[string]any) (pool PoolSettings, dbSetting map[string]any, err error) {
	dbSetting = maps.Clone(settings)
	for _, p := range poolSettings {
		v, set := settings[p.key]
		if !set {
			continue
		}
		if err := p.set(&pool, v); err != nil {
			return PoolSettings{}, nil, fmt.Errorf("settings.%s %w", p.key, err)
		}
		delete(dbSetting, p.key)
	}
	// canal-query ignores a setting it doesn't know, so a misspelled one would
	// do nothing in silence.
	for _, key := range slices.Sorted(maps.Keys(dbSetting)) {
		if strings.HasPrefix(key, poolSettingPrefix) {
			keys := make([]string, len(poolSettings))
			for i, p := range poolSettings {
				keys[i] = p.key
			}
			return PoolSettings{}, nil, fmt.Errorf("settings.%s isn't a setting anfra knows. The pool's settings are %s", key, strings.Join(keys, ", "))
		}
	}
	return pool, dbSetting, nil
}

// PoolSettingsFromEnv are the pool settings in environ's variables that start
// with prefix, each named after its key in a data source's settings:
// <prefix>MAX_IDLE for pool_max_idle, with the same values. An empty one isn't
// set. A refused one, misspelled or with a bad value, is named apart from the
// error, for the caller to report.
func PoolSettingsFromEnv(prefix string, environ []string) (s PoolSettings, refused string, err error) {
	names := make([]string, len(poolSettings))
	for i, p := range poolSettings {
		names[i] = prefix + strings.ToUpper(strings.TrimPrefix(p.key, poolSettingPrefix))
	}
	for _, env := range environ {
		name, raw, _ := strings.Cut(env, "=")
		raw = strings.TrimSpace(raw)
		if !strings.HasPrefix(name, prefix) || raw == "" {
			continue
		}
		i := slices.Index(names, name)
		if i < 0 {
			return PoolSettings{}, name, fmt.Errorf("isn't a variable anfra knows. Those there are: %s", strings.Join(names, ", "))
		}
		var v any = raw // refused as text, unless it is one of these
		if n, err := strconv.Atoi(raw); err == nil {
			v = n
		} else if raw == "true" || raw == "false" {
			v = raw == "true"
		}
		if err := poolSettings[i].set(&s, v); err != nil {
			return PoolSettings{}, name, err
		}
	}
	return s, "", nil
}
