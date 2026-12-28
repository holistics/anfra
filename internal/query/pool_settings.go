package query

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/holistics/anfra/internal/sidecar/canalquery"
)

// The settings of a data source that anfra reads itself: canal-query takes
// them beside its dbsetting, in a query's pool options.
const (
	poolEnabledSetting          = "pool_enabled"
	poolMaxTotalSetting         = "pool_max_total"
	poolMaxIdleSetting          = "pool_max_idle"
	poolIdleTimeoutSetting      = "pool_idle_timeout_s"
	poolEvictionIntervalSetting = "pool_eviction_interval_s"
)

// poolSettingPrefix is what every setting of the pool starts with, and none of
// canal-query's own.
const poolSettingPrefix = "pool_"

// poolSettings are what a data source's settings say of its connection pool.
// The zero value is a data source that says nothing of it.
type poolSettings struct {
	// Disabled is pool_enabled: false. pool_enabled: true is the default, so it
	// doesn't pool what is never pooled otherwise (canalquery's poolFor).
	Disabled bool
	Size     canalquery.PoolSize
	Eviction canalquery.PoolEviction
}

// splitPoolSettings is a data source's settings as canal-query takes them: those
// of its pool, and the others, its dbsetting. settings itself is left as it is.
func splitPoolSettings(settings map[string]any) (pool poolSettings, dbSetting map[string]any, err error) {
	dbSetting = maps.Clone(settings)
	if v, set := settings[poolEnabledSetting]; set {
		enabled, ok := v.(bool)
		if !ok {
			return poolSettings{}, nil, fmt.Errorf("settings.%s must be true or false, not %#v", poolEnabledSetting, v)
		}
		pool.Disabled = !enabled
		delete(dbSetting, poolEnabledSetting)
	}
	for _, s := range []struct {
		key  string
		n    *int
		most int
		hint string
	}{
		{poolMaxTotalSetting, &pool.Size.MaxTotal, maxPoolTotal, ""},
		{poolMaxIdleSetting, &pool.Size.MaxIdle, maxPoolIdle, ". To keep no connections open, set " + poolEnabledSetting + " to false instead"},
	} {
		v, set := settings[s.key]
		if !set {
			continue
		}
		n, ok := wholeNumber(v, 1, s.most)
		if !ok {
			return poolSettings{}, nil, fmt.Errorf("settings.%s must be a whole number of connections, from 1 to %d, not %#v%s", s.key, s.most, v, s.hint)
		}
		*s.n = n
		delete(dbSetting, s.key)
	}
	// A pool can't keep more than it holds, so the rest of max_idle would be
	// dropped in silence. The default max_idle may be over: nobody asked for it.
	if total := pool.Size.WithDefaults(canalquery.DefaultPoolSize).MaxTotal; pool.Size.MaxIdle > total {
		return poolSettings{}, nil, fmt.Errorf("settings.%s is %d, but it can't be more than %s, which is %d (%d by default). Raise %[3]s, or lower %[1]s",
			poolMaxIdleSetting, pool.Size.MaxIdle, poolMaxTotalSetting, total, canalquery.DefaultPoolSize.MaxTotal)
	}
	for _, s := range []struct {
		key string
		d   *time.Duration
		in  canalquery.PoolDurationRange
	}{
		{poolIdleTimeoutSetting, &pool.Eviction.IdleTimeout, canalquery.PoolIdleTimeoutRange},
		{poolEvictionIntervalSetting, &pool.Eviction.Interval, canalquery.PoolIntervalRange},
	} {
		v, set := settings[s.key]
		if !set {
			continue
		}
		if *s.d, err = seconds(v, s.in); err != nil {
			return poolSettings{}, nil, fmt.Errorf("settings.%s %w", s.key, err)
		}
		delete(dbSetting, s.key)
	}
	// canal-query ignores a setting it doesn't know, so a misspelled one would
	// do nothing in silence.
	for _, key := range slices.Sorted(maps.Keys(dbSetting)) {
		if strings.HasPrefix(key, poolSettingPrefix) {
			return poolSettings{}, nil, fmt.Errorf("settings.%s isn't a setting anfra knows. The pool's settings are %s, %s, %s, %s, and %s",
				key, poolEnabledSetting, poolMaxTotalSetting, poolMaxIdleSetting, poolIdleTimeoutSetting, poolEvictionIntervalSetting)
		}
	}
	return pool, dbSetting, nil
}

// The most connections a data source may set for its pool. They are there to
// catch mistakes: a Postgres server takes 100 connections in all by default, and
// one pool keeping over half of them idle would starve its other clients.
const (
	maxPoolTotal = 100
	maxPoolIdle  = 50
)

// seconds is v, a whole number of seconds, as a duration in r.
func seconds(v any, r canalquery.PoolDurationRange) (time.Duration, error) {
	least, most := int(r.Min/time.Second), int(r.Max/time.Second)
	n, ok := wholeNumber(v, least, most)
	if !ok {
		return 0, fmt.Errorf("must be a whole number of seconds, from %d to %d (%s), such as 600 for 10 minutes, not %#v", least, most, r, v)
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
