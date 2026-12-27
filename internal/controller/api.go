package controller

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func (c *Controller) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"version": c.cfg.Version})
	})

	mux.HandleFunc("GET /api/status", c.handleStatus)
	mux.HandleFunc("GET /api/storage", c.handleStorageSnapshots)
	mux.HandleFunc("POST /api/storage", c.handleStorageScan)

	// Nodes
	mux.HandleFunc("GET /api/ssh/hosts", c.handleListSSHHosts)
	mux.HandleFunc("GET /api/nodes", c.handleListNodes)
	mux.HandleFunc("POST /api/nodes", c.handleCreateNode)
	mux.HandleFunc("POST /api/nodes/test", c.handleTestNode)
	mux.HandleFunc("PUT /api/nodes/{id}", c.handleUpdateNode)
	mux.HandleFunc("DELETE /api/nodes/{id}", c.handleDeleteNode)
	mux.HandleFunc("POST /api/nodes/{id}/start", c.handleStartNode)
	mux.HandleFunc("POST /api/nodes/{id}/stop", c.handleStopNode)
	mux.HandleFunc("POST /api/nodes/{id}/pause", c.handlePauseNode(true))
	mux.HandleFunc("POST /api/nodes/{id}/resume", c.handlePauseNode(false))
	mux.HandleFunc("POST /api/nodes/{id}/default", c.handleSetDefaultNode)
	mux.HandleFunc("GET /api/nodes/{id}/usage", c.handleNodeUsage)
	mux.HandleFunc("GET /api/nodes/{id}/resources/resolve", c.handleResolveResources)
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		mux.HandleFunc(method+" /api/nodes/{id}/resources", c.handleResources)
		mux.HandleFunc(method+" /api/nodes/{id}/resources/external", c.handleExternalResources)
	}

	// Batches
	mux.HandleFunc("GET /api/batches", c.handleListBatches)
	mux.HandleFunc("GET /api/batches/{id}", c.handleGetBatch)
	mux.HandleFunc("PATCH /api/batches/{id}", c.handleEditBatch)
	mux.HandleFunc("GET /api/batches/{id}/metrics-summary", c.handleBatchMetricsSummary)
	mux.HandleFunc("POST /api/batches/archive-completed", c.handleArchiveCompletedBatches)
	mux.HandleFunc("POST /api/batches/purge", c.handlePurge)
	mux.HandleFunc("POST /api/batches/{id}/reorder", c.handleReorderBatch)
	mux.HandleFunc("POST /api/batches/{id}/pause", c.handlePauseBatch(true))
	mux.HandleFunc("POST /api/batches/{id}/resume", c.handlePauseBatch(false))
	mux.HandleFunc("POST /api/batches/{id}/cancel", c.handleCancelBatch)
	mux.HandleFunc("POST /api/batches/{id}/archive", c.handleArchiveBatch)
	mux.HandleFunc("POST /api/batches/{id}/unarchive", c.handleUnarchiveBatch)
	mux.HandleFunc("POST /api/batches/submit", c.handleSubmitBatch)

	mux.HandleFunc("GET /api/results/{id}", c.handleResult)
	mux.HandleFunc("GET /api/compare", c.handleCompare)
	mux.HandleFunc("GET /api/jobs/{id}/diagnose", c.handleDiagnose)
	mux.HandleFunc("POST /api/jobs/{id}/promote-resource", c.handlePromoteResource)

	// Jobs
	mux.HandleFunc("POST /api/jobs", c.handleCreateJob)
	mux.HandleFunc("GET /api/jobs", c.handleListJobs)
	mux.HandleFunc("GET /api/jobs/{id}", c.handleGetJob)
	mux.HandleFunc("PATCH /api/jobs/{id}", c.handleEditJob)
	mux.HandleFunc("GET /api/jobs/{id}/revisions", c.handleJobRevisions)
	mux.HandleFunc("POST /api/jobs/{id}/cancel", c.handleCancelJob)
	mux.HandleFunc("POST /api/jobs/{id}/requeue", c.handleRequeueJob)
	mux.HandleFunc("POST /api/jobs/{id}/restart", c.handleRestartJob)
	mux.HandleFunc("POST /api/jobs/{id}/retry", c.handleRetryJob)
	mux.HandleFunc("POST /api/jobs/{id}/priority", c.handlePriorityJob)
	mux.HandleFunc("POST /api/jobs/{id}/reorder", c.handleReorderJob)
	mux.HandleFunc("GET /api/jobs/{id}/attempts", c.handleJobAttempts)
	mux.HandleFunc("GET /api/jobs/{id}/logs", c.handleJobLogs)
	mux.HandleFunc("GET /api/jobs/{id}/metrics", c.handleJobMetrics)
	mux.HandleFunc("GET /api/jobs/{id}/files", c.handleJobFiles)

	// Notifiers & Notifications
	mux.HandleFunc("GET /api/notifiers", c.handleListNotifiers)
	mux.HandleFunc("POST /api/notifiers", c.handleUpsertNotifier)
	mux.HandleFunc("POST /api/notifiers/{name}/test", c.handleTestNotifier)
	mux.HandleFunc("DELETE /api/notifiers/{name}", c.handleDeleteNotifier)
	mux.HandleFunc("GET /api/notifications", c.handleListNotifications)
	mux.HandleFunc("PUT /api/notifications/archive", c.handleArchiveNotifications)

	// Settings
	mux.HandleFunc("GET /api/settings", c.handleGetSettings)
	mux.HandleFunc("PUT /api/settings", c.handleUpdateSettings)

	// Global SSE stream
	mux.HandleFunc("GET /api/events", c.handleEvents)

	if c.cfg.StaticHandler != nil {
		mux.Handle("/", c.cfg.StaticHandler)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		mux.ServeHTTP(w, r)
	})
}

