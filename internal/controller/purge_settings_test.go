package controller

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestAutoPurgeDaysSetting(t *testing.T) {
	env := setupTestController(t)
	url := env.baseURL + "/api/settings"
	check := func(want int) {
		t.Helper()
		code, data := doJSONReq(t, "GET", url, nil)
		var got struct {
			Days *int `json:"auto_purge_days"`
		}
		if code != http.StatusOK || json.Unmarshal(data, &got) != nil || got.Days == nil || *got.Days != want {
			t.Fatalf("want auto_purge_days=%d, got %d %s", want, code, data)
		}
		if persisted := loadSettings(env.store); persisted.AutoPurgeDays != want || persisted.AutoArchiveHours != 0 {
			t.Fatalf("unexpected persisted settings: %+v", persisted)
		}
	}
	check(0)
	for _, days := range []int{7, 30, 90, 0} {
		code, data := doJSONReq(t, "PUT", url, map[string]int{"auto_purge_days": days})
		if code != http.StatusOK {
			t.Fatalf("set %d: got %d %s", days, code, data)
		}
		check(days)
	}
	for _, invalid := range []any{-1, 1, 24, 91, 7.5, "7"} {
		code, data := doJSONReq(t, "PUT", url, map[string]any{"auto_purge_days": invalid, "auto_archive_hours": 24})
		if code != http.StatusBadRequest {
			t.Fatalf("invalid setting %v: got %d %s", invalid, code, data)
		}
	}
	check(0)
	for _, invalid := range []string{"1", "invalid"} {
		if err := env.store.SetSettings(t.Context(), map[string]string{"auto_purge_days": invalid}); err != nil {
			t.Fatal(err)
		}
		if loadSettings(env.store).AutoPurgeDays != 0 {
			t.Fatalf("invalid persisted value %q must leave automatic deletion off", invalid)
		}
	}
}
