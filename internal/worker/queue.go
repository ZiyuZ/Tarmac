package worker

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	execID := r.PathValue("exec_id")
	caller := callerOwner(r.Context())

	grace := s.cfg.CancelGracePeriod
	if params := r.URL.Query(); params.Has("grace_seconds") {
		seconds, err := strconv.Atoi(params.Get("grace_seconds"))
		if err != nil || seconds < 1 || seconds > 120 {
			writeJSONError(w, http.StatusBadRequest, "grace_seconds must be between 1 and 120")
			return
		}
		grace = time.Duration(seconds) * time.Second
	}

	s.mu.Lock()
	ex, ok := s.execs[execID]
	if !ok {
		s.mu.Unlock()
		writeJSONError(w, http.StatusNotFound, "execution not found")
		return
	}
	if !canAccess(caller, ex.owner) {
		s.mu.Unlock()
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}

	ex.mu.Lock()
	if ex.done || ex.vramTrip != nil {
		ex.mu.Unlock()
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"status": "already_completed"})
		return
	}
	if ex.queued {
		// Remove directly from worker queue and mark cancelled.
		for i, qex := range s.queue {
			if qex == ex {
				s.queue = append(s.queue[:i], s.queue[i+1:]...)
				break
			}
		}
		now := model.NowUnix()
		ex.queued = false
		ex.cancelled = true
		ex.done = true
		ex.finishedAt = now
		ex.exitInfo = &model.WorkerExitInfo{
			ExecutionID: ex.req.ExecutionID,
			ExitCode:    -1,
			Signal:      "CANCELLED",
			Cancelled:   true,
			FinishedAt:  now,
		}
		close(ex.doneCh)
		ex.mu.Unlock()
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"status": "cancelled", "execution_id": execID})
		return
	}
	ex.cancelled = true
	pgid := ex.pgid
	doneCh := ex.doneCh
	ex.mu.Unlock()
	s.mu.Unlock()

	terminateProcessTree(pgid)

	go func() {
		timer := time.NewTimer(grace)
		defer timer.Stop()
		select {
		case <-doneCh:
			return
		case <-timer.C:
			killProcessTree(pgid)
		}
	}()

	writeJSON(w, http.StatusAccepted, map[string]any{"status": "cancelling", "execution_id": execID})
}

func (s *Server) handleQueueReorder(w http.ResponseWriter, r *http.Request) {
	execID := r.PathValue("exec_id")
	caller := callerOwner(r.Context())

	var req model.WorkerReorderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid json: %v", err))
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	ex, ok := s.execs[execID]
	if !ok {
		writeJSONError(w, http.StatusNotFound, "execution not found")
		return
	}
	if !canAccess(caller, ex.owner) {
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}

	idx := -1
	for i, qex := range s.queue {
		if qex == ex {
			idx = i
			break
		}
	}
	if idx < 0 {
		writeJSONError(w, http.StatusConflict, "execution is not queued")
		return
	}

	target, err := req.Target(idx, len(s.queue))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	if target != idx {
		s.queue = append(s.queue[:idx], s.queue[idx+1:]...)
		s.queue = append(s.queue[:target], append([]*execution{ex}, s.queue[target:]...)...)
	}

	writeJSON(w, http.StatusOK, model.WorkerReorderResponse{
		ExecutionID:   execID,
		QueuePosition: target,
	})
}
