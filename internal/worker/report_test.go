package worker

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestReportMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reports.jsonl")
	s := &Server{execs: map[string]*execution{"run": {metricsPath: path}}}
	send := func(body string, want int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/report/run", strings.NewReader(body))
		req.SetPathValue("exec_id", "run")
		rec := httptest.NewRecorder()
		s.handleReport(rec, req)
		if rec.Code != want {
			t.Fatalf("%s: status=%d body=%s", body, rec.Code, rec.Body.String())
		}
	}
	for _, body := range []string{`{}`, `{"phase":"build"}`, `{"label":"  "}`, `{"label":5}`, `{"config":[]}`, `{"config":null}`, `{"config":false}`, `{"conclusion":"   "}`, `{"message":"ok","unknown":1}`, `{"percent":101}`, `{"config":{}} {}`} {
		send(body, http.StatusBadRequest)
	}
	send(`{"config":{},"conclusion":"first"}`, http.StatusOK)
	send(`{"config":{"ids":[9007199254740993,null],"flags":{"exp":true}},"conclusion":"done","phase":"build"}`, http.StatusOK)
	send(`{"label":"  Exporting  "}`, http.StatusOK)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(data)), "\n")
	var report model.WorkerMetricEntry
	if len(rows) != 3 || json.Unmarshal([]byte(rows[1]), &report) != nil || string(report.Config) != `{"ids":[9007199254740993,null],"flags":{"exp":true}}` || report.Conclusion != "done" || report.Phase != "build" {
		t.Fatal(string(data))
	}
	var label model.WorkerMetricEntry
	if json.Unmarshal([]byte(rows[2]), &label) != nil || label.Label != "Exporting" || label.Message != "" {
		t.Fatal(string(data))
	}
}
