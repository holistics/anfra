package query

import (
	"strings"
	"testing"
	"time"

	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
)

// The pool settings become the statement's pool, from YAML's integers or
// JSON's floats, and aren't sent as dbsetting; the data source keeps them.
func TestPoolSettings(t *testing.T) {
	ds := datasource.DataSource{Name: "w", Connection: map[string]any{}, Settings: map[string]any{
		"require_ssl": true, "pool_idle_timeout_s": 600, "pool_eviction_interval_s": float64(90)}}
	st, err := on(ds, canalquery.Statement{})
	if err != nil {
		t.Fatal(err)
	}
	if want := (canalquery.PoolSettings{IdleTimeout: 10 * time.Minute, EvictionInterval: 90 * time.Second}); st.Pool != want {
		t.Errorf("pool %+v, want %+v", st.Pool, want)
	}
	if len(st.DBSetting) != 1 || st.DBSetting["require_ssl"] != true {
		t.Errorf("dbsetting %v, want require_ssl alone", st.DBSetting)
	}
	if len(ds.Settings) != 3 {
		t.Errorf("the data source's own settings changed: %v", ds.Settings)
	}
}

func TestPoolSettingsRefused(t *testing.T) {
	for _, key := range []string{"pool_idle_timeout_s", "pool_eviction_interval_s"} {
		for _, bad := range []any{0, -1, 59, 60.5, 86401, 600000, 1e300, "600", "10m", true, nil} {
			ds := datasource.DataSource{Name: "w", Connection: map[string]any{}, Settings: map[string]any{key: bad}}
			if _, err := on(ds, canalquery.Statement{}); err == nil || !strings.Contains(err.Error(), `data source "w": settings.`+key) {
				t.Errorf("%s: %#v: error %v, want the setting refused", key, bad, err)
			}
		}
	}
}

// pool_enabled is the statement's to carry, and isn't sent as dbsetting; a data
// source the host marks Unpooled stays so, whatever it says.
func TestPoolEnabled(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		ds := datasource.DataSource{Name: "w", Connection: map[string]any{}, Settings: map[string]any{"pool_enabled": enabled}, Unpooled: true}
		st, err := on(ds, canalquery.Statement{})
		if err != nil {
			t.Fatal(err)
		}
		if st.Pool.Enabled == nil || *st.Pool.Enabled != enabled || !st.Unpooled || len(st.DBSetting) != 0 {
			t.Errorf("%v: pool %+v, unpooled %v, dbsetting %v", enabled, st.Pool, st.Unpooled, st.DBSetting)
		}
	}
}

func TestPoolEnabledRefused(t *testing.T) {
	for _, bad := range []any{"false", "no", 0, nil} {
		ds := datasource.DataSource{Name: "w", Connection: map[string]any{}, Settings: map[string]any{"pool_enabled": bad}}
		if _, err := on(ds, canalquery.Statement{}); err == nil || !strings.Contains(err.Error(), `data source "w": settings.pool_enabled must be true or false`) {
			t.Errorf("%#v: error %v, want the setting refused", bad, err)
		}
	}
}

// The pool's sizes become the statement's, and aren't sent as dbsetting. A
// max_idle over max_total is taken: canal-query's pool keeps to max_total.
func TestPoolSizeSettings(t *testing.T) {
	for _, tc := range []struct {
		settings map[string]any
		want     canalquery.PoolSettings
	}{
		{map[string]any{"pool_max_total": 20, "pool_max_idle": float64(15)}, canalquery.PoolSettings{MaxTotal: 20, MaxIdle: 15}},
		{map[string]any{"pool_max_total": 2}, canalquery.PoolSettings{MaxTotal: 2}},
		{map[string]any{"pool_max_idle": 10}, canalquery.PoolSettings{MaxIdle: 10}},
		{map[string]any{"pool_max_total": 3, "pool_max_idle": 5}, canalquery.PoolSettings{MaxTotal: 3, MaxIdle: 5}},
	} {
		ds := datasource.DataSource{Name: "w", Connection: map[string]any{}, Settings: tc.settings}
		st, err := on(ds, canalquery.Statement{})
		if err != nil {
			t.Fatal(err)
		}
		if st.Pool != tc.want || len(st.DBSetting) != 0 {
			t.Errorf("%v: size %+v, dbsetting %v, want %+v and none", tc.settings, st.Pool, st.DBSetting, tc.want)
		}
	}
}

func TestPoolSizeSettingsRefused(t *testing.T) {
	for _, key := range []string{"pool_max_total", "pool_max_idle"} {
		for _, bad := range []any{0, -1, 1.5, 101, 1e300, "5", true, nil} {
			ds := datasource.DataSource{Name: "w", Connection: map[string]any{}, Settings: map[string]any{key: bad}}
			if _, err := on(ds, canalquery.Statement{}); err == nil || !strings.Contains(err.Error(), `data source "w": settings.`+key+" must be") {
				t.Errorf("%s: %#v: error %v, want the setting refused", key, bad, err)
			}
		}
	}
	most := datasource.DataSource{Name: "w", Connection: map[string]any{}, Settings: map[string]any{"pool_max_total": 100, "pool_max_idle": 50}}
	if _, err := on(most, canalquery.Statement{}); err != nil {
		t.Errorf("the most connections: %v", err)
	}
	most.Settings["pool_max_idle"] = 51
	if _, err := on(most, canalquery.Statement{}); err == nil || !strings.Contains(err.Error(), "from 1 to 50, not 51") {
		t.Errorf("51 idle: error %v, want it refused", err)
	}
}

// Each duration takes its range's ends, and an interval stops at an hour.
func TestPoolDurationRanges(t *testing.T) {
	for _, tc := range []struct {
		key     string
		seconds int
		ok      bool
	}{
		{"pool_idle_timeout_s", 60, true},
		{"pool_idle_timeout_s", 86400, true},
		{"pool_eviction_interval_s", 60, true},
		{"pool_eviction_interval_s", 3600, true},
		{"pool_eviction_interval_s", 3601, false},
	} {
		ds := datasource.DataSource{Name: "w", Connection: map[string]any{}, Settings: map[string]any{tc.key: tc.seconds}}
		if _, err := on(ds, canalquery.Statement{}); (err == nil) != tc.ok {
			t.Errorf("%s: %d: error %v, want ok %v", tc.key, tc.seconds, err, tc.ok)
		}
	}
}

// A misspelled pool setting is refused, naming those there are; another setting
// anfra doesn't know is canal-query's to read.
func TestUnknownPoolSettingRefused(t *testing.T) {
	ds := datasource.DataSource{Name: "w", Connection: map[string]any{}, Settings: map[string]any{"pool_max_idel": 2}}
	if _, err := on(ds, canalquery.Statement{}); err == nil || !strings.Contains(err.Error(), "settings.pool_max_idel isn't") || !strings.Contains(err.Error(), "pool_max_idle") {
		t.Errorf("error %v, want pool_max_idel refused, and pool_max_idle named", err)
	}
	ds.Settings = map[string]any{"sql_modes": "ANSI_QUOTES"}
	if st, err := on(ds, canalquery.Statement{}); err != nil || st.DBSetting["sql_modes"] != "ANSI_QUOTES" {
		t.Errorf("dbsetting %v, error %v, want sql_modes passed on", st.DBSetting, err)
	}
}
