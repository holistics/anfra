package query

import (
	"fmt"
	"maps"
	"math"
	"time"

	"github.com/holistics/anfra/internal/sidecar/canalquery"
)

// The settings of a data source that anfra reads itself: canal-query takes
// them beside its dbsetting, in a query's pool options.
const (
	poolIdleTimeoutSetting      = "pool_idle_timeout_s"
	poolEvictionIntervalSetting = "pool_eviction_interval_s"
)

// splitPoolEviction is a data source's settings as canal-query takes them: the
// pool eviction they set, and the others, its dbsetting. settings itself is
// left as it is.
func splitPoolEviction(settings map[string]any) (eviction canalquery.PoolEviction, dbSetting map[string]any, err error) {
	dbSetting = maps.Clone(settings)
	for _, s := range []struct {
		key string
		d   *time.Duration
	}{{poolIdleTimeoutSetting, &eviction.IdleTimeout}, {poolEvictionIntervalSetting, &eviction.Interval}} {
		v, set := settings[s.key]
		if !set {
			continue
		}
		if *s.d, err = seconds(v); err != nil {
			return canalquery.PoolEviction{}, nil, fmt.Errorf("settings.%s %w", s.key, err)
		}
		delete(dbSetting, s.key)
	}
	return eviction, dbSetting, nil
}

// maxPoolSeconds is the longest a pool setting may be, a year: past any use,
// and well within what a time.Duration holds.
const maxPoolSeconds = 365 * 24 * 60 * 60

// seconds is v, a whole number of seconds as YAML or JSON reads one, as a
// duration.
func seconds(v any) (time.Duration, error) {
	var n float64
	switch v := v.(type) {
	case int:
		n = float64(v)
	case int64:
		n = float64(v)
	case float64:
		n = v
	}
	if !(n >= 1 && n <= maxPoolSeconds) || n != math.Trunc(n) {
		return 0, fmt.Errorf("must be a whole number of seconds, from 1 to %d (a year), such as 600 for 10 minutes, not %#v", maxPoolSeconds, v)
	}
	return time.Duration(n) * time.Second, nil
}
