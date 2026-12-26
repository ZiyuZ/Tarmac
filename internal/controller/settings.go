package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/ZiyuZ/Tarmac/internal/gpu"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/notify"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func defaultSettings() model.Settings {
	return model.Settings{
		UI:                       defaultUISettings(),
		ReportSignificantDigits:  6,
		UsageSampleIntervalSec:   30,
		UsageRetentionHours:      72,
		DefaultMaxRetries:        1,
		DefaultOnFailure:         string(model.OnFailureContinue),
		DefaultNotifyOn:          string(model.NotifySmart),
		NotifyOnWebCancel:        false,
		NotifyTTLMinutes:         notify.DefaultTTLMinutes,
		DefaultNotifyDebounceSec: 30,
		CancelGraceSeconds:       5,
		VRAMGuard:                model.VRAMGuard{Enabled: true, Percent: 90, Seconds: 30, PauseBatch: true},
		ExternalGPUBusyPercent:   gpu.DefaultExternalBusyPercent,
		ArtifactMaxMB:            100,
		RestrictWrites:           false,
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
	if raw, ok := kv["ui"]; ok {
		cfg.UI, _ = mergeUISettings(cfg.UI, json.RawMessage(raw))
	}
	if n, err := strconv.Atoi(kv["report_significant_digits"]); err == nil && model.ValidReportDigits(n) {
		cfg.ReportSignificantDigits = n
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
	if hours, err := strconv.Atoi(kv["auto_archive_hours"]); err == nil && validAutoArchiveHours(hours) {
		cfg.AutoArchiveHours = hours
	}
	if days, err := strconv.Atoi(kv["auto_purge_days"]); err == nil && validAutoPurgeDays(days) {
		cfg.AutoPurgeDays = days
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
	if v, err := strconv.Atoi(kv["notify_ttl_minutes"]); err == nil && v >= 1 && v <= 1440 {
		cfg.NotifyTTLMinutes = v
	}
	if v, err := strconv.ParseBool(kv["notify_on_web_cancel"]); err == nil {
		cfg.NotifyOnWebCancel = v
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
	if raw, ok := kv["vram_guard"]; ok {
		guard := cfg.VRAMGuard
		if json.Unmarshal([]byte(raw), &guard) == nil && guard.Validate() == nil {
			cfg.VRAMGuard = guard
		}
	}
	if percent, err := strconv.Atoi(kv["external_gpu_busy_percent"]); err == nil && percent >= 0 && percent <= 100 {
		cfg.ExternalGPUBusyPercent = percent
	}
	if raw, ok := kv["artifact_max_mb"]; ok {
		if v, err := strconv.Atoi(raw); err == nil && v >= 1 && v <= 2048 {
			cfg.ArtifactMaxMB = v
		}
	}
	if v, err := strconv.ParseBool(kv["restrict_writes"]); err == nil {
		cfg.RestrictWrites = v
	}
	return cfg
}

func validAutoArchiveHours(hours int) bool {
	return hours == 0 || hours == 24 || hours == 72 || hours == 168
}

func validAutoPurgeDays(days int) bool {
	return days == 0 || days == 7 || days == 30 || days == 90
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
		ReportSignificantDigits  *int    `json:"report_significant_digits"`
		UsageSampleIntervalSec   *int    `json:"usage_sample_interval_sec"`
		UsageRetentionHours      *int    `json:"usage_retention_hours"`
		AutoArchiveHours         *int    `json:"auto_archive_hours"`
		AutoPurgeDays            *int    `json:"auto_purge_days"`
		DefaultMaxRetries        *int    `json:"default_max_retries"`
		DefaultOnFailure         *string `json:"default_on_failure"`
		DefaultNotifyOn          *string `json:"default_notify_on"`
		NotifyTTLMinutes         *int    `json:"notify_ttl_minutes"`
		NotifyOnWebCancel        *bool   `json:"notify_on_web_cancel"`
		DefaultNotifyDebounceSec *int    `json:"default_notify_debounce_sec"`
		CancelGraceSeconds       *int    `json:"cancel_grace_seconds"`
		ExternalGPUBusyPercent   *int    `json:"external_gpu_busy_percent"`
		ArtifactMaxMB            *int    `json:"artifact_max_mb"`
		RestrictWrites           *bool   `json:"restrict_writes"`

		VRAMGuard json.RawMessage `json:"vram_guard"`
		UI        json.RawMessage `json:"ui"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Serialize partial updates through persistence and publication.
	c.settingsWriteMu.Lock()
	defer c.settingsWriteMu.Unlock()
	cur := c.getSettings()
	changes := make(map[string]string)
	if req.ReportSignificantDigits != nil {
		if !model.ValidReportDigits(*req.ReportSignificantDigits) {
			writeJSONError(w, http.StatusBadRequest, "report_significant_digits must be 0 or between 3 and 12")
			return
		}
		cur.ReportSignificantDigits = *req.ReportSignificantDigits
		changes["report_significant_digits"] = strconv.Itoa(cur.ReportSignificantDigits)
	}
	if req.UsageSampleIntervalSec != nil {
		if *req.UsageSampleIntervalSec < 5 || *req.UsageSampleIntervalSec > 300 {
			writeJSONError(w, http.StatusBadRequest, "usage_sample_interval_sec must be between 5 and 300")
			return
		}
		cur.UsageSampleIntervalSec = *req.UsageSampleIntervalSec
		changes["usage_sample_interval_sec"] = strconv.Itoa(cur.UsageSampleIntervalSec)
	}
	if req.UsageRetentionHours != nil {
		if *req.UsageRetentionHours < 1 || *req.UsageRetentionHours > 720 {
			writeJSONError(w, http.StatusBadRequest, "usage_retention_hours must be between 1 and 720")
			return
		}
		cur.UsageRetentionHours = *req.UsageRetentionHours
		changes["usage_retention_hours"] = strconv.Itoa(cur.UsageRetentionHours)
	}
	if req.AutoArchiveHours != nil {
		if !validAutoArchiveHours(*req.AutoArchiveHours) {
			writeJSONError(w, http.StatusBadRequest, "auto_archive_hours must be 0, 24, 72 or 168")
			return
		}
		cur.AutoArchiveHours = *req.AutoArchiveHours
		changes["auto_archive_hours"] = strconv.Itoa(cur.AutoArchiveHours)
	}
	if req.AutoPurgeDays != nil {
		if !validAutoPurgeDays(*req.AutoPurgeDays) {
			writeJSONError(w, http.StatusBadRequest, "auto_purge_days must be 0, 7, 30 or 90")
			return
		}
		cur.AutoPurgeDays = *req.AutoPurgeDays
		changes["auto_purge_days"] = strconv.Itoa(cur.AutoPurgeDays)
	}
	if req.DefaultMaxRetries != nil {
		if *req.DefaultMaxRetries < 0 || *req.DefaultMaxRetries > 10 {
			writeJSONError(w, http.StatusBadRequest, "default_max_retries must be between 0 and 10")
			return
		}
		cur.DefaultMaxRetries = *req.DefaultMaxRetries
		changes["default_max_retries"] = strconv.Itoa(cur.DefaultMaxRetries)
	}
	if req.DefaultOnFailure != nil {
		if !isValidOnFailure(*req.DefaultOnFailure) {
			writeJSONError(w, http.StatusBadRequest, "default_on_failure must be 'continue' or 'stop_batch'")
			return
		}
		cur.DefaultOnFailure = *req.DefaultOnFailure
		changes["default_on_failure"] = cur.DefaultOnFailure
	}
	if req.DefaultNotifyOn != nil {
		if !isValidNotifyOn(*req.DefaultNotifyOn) {
			writeJSONError(w, http.StatusBadRequest, "default_notify_on must be smart, batch_only, every_job, failure_only, or none")
			return
		}
		cur.DefaultNotifyOn = *req.DefaultNotifyOn
		changes["default_notify_on"] = cur.DefaultNotifyOn
	}
	if req.NotifyTTLMinutes != nil {
		if *req.NotifyTTLMinutes < 1 || *req.NotifyTTLMinutes > 1440 {
			writeJSONError(w, http.StatusBadRequest, "notify_ttl_minutes must be between 1 and 1440")
			return
		}
		cur.NotifyTTLMinutes = *req.NotifyTTLMinutes
		changes["notify_ttl_minutes"] = strconv.Itoa(cur.NotifyTTLMinutes)
	}
	if req.NotifyOnWebCancel != nil {
		cur.NotifyOnWebCancel = *req.NotifyOnWebCancel
		changes["notify_on_web_cancel"] = strconv.FormatBool(cur.NotifyOnWebCancel)
	}
	if req.DefaultNotifyDebounceSec != nil {
		if *req.DefaultNotifyDebounceSec < 0 || *req.DefaultNotifyDebounceSec > 600 {
			writeJSONError(w, http.StatusBadRequest, "default_notify_debounce_sec must be between 0 and 600")
			return
		}
		cur.DefaultNotifyDebounceSec = *req.DefaultNotifyDebounceSec
		changes["default_notify_debounce_sec"] = strconv.Itoa(cur.DefaultNotifyDebounceSec)
	}
	if req.CancelGraceSeconds != nil {
		if *req.CancelGraceSeconds < 1 || *req.CancelGraceSeconds > 120 {
			writeJSONError(w, http.StatusBadRequest, "cancel_grace_seconds must be between 1 and 120")
			return
		}
		cur.CancelGraceSeconds = *req.CancelGraceSeconds
		changes["cancel_grace_seconds"] = strconv.Itoa(cur.CancelGraceSeconds)
	}
	if req.ExternalGPUBusyPercent != nil {
		if *req.ExternalGPUBusyPercent < 0 || *req.ExternalGPUBusyPercent > 100 {
			writeJSONError(w, http.StatusBadRequest, "external_gpu_busy_percent must be between 0 and 100")
			return
		}
		cur.ExternalGPUBusyPercent = *req.ExternalGPUBusyPercent
		changes["external_gpu_busy_percent"] = strconv.Itoa(cur.ExternalGPUBusyPercent)
	}
	if req.VRAMGuard != nil {
		decoder := json.NewDecoder(bytes.NewReader(req.VRAMGuard))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&cur.VRAMGuard); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := cur.VRAMGuard.Validate(); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		encoded, _ := json.Marshal(cur.VRAMGuard)
		changes["vram_guard"] = string(encoded)
	}
	if req.RestrictWrites != nil {
		cur.RestrictWrites = *req.RestrictWrites
		changes["restrict_writes"] = strconv.FormatBool(cur.RestrictWrites)
	}
	if req.ArtifactMaxMB != nil {
		if *req.ArtifactMaxMB < 1 || *req.ArtifactMaxMB > 2048 {
			writeJSONError(w, http.StatusBadRequest, "artifact_max_mb must be between 1 and 2048")
			return
		}
		cur.ArtifactMaxMB = *req.ArtifactMaxMB
		changes["artifact_max_mb"] = strconv.Itoa(cur.ArtifactMaxMB)
	}

	if req.UI != nil {
		ui, err := mergeUISettings(cur.UI, req.UI)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		encoded, err := json.Marshal(ui)
		if err != nil {
			writeErr(w, err)
			return
		}
		cur.UI = ui
		changes["ui"] = string(encoded)
	}
	if err := c.store.SetSettings(r.Context(), changes); err != nil {
		writeErr(w, err)
		return
	}

	c.mu.Lock()
	previous := c.settings
	c.settings = cur
	c.notify.SetTTLMinutes(cur.NotifyTTLMinutes)
	c.mu.Unlock()

	if previous.AutoArchiveHours != cur.AutoArchiveHours {
		c.autoArchive(r.Context(), cur.AutoArchiveHours)
	}
	if cur.UsageRetentionHours < previous.UsageRetentionHours {
		c.pruneNodeUsage(r.Context(), cur.UsageRetentionHours)
	}
	if previous.ExternalGPUBusyPercent != cur.ExternalGPUBusyPercent {
		// Refresh subscribers immediately, including paused and offline nodes.
		if nodes, err := c.store.ListNodes(r.Context()); err == nil {
			for _, node := range nodes {
				if len(node.GPUSnapshot) > 0 {
					c.publishNode(node)
				}
			}
		}
	}
	c.events.Publish("settings_updated", cur)
	writeJSON(w, http.StatusOK, cur)
}
