package query

import (
	"strings"
	"testing"
	"time"

	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
)

// The pool settings become the statement's eviction, from YAML's integers or
// JSON's floats, and aren't sent as dbsetting; the data source keeps them.
func TestPoolSettings(t *testing.T) {
	ds := datasource.DataSource{Name: "w", Connection: map[string]any{}, Settings: map[string]any{
		"require_ssl": true, "pool_idle_timeout_s": 600, "pool_eviction_interval_s": float64(90)}}
	st, err := on(ds, canalquery.Statement{})
	if err != nil {
		t.Fatal(err)
	}
	if want := (sidecar.PoolEviction{IdleTimeout: 10 * time.Minute, Interval: 90 * time.Second}); st.PoolEviction != want {
		t.Errorf("eviction %+v, want %+v", st.PoolEviction, want)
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
		for _, bad := range []any{0, -1, 0.5, 1.5, 1e300, "600", "10m", true, nil} {
			ds := datasource.DataSource{Name: "w", Connection: map[string]any{}, Settings: map[string]any{key: bad}}
			if _, err := on(ds, canalquery.Statement{}); err == nil || !strings.Contains(err.Error(), `data source "w": settings.`+key) {
				t.Errorf("%s: %#v: error %v, want the setting refused", key, bad, err)
			}
		}
	}
}
