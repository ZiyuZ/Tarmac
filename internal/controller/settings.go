package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/ZiyuZ/Tarmac/internal/gpu"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func defaultSettings() model.Settings {
	return model.Settings{
		UsageSampleIntervalSec:   30,
		UsageRetentionHours:      72,
		DefaultMaxRetries:        1,
		DefaultOnFailure:         string(model.OnFailureContinue),
		DefaultNotifyOn:          string(model.NotifySmart),
		DefaultNotifyDebounceSec: 30,
		CancelGraceSeconds:       5,
		ExternalGPUBusyPercent:   gpu.DefaultExternalBusyPercent,
		ExternalGPUBusyMB:        gpu.DefaultExternalBusyThresholdMB,
		ArtifactMaxMB:            100,
	}
}

func loadSettings(st *store.Store) model.Settings {
	cfg := defaultSettings()
	if st == nil {
		return cfg
	}
	kv, err := st.GetSettings(context.Background())
	if err != nil {
		return cfg
	}
	if raw, ok := kv["usage_sample_interval_sec"]; ok {
		if v, err := strconv.Atoi(raw); err == nil && v >= 5 && v <= 300 {
			cfg.UsageSampleIntervalSec = v
		}
	}
	if raw, ok := kv["usage_retention_hours"]; ok {
		if v, err := strconv.Atoi(raw); err == nil && v >= 1 && v <= 720 {
			cfg.UsageRetentionHours = v
		}
	}
	if raw, ok := kv["default_max_retries"]; ok {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 && v <= 10 {
			cfg.DefaultMaxRetries = v
		}
	}
	if raw, ok := kv["default_on_failure"]; ok && isValidOnFailure(raw) {
		cfg.DefaultOnFailure = raw
	}
	if raw, ok := kv["default_notify_on"]; ok && isValidNotifyOn(raw) {
		cfg.DefaultNotifyOn = raw
	}
	if raw, ok := kv["default_notify_debounce_sec"]; ok {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 && v <= 600 {
			cfg.DefaultNotifyDebounceSec = v
		}
	}
	if raw, ok := kv["cancel_grace_seconds"]; ok {
		if v, err := strconv.Atoi(raw); err == nil && v >= 1 && v <= 120 {
			cfg.CancelGraceSeconds = v
		}
	}
	if raw, ok := kv["external_gpu_busy_mb"]; ok {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 && v <= 65536 {
			cfg.ExternalGPUBusyMB = v
			// Older controllers persisted 1024 MiB even when the user only
			// changed unrelated settings. Let that legacy default migrate to 50%.
			if v != gpu.DefaultExternalBusyThresholdMB {
				cfg.ExternalGPUBusyPercent = 0
			}
		}
	}
	if raw, ok := kv["external_gpu_busy_percent"]; ok {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 && v <= 100 {
			cfg.ExternalGPUBusyPercent = v
		}
	}
	if raw, ok := kv["artifact_max_mb"]; ok {
		if v, err := strconv.Atoi(raw); err == nil && v >= 1 && v <= 2048 {
			cfg.ArtifactMaxMB = v
		}
	}
	return cfg
}

func isValidOnFailure(v string) bool {
	return v == string(model.OnFailureContinue) || v == string(model.OnFailureStopBatch)
}

func isValidNotifyOn(v string) bool {
	switch model.NotifyPolicy(v) {
	case model.NotifySmart, model.NotifyBatchOnly, model.NotifyEveryJob, model.NotifyFailureOnly, model.NotifyNone:
		return true
	default:
		return false
	}
}

func (c *Controller) getSettings() model.Settings {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.settings
}

func (c *Controller) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, c.getSettings())
}

