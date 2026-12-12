package controller

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestSharedUISettings(t *testing.T) {
	env := setupTestController(t)
	url := env.baseURL + "/api/settings"
	events, stop := env.ctrl.events.Subscribe()
	defer stop()

	check := func(patch string) model.Settings {
		t.Helper()
		if patch != "" {
			code, data := doJSONReq(t, "PUT", url, json.RawMessage(patch))
			if code != 200 {
				t.Fatalf("PUT %s: %d %s", patch, code, data)
			}
			select {
			case ev := <-events:
				if ev.Type != "settings_updated" || !bytes.Equal(ev.Data, bytes.TrimSpace(data)) {
					t.Fatalf("unexpected settings event: %s %s, want %s", ev.Type, ev.Data, data)
				}
			default:
				t.Fatal("missing settings event")
			}
		}
		code, data := doJSONReq(t, "GET", url, nil)
		var got model.Settings
		if code != 200 || json.Unmarshal(data, &got) != nil || !reflect.DeepEqual(got, loadSettings(env.store)) {
			t.Fatalf("GET does not match reloaded database: %d %s", code, data)
		}
		return got
	}
	defaults := check("").UI
	if defaults.Theme != "light" || defaults.Lang != "auto" || defaults.MetricsView != "chart" || defaults.MetricsTransposed ||
		defaults.LightPalette != "paper" || defaults.DarkPalette != "slate" ||
		defaults.Layout != "auto" || defaults.MetricDecimals != 4 || defaults.EMAEnabled || defaults.EMAAlpha != 0.6 ||
		defaults.Sort.Key != "" || !defaults.Sort.Ascending || defaults.Filters == nil || defaults.Projects == nil {
		t.Fatalf("incomplete UI defaults: %+v", defaults)
	}
	previous := defaults.LightPalette
	for _, pair := range []struct{ light, dark model.Palette }{{"sage", "tokyo-night"}, {"sand", "one-dark"}, {"paper", "slate"}} {
		dark := check(fmt.Sprintf(`{"ui":{"theme":"dark","darkPalette":%q}}`, pair.dark)).UI
		light := check(fmt.Sprintf(`{"ui":{"theme":"light","lightPalette":%q}}`, pair.light)).UI
		if dark.LightPalette != previous || dark.DarkPalette != pair.dark || light.DarkPalette != pair.dark || light.LightPalette != pair.light {
			t.Fatalf("palette update for %v: dark=%+v light=%+v", pair, dark, light)
		}
		previous = pair.light
	}
	const id = `["val","指标/mae"]`
	first := check(`{"ui":{
		"theme":"dark","lang":"zh-CN","layout":"split","metricsView":"table","metricsTransposed":true,"metricDecimals":3,
		"emaEnabled":true,"emaAlpha":0.25,"sort":{"key":"[\"val\",\"指标/mae\"]","ascending":false},
		"filters":[{"tab":"active","search":"train","status":"running"}],
		"projects":{"exp/a":{"favorites":["[\"val\",\"指标/mae\"]"],"primary":{"id":"[\"val\",\"指标/mae\"]","goal":"min"}}}
	}}`).UI
	focus := first.Projects["exp/a"]
	if first.Theme != "dark" || first.Lang != "zh-CN" || first.MetricsView != "table" || !first.MetricsTransposed || first.Layout != "split" ||
		first.MetricDecimals != 3 || !first.EMAEnabled || first.EMAAlpha != 0.25 || first.Sort.Key != id ||
		first.Sort.Ascending || focus == nil || focus.Primary == nil || focus.Primary.ID != id ||
		focus.Primary.Goal != "min" || len(focus.Favorites) != 1 || focus.Favorites[0] != id ||
		len(first.Filters) != 1 || first.Filters[0].Search != "train" {
		t.Fatalf("wrong UI after update: %+v", first)
	}

	s := check(`{"default_max_retries":2}`)
	if !reflect.DeepEqual(s.UI, first) {
		t.Fatal("scheduler update changed UI preferences")
	}
	s = check(`{"ui":{"projects":{"exp/b":{"favorites":[]}},"emaEnabled":false}}`)
	if s.DefaultMaxRetries != 2 || s.UI.EMAEnabled || !s.UI.MetricsTransposed || s.UI.Sort != first.Sort ||
		len(s.UI.Projects) != 2 || !reflect.DeepEqual(s.UI.Projects["exp/a"], focus) ||
		!reflect.DeepEqual(s.UI.Filters, first.Filters) {
		t.Fatal("partial update lost preferences from another device")
	}

	s.UI.MetricsTransposed = false
	if got := check(`{"ui":{"metricsTransposed":false}}`); !reflect.DeepEqual(got, s) {
		t.Fatalf("turning off transposition changed other preferences: %+v", got.UI)
	}

	// Replacing a whole project can clear its primary, null removes a project.
	s = check(`{"ui":{"projects":{"exp/a":{"favorites":[]},"exp/b":null},"filters":[],"sort":{"key":"","ascending":true}}}`)
	if len(s.UI.Projects) != 1 || s.UI.Projects["exp/a"] == nil || s.UI.Projects["exp/a"].Primary != nil ||
		len(s.UI.Projects["exp/a"].Favorites) != 0 || len(s.UI.Filters) != 0 || s.UI.Sort != defaults.Sort {
		t.Fatalf("clear preferences: %+v", s.UI)
	}
}