func (c *Controller) handleStatus(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	batch, job, all := q.Get("batch_id"), q.Get("job_id"), q.Get("all")
	if (q.Has("batch_id") && batch == "") || (q.Has("job_id") && job == "") || (q.Has("all") && all != "1") ||
		(batch != "" && job != "") || (all != "" && (batch != "" || job != "")) {
		writeJSONError(w, http.StatusBadRequest, "specify at most one of batch_id, job_id or all=1")
		return
	}
	status, err := c.store.Status(r.Context(), batch, job, all == "1")
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// --- Global SSE handler ---

func (c *Controller) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Connection", "keep-alive")

	ch, unsub := c.events.Subscribe()
	defer unsub()
	flusher.Flush()

	keepalive := time.NewTicker(25 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepalive.C:
			if _, err := w.Write([]byte(": keepalive\n\n")); err != nil {
				return
			}
			flusher.Flush()
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if _, err := w.Write(formatSSE(ev)); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func decodeRequest(body io.Reader, dst any) error {
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if dec.Decode(new(json.RawMessage)) != io.EOF {
		return errors.New("expected a single JSON payload")
	}
	return nil
}

func writeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errWorkerOffline), errors.Is(err, errWorkerUpgrading):
		writeJSONError(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, model.ErrNotFound):
		writeJSONError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, model.ErrAlreadyExists), errors.Is(err, model.ErrConflict):
		writeJSONError(w, http.StatusConflict, err.Error())
	case errors.Is(err, model.ErrInvalidInput), errors.Is(err, model.ErrCycleDetected):
		writeJSONError(w, http.StatusBadRequest, err.Error())
	default:
		writeJSONError(w, http.StatusInternalServerError, err.Error())
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	// Stamp JSON responses at the source. A reverse proxy may supply its own Date.
	w.Header().Set("Tarmac-Time", strconv.FormatInt(time.Now().UnixMilli(), 10))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
