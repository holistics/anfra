package canalquery

import (
	"maps"
	"strings"
	"testing"
	"time"
)

func ptr[T any](v T) *T { return &v }

func TestPoolSettingsDefaults(t *testing.T) {
	want := func(total, idle, timeout, interval int) map[string]any {
		return map[string]any{"enabled": true, "max_total": total, "max_idle": idle, "min_evictable_idle_s": timeout, "evict_interval_s": interval}
	}
	for _, tc := range []struct {
		settings PoolSettings
		want     map[string]any
	}{
		{PoolSettings{}, want(10, 5, 3600, 900)},
		{PoolSettings{Enabled: ptr(true), MaxTotal: 3}, want(3, 5, 3600, 900)},
		{PoolSettings{MaxIdle: 20}, want(10, 20, 3600, 900)},
		{PoolSettings{IdleTimeout: 2 * time.Hour}, want(10, 5, 7200, 900)},
		// The default interval is no longer than the timeout; one set is kept.
		{PoolSettings{IdleTimeout: 10 * time.Minute}, want(10, 5, 600, 600)},
		{PoolSettings{IdleTimeout: 10 * time.Minute, EvictionInterval: 20 * time.Minute}, want(10, 5, 600, 1200)},
		{PoolSettings{Enabled: ptr(false), MaxTotal: 3}, map[string]any{"enabled": false}},
	} {
		if got := tc.settings.options("postgres"); !maps.Equal(got, tc.want) {
			t.Errorf("%+v: %v, want %v", tc.settings, got, tc.want)
		}
	}
}

// Each setting is the overrides', else the data source's, else the defaults',
// else anfra's, whatever the others are.
func TestPoolSettingsPrecedence(t *testing.T) {
	canal := NewClient("http://canal", true).WithPoolSettings(
		PoolSettings{Enabled: ptr(false), MaxTotal: 20, MaxIdle: 8, IdleTimeout: 30 * time.Minute},
		PoolSettings{MaxTotal: 3})
	got := canal.poolFor(Statement{DBType: "postgres", Pool: PoolSettings{Enabled: ptr(true), MaxTotal: 7, MaxIdle: 6}})
	if want := (map[string]any{"enabled": true, "max_total": 3, "max_idle": 6, "min_evictable_idle_s": 1800, "evict_interval_s": 900}); !maps.Equal(got, want) {
		t.Errorf("pool %v, want %v", got, want)
	}
	if got := canal.poolFor(Statement{DBType: "postgres"}); got["enabled"] != false {
		t.Errorf("a data source that says nothing: pool %v, want the default, off", got)
	}

	on := NewClient("http://canal", true).WithPoolSettings(PoolSettings{}, PoolSettings{Enabled: ptr(true)})
	if got := on.poolFor(Statement{DBType: "postgres", Pool: PoolSettings{Enabled: ptr(false)}}); got["enabled"] != true {
		t.Errorf("overridden on: pool %v", got)
	}
	if got := on.poolFor(Statement{DBType: "duckdb"}); got["enabled"] != false {
		t.Errorf("an in-memory DuckDB, overridden on: pool %v, want it unpooled still", got)
	}
	unpooled := NewClient("http://canal", false).WithPoolSettings(PoolSettings{}, PoolSettings{Enabled: ptr(true)})
	if got := unpooled.poolFor(Statement{DBType: "postgres"}); got["enabled"] != false {
		t.Errorf("a client that doesn't pool: pool %v", got)
	}
}

// A DuckDB file is pooled only when something says so: the data source, or the
// server's environment. MotherDuck is pooled as any warehouse.
func TestPoolDuckDBFile(t *testing.T) {
	on, off := PoolSettings{Enabled: ptr(true)}, PoolSettings{Enabled: ptr(false)}
	for _, tc := range []struct {
		name                          string
		dbtype                        string
		defaults, overrides, settings PoolSettings
		pooled                        bool
	}{
		{name: "nothing set", dbtype: "duckdb"},
		{name: "another setting", dbtype: "duckdb", settings: PoolSettings{MaxIdle: 2}},
		{name: "its settings", dbtype: "duckdb", settings: on, pooled: true},
		{name: "defaults", dbtype: "duckdb", defaults: on, pooled: true},
		{name: "defaults, its settings off", dbtype: "duckdb", defaults: on, settings: off},
		{name: "overrides", dbtype: "duckdb", overrides: on, settings: off, pooled: true},
		{name: "MotherDuck", dbtype: "motherduck", pooled: true},
	} {
		canal := NewClient("http://canal", true).WithPoolSettings(tc.defaults, tc.overrides)
		got := canal.poolFor(Statement{DBType: tc.dbtype, DBConfig: map[string]any{"path": "data/shop.duckdb"}, Pool: tc.settings})
		if got["enabled"] != tc.pooled {
			t.Errorf("%s: pool %v, want enabled=%v", tc.name, got, tc.pooled)
		}
	}
}

func TestPoolSettingsFromEnv(t *testing.T) {
	got, _, err := PoolSettingsFromEnv("P_", []string{"P_ENABLED=false", "P_MAX_TOTAL=20", "P_MAX_IDLE= 2 ", "P_IDLE_TIMEOUT_S=600", "P_EVICTION_INTERVAL_S=", "OTHER_MAX_IDLE=9"})
	if err != nil || got.Enabled == nil || *got.Enabled {
		t.Fatalf("%+v %v, want it disabled", got, err)
	}
	got.Enabled = nil
	if want := (PoolSettings{MaxTotal: 20, MaxIdle: 2, IdleTimeout: 10 * time.Minute}); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
	for _, bad := range []string{"P_ENABLED=1", "P_ENABLED=no", "P_MAX_TOTAL=101", "P_MAX_IDLE=0", "P_IDLE_TIMEOUT_S=10m", "P_EVICTION_INTERVAL_S=59", "P_MAX_IDEL=2"} {
		name, _, _ := strings.Cut(bad, "=")
		if _, refused, err := PoolSettingsFromEnv("P_", []string{bad}); err == nil || refused != name {
			t.Errorf("%s: refused %q, error %v, want it refused", bad, refused, err)
		}
	}
}
