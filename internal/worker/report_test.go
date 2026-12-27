package worker

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func reportFixture(t *testing.T, digits int) (*Server, func(string, int)) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "reports.jsonl")
	s := &Server{execs: map[string]*execution{"run": {
		metricsPath: path, startedAt: 1, req: model.WorkerExecRequest{ReportSignificantDigits: digits},
	}}}
	return s, func(body string, want int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/report/run", strings.NewReader(body))
		req.SetPathValue("exec_id", "run")
		rec := httptest.NewRecorder()
		s.handleReport(rec, req)
		if rec.Code != want {
			t.Fatalf("%s: status=%d body=%s", body, rec.Code, rec.Body)
		}
	}
}

func TestReportPrecision(t *testing.T) {
	s, post := reportFixture(t, 6)
	post(`{"phase":"val","stage":"val","current":1,"total":3,"step":12345678,
		"metrics":{"epoch":0.25007303534910896,"loss":0.6871535181999207,"count":12345678,"lr":0.000000123456789,"offset":-0.12345678},
		"config":{"lr":0.000000123456789},"message":"0.6871535181999207"}`, 200)
	post(`{"stage":"val","current":99999999,"total":100000000,"step":1.23456789,"metrics":{"loss":0.01}}`, 200)
	post(`{"stage":"val","current":3,"total":3}`, 200)

	req := httptest.NewRequest(http.MethodGet, "/metrics/run", nil)
	req.SetPathValue("exec_id", "run")
	rec := httptest.NewRecorder()
	s.handleGetMetrics(rec, req)
	var rows []model.WorkerMetricEntry
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &rows) != nil || len(rows) != 3 {
		t.Fatalf("read reports: %d %s", rec.Code, rec.Body)
	}
	first := rows[0]
	if first.Step == nil || *first.Step != 12345678 || string(first.Config) != `{"lr":0.000000123456789}` || first.Message != "0.6871535181999207" {
		t.Fatalf("report metadata changed: %s", rec.Body)
	}
	want := map[string]float64{"epoch": 0.250073, "loss": 0.687154, "count": 12345678, "lr": 1.23457e-7, "offset": -0.123457}
	if !maps.Equal(first.Metrics, want) {
		t.Fatalf("metrics: got %v, want %v", first.Metrics, want)
	}
	if rows[1].Step == nil || *rows[1].Step != 1.23457 {
		t.Fatalf("fractional step: %s", rec.Body)
	}
	for i, want := range []int64{1, 99999999, 3} {
		if rows[i].StageProgress == nil || *rows[i].Current != want || rows[i].Stage != "val" {
			t.Fatal(rec.Body.String())
		}
	}
}

func TestReportMetadata(t *testing.T) {
	s, send := reportFixture(t, 0)
	for _, body := range []string{`{}`, `{"phase":"build"}`, `{"config":[]}`, `{"config":null}`, `{"config":false}`, `{"conclusion":"   "}`, `{"message":"ok","unknown":1}`, `{"config":{}} {}`} {
		send(body, http.StatusBadRequest)
	}
	send(`{"config":{},"conclusion":"first"}`, http.StatusOK)
	send(`{"config":{"ids":[9007199254740993,null],"flags":{"exp":true}},"conclusion":"done","phase":"build"}`, http.StatusOK)
	send(`{"stage":" Epoch 4/10 ","current":0}`, http.StatusOK)
	data, err := os.ReadFile(s.execs["run"].metricsPath)
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(data)), "\n")
	var report model.WorkerMetricEntry
	if len(rows) != 3 || json.Unmarshal([]byte(rows[1]), &report) != nil || string(report.Config) != `{"ids":[9007199254740993,null],"flags":{"exp":true}}` || report.Conclusion != "done" || report.Phase != "build" {
		t.Fatal(string(data))
	}
	var progress model.WorkerMetricEntry
	if json.Unmarshal([]byte(rows[2]), &progress) != nil || progress.StageProgress == nil || progress.Stage != "Epoch 4/10" || progress.Current == nil || *progress.Current != 0 || progress.Message != "" {
		t.Fatal(string(data))
	}
}

