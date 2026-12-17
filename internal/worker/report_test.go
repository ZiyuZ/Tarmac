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
	post(`{"percent":100.0000001}`, 400)
	post(`{"percent":-0.0000001}`, 400)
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
	for _, body := range []string{`{}`, `{"phase":"build"}`, `{"label":"  "}`, `{"label":5}`, `{"config":[]}`, `{"config":null}`, `{"config":false}`, `{"conclusion":"   "}`, `{"message":"ok","unknown":1}`, `{"percent":101}`, `{"config":{}} {}`} {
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
