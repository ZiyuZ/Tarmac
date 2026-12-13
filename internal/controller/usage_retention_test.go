package controller

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func TestNodeUsageRetention(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		st, err := store.Open(filepath.Join(t.TempDir(), "usage.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		if err := st.SetSettings(ctx, map[string]string{"usage_retention_hours": "2"}); err != nil {
			t.Fatal(err)
		}
		now := time.Now().Unix()
		seedArchiveBatch(t, st, "train", model.Job{Status: model.JobStatusSucceeded})
		if err := st.InsertJobMetric(ctx, &model.JobMetric{
			JobID: "train-0", Metrics: map[string]float64{"loss": 0.1}, CreatedAt: now - 7201,
		}); err != nil {
			t.Fatal(err)
		}
		for _, node := range []string{"offline", "removed"} {
			for _, age := range []int64{7201, 7200, 7140, 3600, 3540, 0} {
				if err := st.AppendNodeUsage(ctx, &model.NodeUsage{NodeID: node, CreatedAt: now - age}); err != nil {
					t.Fatal(err)
				}
			}
		}
		c := New(Config{}, st, nil, nil, nil)
		defer c.notify.Close()
		stop := c.startRetentionLoop(ctx)
		defer stop()
		check := func(want ...int64) {
			t.Helper()
			synctest.Wait()
			for _, node := range []string{"offline", "removed"} {
				rows, err := st.ListNodeUsage(ctx, node, 0)
				if err != nil {
					t.Fatal(err)
				}
				var ages []int64
				for _, row := range rows {
					ages = append(ages, now-row.CreatedAt)
				}
				if !slices.Equal(ages, want) {
					t.Fatalf("%s retained sample ages at startup %v, want %v", node, ages, want)
				}
			}
		}
		// The retention window includes its lower boundary.
		check(7200, 7140, 3600, 3540, 0)
		time.Sleep(time.Minute)
		check(7140, 3600, 3540, 0)

		update := func(body string, want int) {
			t.Helper()
			req := httptest.NewRequestWithContext(ctx, http.MethodPut, "/api/settings", strings.NewReader(body))
			w := httptest.NewRecorder()
			c.Handler().ServeHTTP(w, req)
			if w.Code != want {
				t.Fatalf("updating settings: got %d %s, want %d", w.Code, w.Body, want)
			}
		}
		update(`{"usage_retention_hours":1,"auto_archive_hours":-1}`, http.StatusBadRequest)
		check(7140, 3600, 3540, 0)
		update(`{"usage_retention_hours":1}`, http.StatusOK)
		check(3540, 0)
		update(`{"usage_retention_hours":2}`, http.StatusOK)
		time.Sleep(time.Minute)
		check(3540, 0)
		if metrics, err := st.ListJobMetrics(ctx, "train-0", 0); err != nil || len(metrics) != 1 {
			t.Fatalf("lost training metrics: %+v, %v", metrics, err)
		}
	})
}