func TestStageReportValidation(t *testing.T) {
	_, post := reportFixture(t, 6)
	for _, body := range []string{
		`{"stage":"val","current":1,"label":"foo"}`, `{"percent":50}`, `{"step":1}`, `{"stage":"train"}`, `{"stage":" ","current":0}`, `{"current":1}`, `{"stage":"a","current":true}`,
		`{"stage":"a","current":0,"total":0}`, `{"stage":"a","current":1.2}`, `{"stage":"a","current":-1}`, `{"stage":"a","current":2,"total":1}`,
		`{"stage":"a","current":0,"epoch":2}`, `{"stage":"a","current":0,"epochs":2}`, `{"stage":"a","current":9007199254740992}`,
	} {
		post(body, 400)
	}
	post(`{"stage":"index","current":3}`, 200)
	post(`{"stage":"Epoch 4/10","current":2,"total":10,"metrics":{"epoch":3.2,"loss":0.1}}`, 200)
}

func TestReportAuthBatchLimitAndIncrementalMetrics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reports.jsonl")
	s := &Server{execs: map[string]*execution{"run": {
		metricsPath: path,
		startedAt:   1,
		reportToken: "secret-tok",
		req:         model.WorkerExecRequest{ReportSignificantDigits: 6},
	}}}

	send := func(target, bearer, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
		req.SetPathValue("exec_id", "run")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		rec := httptest.NewRecorder()
		s.handleReport(rec, req)
		return rec
	}

	// Missing or wrong token rejected.
	if rec := send("/report/run", "", `{"message":"no-tok"}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing token: got %d", rec.Code)
	}
	if rec := send("/report/run?token=wrong", "", `{"message":"bad-tok"}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: got %d", rec.Code)
	}

	// Valid query token with single object.
	if rec := send("/report/run?token=secret-tok", "", `{"metrics":{"loss":0.5},"step":1}`); rec.Code != http.StatusOK {
		t.Fatalf("query token single: %d %s", rec.Code, rec.Body)
	}

	// Valid Bearer token with JSON array batch.
	if rec := send("/report/run", "secret-tok", `[{"metrics":{"loss":0.4},"step":2},{"message":"batch-ok"}]`); rec.Code != http.StatusOK {
		t.Fatalf("bearer batch: %d %s", rec.Code, rec.Body)
	}

	// Empty array rejected.
	if rec := send("/report/run?token=secret-tok", "", `[]`); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty batch: got %d", rec.Code)
	}

	// Oversized payload rejected with 413.
	huge := `{"message":"` + strings.Repeat("x", maxReportBodyBytes+1024) + `"}`
	if rec := send("/report/run?token=secret-tok", "", huge); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body: got %d", rec.Code)
	}

	// Incremental GET /metrics/{exec_id}?after_offset=<n>
	fetch := func(query string) ([]model.WorkerMetricEntry, string) {
		req := httptest.NewRequest(http.MethodGet, "/metrics/run"+query, nil)
		req.SetPathValue("exec_id", "run")
		rec := httptest.NewRecorder()
		s.handleGetMetrics(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("metrics %s: %d %s", query, rec.Code, rec.Body)
		}
		var rows []model.WorkerMetricEntry
		if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		return rows, rec.Header().Get("Tarmac-Metrics-Offset")
	}

	rows, off1 := fetch("")
	if len(rows) != 3 || off1 == "" || off1 == "0" {
		t.Fatalf("initial fetch: len=%d offset=%q", len(rows), off1)
	}
	// Fetching again from off1 returns empty and same offset.
	rows2, off2 := fetch("?after_offset=" + off1)
	if len(rows2) != 0 || off2 != off1 {
		t.Fatalf("empty delta: len=%d off2=%q off1=%q", len(rows2), off2, off1)
	}
	// Append one more report and fetch incrementally.
	if rec := send("/report/run?token=secret-tok", "", `{"metrics":{"loss":0.1},"step":3}`); rec.Code != http.StatusOK {
		t.Fatalf("append report: %d", rec.Code)
	}
	rows3, off3 := fetch("?after_offset=" + off1)
	if len(rows3) != 1 || rows3[0].Metrics["loss"] != 0.1 || off3 == off1 {
		t.Fatalf("delta fetch: rows=%+v off3=%q off1=%q", rows3, off3, off1)
	}
	s.execs["run"].done = true
	if rec := send("/report/run", "secret-tok", `{"message":"late"}`); rec.Code != http.StatusConflict {
		t.Fatalf("late report from previous execution: %d", rec.Code)
	}
}