func TestLoadUISettingsWithNoPalettes(t *testing.T) {
	env := setupTestController(t)
	if err := env.store.SetSettings(t.Context(), map[string]string{"ui": `{"theme":"dark","lang":"zh-CN"}`}); err != nil {
		t.Fatal(err)
	}
	ui := loadSettings(env.store).UI
	if ui.Theme != "dark" || ui.Lang != "zh-CN" || ui.LightPalette != "paper" || ui.DarkPalette != "slate" {
		t.Fatalf("missing palette preferences: %+v", ui)
	}
}

func TestRejectUISettingsAtomically(t *testing.T) {
	env := setupTestController(t)
	url := env.baseURL + "/api/settings"
	code, data := doJSONReq(t, "PUT", url, json.RawMessage(`{"ui":{
		"projects":{"exp":{"favorites":["loss"]}},
		"filters":[{"tab":"archived","search":"abc","status":"all"}]
	}}`))
	if code != 200 {
		t.Fatalf("setup: %d %s", code, data)
	}
	before := loadSettings(env.store)
	events, stop := env.ctrl.events.Subscribe()
	defer stop()
	for _, bad := range []string{
		`{"theme":"unknown"}`, `{"lang":"bad"}`, `{"metricsView":"grid"}`, `{"layout":"table"}`,
		`{"lightPalette":"one-dark"}`, `{"darkPalette":"sand"}`, `{"lightPalette":"sage","darkPalette":"unknown"}`,
		`{"lightPalette":null}`, `{"darkPalette":null}`, `{"darkPalette":2}`, `{"lightPalette":""}`,
		`{"metricsTransposed":"false"}`, `{"metricsTransposed":1}`,
		`{"metricDecimals":0}`, `{"metricDecimals":7}`, `{"metricDecimals":1.5}`,
		`{"emaEnabled":"yes"}`, `{"emaAlpha":0.09}`, `{"emaAlpha":1}`, `{"sort":{"asc":true}}`,
		`{"projects":null}`, `{"projects":{"exp":{"favorites":[],"primary":{"id":"x","goal":"up"}}}}`,
		`{"projects":{"exp":{"favorites":[""]}}}`, `{"filters":[{"tab":"archived","status":"bogus"}]}`,
		`{"filters":[{"tab":"other","status":"all"}]}`, `{"projects":{"exp":null},"unknown":true}`,
	} {
		code, data := doJSONReq(t, "PUT", url, json.RawMessage(`{"default_max_retries":3,"ui":`+bad+`}`))
		if code != http.StatusBadRequest {
			t.Fatalf("accepted %s: %d %s", bad, code, data)
		}
	}

	if _, err := env.store.DB().ExecContext(t.Context(), `CREATE TRIGGER reject_preferences BEFORE UPDATE ON settings
		WHEN NEW.key = 'ui' BEGIN SELECT RAISE(ABORT, 'write failed'); END`); err != nil {
		t.Fatal(err)
	}
	code, _ = doJSONReq(t, "PUT", url, json.RawMessage(`{"default_max_retries":2,"ui":{"projects":{"exp":null}}}`))
	if code != 500 || !reflect.DeepEqual(before, env.ctrl.getSettings()) || !reflect.DeepEqual(before, loadSettings(env.store)) {
		t.Fatalf("invalid or failed write affected a published snapshot or database: %d", code)
	}
	select {
	case ev := <-events:
		t.Fatalf("failed update emitted %s", ev.Type)
	default:
	}
}

func TestConcurrentUISettingsUpdates(t *testing.T) {
	env := setupTestController(t)
	const clients = 8
	var wg sync.WaitGroup
	for i := range clients {
		wg.Go(func() {
			body := fmt.Sprintf(`{"ui":{"projects":{"project-%d":{"favorites":[]}}}}`, i)
			req := httptest.NewRequest("PUT", "/api/settings", bytes.NewBufferString(body))
			rec := httptest.NewRecorder()
			env.ctrl.Handler().ServeHTTP(rec, req)
			if rec.Code != 200 {
				t.Errorf("update %d: %d %s", i, rec.Code, rec.Body.String())
			}
		})
	}
	wg.Wait()
	if got := env.ctrl.getSettings(); len(got.UI.Projects) != clients || !reflect.DeepEqual(got, loadSettings(env.store)) {
		t.Fatal("concurrent project updates were lost")
	}
}