func (c *Controller) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UsageSampleIntervalSec   *int    `json:"usage_sample_interval_sec"`
		UsageRetentionHours      *int    `json:"usage_retention_hours"`
		DefaultMaxRetries        *int    `json:"default_max_retries"`
		DefaultOnFailure         *string `json:"default_on_failure"`
		DefaultNotifyOn          *string `json:"default_notify_on"`
		DefaultNotifyDebounceSec *int    `json:"default_notify_debounce_sec"`
		CancelGraceSeconds       *int    `json:"cancel_grace_seconds"`
		ExternalGPUBusyPercent   *int    `json:"external_gpu_busy_percent"`
		ExternalGPUBusyMB        *int    `json:"external_gpu_busy_mb"`
		ArtifactMaxMB            *int    `json:"artifact_max_mb"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Serialize partial updates through persistence and publication.
	c.settingsWriteMu.Lock()
	defer c.settingsWriteMu.Unlock()
	cur := c.getSettings()
	if req.UsageSampleIntervalSec != nil {
		if *req.UsageSampleIntervalSec < 5 || *req.UsageSampleIntervalSec > 300 {
			writeJSONError(w, http.StatusBadRequest, "usage_sample_interval_sec must be between 5 and 300")
			return
		}
		cur.UsageSampleIntervalSec = *req.UsageSampleIntervalSec
	}
	if req.UsageRetentionHours != nil {
		if *req.UsageRetentionHours < 1 || *req.UsageRetentionHours > 720 {
			writeJSONError(w, http.StatusBadRequest, "usage_retention_hours must be between 1 and 720")
			return
		}
		cur.UsageRetentionHours = *req.UsageRetentionHours
	}
	if req.DefaultMaxRetries != nil {
		if *req.DefaultMaxRetries < 0 || *req.DefaultMaxRetries > 10 {
			writeJSONError(w, http.StatusBadRequest, "default_max_retries must be between 0 and 10")
			return
		}
		cur.DefaultMaxRetries = *req.DefaultMaxRetries
	}
	if req.DefaultOnFailure != nil {
		if !isValidOnFailure(*req.DefaultOnFailure) {
			writeJSONError(w, http.StatusBadRequest, "default_on_failure must be 'continue' or 'stop_batch'")
			return
		}
		cur.DefaultOnFailure = *req.DefaultOnFailure
	}
	if req.DefaultNotifyOn != nil {
		if !isValidNotifyOn(*req.DefaultNotifyOn) {
			writeJSONError(w, http.StatusBadRequest, "default_notify_on must be smart, batch_only, every_job, failure_only, or none")
			return
		}
		cur.DefaultNotifyOn = *req.DefaultNotifyOn
	}
	if req.DefaultNotifyDebounceSec != nil {
		if *req.DefaultNotifyDebounceSec < 0 || *req.DefaultNotifyDebounceSec > 600 {
			writeJSONError(w, http.StatusBadRequest, "default_notify_debounce_sec must be between 0 and 600")
			return
		}
		cur.DefaultNotifyDebounceSec = *req.DefaultNotifyDebounceSec
	}
	if req.CancelGraceSeconds != nil {
		if *req.CancelGraceSeconds < 1 || *req.CancelGraceSeconds > 120 {
			writeJSONError(w, http.StatusBadRequest, "cancel_grace_seconds must be between 1 and 120")
			return
		}
		cur.CancelGraceSeconds = *req.CancelGraceSeconds
	}
	if req.ExternalGPUBusyMB != nil {
		if *req.ExternalGPUBusyMB < 0 || *req.ExternalGPUBusyMB > 65536 {
			writeJSONError(w, http.StatusBadRequest, "external_gpu_busy_mb must be between 0 and 65536")
			return
		}
		cur.ExternalGPUBusyMB = *req.ExternalGPUBusyMB
		cur.ExternalGPUBusyPercent = 0
	}
	if req.ExternalGPUBusyPercent != nil {
		if *req.ExternalGPUBusyPercent < 0 || *req.ExternalGPUBusyPercent > 100 {
			writeJSONError(w, http.StatusBadRequest, "external_gpu_busy_percent must be between 0 and 100")
			return
		}
		cur.ExternalGPUBusyPercent = *req.ExternalGPUBusyPercent
	}
	if req.ArtifactMaxMB != nil {
		if *req.ArtifactMaxMB < 1 || *req.ArtifactMaxMB > 2048 {
			writeJSONError(w, http.StatusBadRequest, "artifact_max_mb must be between 1 and 2048")
			return
		}
		cur.ArtifactMaxMB = *req.ArtifactMaxMB
	}

	if err := c.store.SetSettings(r.Context(), map[string]string{
		"usage_sample_interval_sec":   strconv.Itoa(cur.UsageSampleIntervalSec),
		"usage_retention_hours":       strconv.Itoa(cur.UsageRetentionHours),
		"default_max_retries":         strconv.Itoa(cur.DefaultMaxRetries),
		"default_on_failure":          cur.DefaultOnFailure,
		"default_notify_on":           cur.DefaultNotifyOn,
		"default_notify_debounce_sec": strconv.Itoa(cur.DefaultNotifyDebounceSec),
		"cancel_grace_seconds":        strconv.Itoa(cur.CancelGraceSeconds),
		"external_gpu_busy_percent":   strconv.Itoa(cur.ExternalGPUBusyPercent),
		"external_gpu_busy_mb":        strconv.Itoa(cur.ExternalGPUBusyMB),
		"artifact_max_mb":             strconv.Itoa(cur.ArtifactMaxMB),
	}); err != nil {
		writeErr(w, err)
		return
	}

	c.mu.Lock()
	previous := c.settings
	c.settings = cur
	c.mu.Unlock()

	if previous.ExternalGPUBusyPercent != cur.ExternalGPUBusyPercent || previous.ExternalGPUBusyMB != cur.ExternalGPUBusyMB {
		// Refresh subscribers immediately, including paused and offline nodes.
		if nodes, err := c.store.ListNodes(r.Context()); err == nil {
			for _, node := range nodes {
				if len(node.GPUSnapshot) > 0 {
					c.publishNode(node)
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, cur)
}
