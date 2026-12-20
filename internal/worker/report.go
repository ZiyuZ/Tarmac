package worker

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// Keep counters intact and preserve the scale of small measurements such as
// learning rates. Finite, fractional float64s are well below the overflow limit.
func reportNumber(v float64, digits int) float64 {
	if math.Trunc(v) == v {
		return v
	}
	rounded, _ := strconv.ParseFloat(strconv.FormatFloat(v, 'g', digits, 64), 64)
	return rounded
}

func validateAndNormalizeReport(report *model.WorkerReportRequest, digits int) error {
	if report.Config != nil && (len(report.Config) == 0 || report.Config[0] != '{') {
		return errors.New("config must be a JSON object")
	}
	if report.StageProgress != nil {
		if err := report.StageProgress.Normalize(); err != nil {
			return err
		}
	}
	report.Conclusion = strings.TrimSpace(report.Conclusion)
	report.Phase = model.MetricPhase(report.Phase)
	if report.Step != nil && len(report.Metrics) == 0 {
		return errors.New("step requires metrics")
	}
	if report.Config == nil && report.Conclusion == "" && strings.TrimSpace(report.Message) == "" &&
		report.StageProgress == nil && len(report.Metrics) == 0 {
		return errors.New("empty report")
	}
	// Normalize once before the report enters the worker log and is replayed
	// to the controller. Configuration and free text are application data.
	if digits > 0 {
		for key, value := range report.Metrics {
			report.Metrics[key] = reportNumber(value, digits)
		}
		if report.Step != nil {
			*report.Step = reportNumber(*report.Step, digits)
		}
	}
	return nil
}

func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	execID := r.PathValue("exec_id")
	ex, ok := s.getExec(execID)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "execution not found")
		return
	}
	if ex.reportToken != "" {
		tok := r.URL.Query().Get("token")
		if tok == "" {
			if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
				tok = strings.TrimPrefix(auth, "Bearer ")
			}
		}
		if subtle.ConstantTimeCompare([]byte(tok), []byte(ex.reportToken)) != 1 {
			writeJSONError(w, http.StatusUnauthorized, "invalid report token")
			return
		}
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxReportBodyBytes)
	rawBody, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "report payload too large")
			return
		}
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("read body: %v", err))
		return
	}
	trimmed := bytes.TrimSpace(rawBody)
	if len(trimmed) == 0 {
		writeJSONError(w, http.StatusBadRequest, "empty report")
		return
	}

	var reports []model.WorkerReportRequest
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if trimmed[0] == '[' {
		if err := decoder.Decode(&reports); err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid json: %v", err))
			return
		}
		if decoder.Decode(new(json.RawMessage)) != io.EOF {
			writeJSONError(w, http.StatusBadRequest, "expected a single JSON payload")
			return
		}
		if len(reports) == 0 {
			writeJSONError(w, http.StatusBadRequest, "empty report")
			return
		}
		if len(reports) > maxReportBatchSize {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("report batch exceeds limit of %d", maxReportBatchSize))
			return
		}
	} else {
		var single model.WorkerReportRequest
		if err := decoder.Decode(&single); err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid json: %v", err))
			return
		}
		if decoder.Decode(new(json.RawMessage)) != io.EOF {
			writeJSONError(w, http.StatusBadRequest, "expected a single JSON report")
			return
		}
		reports = []model.WorkerReportRequest{single}
	}

	now := model.NowUnix()
	var buf bytes.Buffer
	for i := range reports {
		if err := validateAndNormalizeReport(&reports[i], ex.req.ReportSignificantDigits); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		record := model.WorkerMetricEntry{
			Config:        reports[i].Config,
			Conclusion:    reports[i].Conclusion,
			Timestamp:     now,
			Phase:         reports[i].Phase,
			Step:          reports[i].Step,
			StageProgress: reports[i].StageProgress,
			Message:       reports[i].Message,
			Metrics:       reports[i].Metrics,
		}
		line, err := json.Marshal(record)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}

	ex.mu.Lock()
	f, err := os.OpenFile(ex.metricsPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err == nil {
		_, err = f.Write(buf.Bytes())
		if err == nil {
			ex.activity.ReportAt = now
		}
		_ = f.Close()
	}
	ex.mu.Unlock()

	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("write metrics: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleGetMetrics(w http.ResponseWriter, r *http.Request) {
	execID := r.PathValue("exec_id")
	ex, ok := s.getExec(execID)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "execution not found")
		return
	}
	if !canAccess(callerOwner(r.Context()), ex.owner) {
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}
	var afterOffset int64
	if raw := r.URL.Query().Get("after_offset"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed < 0 {
			writeJSONError(w, http.StatusBadRequest, "after_offset must be a non-negative integer")
			return
		}
		afterOffset = parsed
	}

	ex.mu.Lock()
	// A cancelled queue entry never established a start offset. Its shared
	// output directory may still hold reports from previous attempts.
	if ex.startedAt == 0 {
		ex.mu.Unlock()
		w.Header().Set("Tarmac-Metrics-Offset", "0")
		writeJSON(w, http.StatusOK, []json.RawMessage{})
		return
	}
	metricsPath := ex.metricsPath
	start := ex.metricsStart
	ex.mu.Unlock()

	f, err := os.Open(metricsPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			w.Header().Set("Tarmac-Metrics-Offset", "0")
			writeJSON(w, http.StatusOK, []json.RawMessage{})
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	available := info.Size() - start
	if available < 0 {
		available = 0
	}
	if afterOffset >= available {
		w.Header().Set("Tarmac-Metrics-Offset", strconv.FormatInt(available, 10))
		writeJSON(w, http.StatusOK, []json.RawMessage{})
		return
	}
	if _, err := f.Seek(start+afterOffset, io.SeekStart); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Reports can exceed the default 64 KiB token limit of bufio.Scanner.
	items := make([]json.RawMessage, 0)
	decoder := json.NewDecoder(bytes.NewReader(raw))
	var consumed int64
	for {
		var item json.RawMessage
		if err := decoder.Decode(&item); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		items = append(items, item)
		consumed = decoder.InputOffset()
	}
	for consumed < int64(len(raw)) && (raw[consumed] == '\n' || raw[consumed] == '\r' || raw[consumed] == ' ' || raw[consumed] == '\t') {
		consumed++
	}
	w.Header().Set("Tarmac-Metrics-Offset", strconv.FormatInt(afterOffset+consumed, 10))
	writeJSON(w, http.StatusOK, items)
}
