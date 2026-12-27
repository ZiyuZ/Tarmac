package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/ZiyuZ/Tarmac/internal/gpu"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/notify"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func defaultSettings() model.Settings {
	return model.Settings{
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
		DiskGuard:                model.DiskGuard{Enabled: true, MinFreeGB: 10, PauseBatch: true},
		VRAMGuard:                model.VRAMGuard{Enabled: true, Percent: 90, Seconds: 30, PauseBatch: true},
		ExternalGPUBusyPercent:   gpu.DefaultExternalBusyPercent,
		ArtifactMaxMB:            100,
		RestrictWrites:           false,
	}
}

func validateSettings(s model.Settings) error {
	switch {
	case !model.ValidReportDigits(s.ReportSignificantDigits):
		return errors.New("report_significant_digits must be 0 or between 3 and 12")
	case s.UsageSampleIntervalSec < 5 || s.UsageSampleIntervalSec > 300:
		return errors.New("usage_sample_interval_sec must be between 5 and 300")
	case s.UsageRetentionHours < 1 || s.UsageRetentionHours > 720:
		return errors.New("usage_retention_hours must be between 1 and 720")
	case !validAutoArchiveHours(s.AutoArchiveHours):
		return errors.New("auto_archive_hours must be 0, 24, 72 or 168")
	case !validAutoPurgeDays(s.AutoPurgeDays):
		return errors.New("auto_purge_days must be 0, 7, 30 or 90")
	case s.DefaultMaxRetries < 0 || s.DefaultMaxRetries > 10:
		return errors.New("default_max_retries must be between 0 and 10")
	case !isValidOnFailure(s.DefaultOnFailure):
		return errors.New("default_on_failure must be 'continue' or 'stop_batch'")
	case !isValidNotifyOn(s.DefaultNotifyOn):
		return errors.New("default_notify_on must be smart, batch_only, every_job, failure_only, or none")
	case s.NotifyTTLMinutes < 1 || s.NotifyTTLMinutes > 1440:
		return errors.New("notify_ttl_minutes must be between 1 and 1440")
	case s.DefaultNotifyDebounceSec < 0 || s.DefaultNotifyDebounceSec > 600:
		return errors.New("default_notify_debounce_sec must be between 0 and 600")
	case s.CancelGraceSeconds < 1 || s.CancelGraceSeconds > 120:
		return errors.New("cancel_grace_seconds must be between 1 and 120")
	case s.ExternalGPUBusyPercent < 0 || s.ExternalGPUBusyPercent > 100:
		return errors.New("external_gpu_busy_percent must be between 0 and 100")
	case s.ArtifactMaxMB < 1 || s.ArtifactMaxMB > 2048:
		return errors.New("artifact_max_mb must be between 1 and 2048")
	}
	if err := s.DiskGuard.Validate(); err != nil {
		return err
	}
	return s.VRAMGuard.Validate()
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
	if raw, ok := kv["settings_json"]; ok {
		next := cfg
		if json.Unmarshal([]byte(raw), &next) == nil && validateSettings(next) == nil {
			return next
		}
	}
	// Fallback: load legacy individual KV entries written by v0.15.0.
	readInt := func(k string, dst *int) {
		if v, err := strconv.Atoi(kv[k]); err == nil {
			*dst = v
		}
	}
	readBool := func(k string, dst *bool) {
		if v, err := strconv.ParseBool(kv[k]); err == nil {
			*dst = v
		}
	}
	readInt("report_significant_digits", &cfg.ReportSignificantDigits)
	readInt("usage_sample_interval_sec", &cfg.UsageSampleIntervalSec)
	readInt("usage_retention_hours", &cfg.UsageRetentionHours)
	readInt("auto_archive_hours", &cfg.AutoArchiveHours)
	readInt("auto_purge_days", &cfg.AutoPurgeDays)
	readInt("default_max_retries", &cfg.DefaultMaxRetries)
	readInt("notify_ttl_minutes", &cfg.NotifyTTLMinutes)
	readInt("default_notify_debounce_sec", &cfg.DefaultNotifyDebounceSec)
	readInt("cancel_grace_seconds", &cfg.CancelGraceSeconds)
	readInt("external_gpu_busy_percent", &cfg.ExternalGPUBusyPercent)
	readInt("artifact_max_mb", &cfg.ArtifactMaxMB)
	readBool("notify_on_web_cancel", &cfg.NotifyOnWebCancel)
	readBool("restrict_writes", &cfg.RestrictWrites)
	if v := kv["default_on_failure"]; isValidOnFailure(v) {
		cfg.DefaultOnFailure = v
	}
	if v := kv["default_notify_on"]; isValidNotifyOn(v) {
		cfg.DefaultNotifyOn = v
	}
	if raw, ok := kv["vram_guard"]; ok {
		guard := cfg.VRAMGuard
		if json.Unmarshal([]byte(raw), &guard) == nil && guard.Validate() == nil {
			cfg.VRAMGuard = guard
		}
	}
	if validateSettings(cfg) != nil {
		return defaultSettings()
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
	c.settingsWriteMu.Lock()
	defer c.settingsWriteMu.Unlock()

	previous := c.getSettings()
	cur := previous
	if err := decodeRequest(r.Body, &cur); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateSettings(cur); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	encoded, err := json.Marshal(cur)
	if err != nil {
		writeErr(w, err)
		return
	}
	if err := c.store.SetSettings(r.Context(), map[string]string{"settings_json": string(encoded)}); err != nil {
		writeErr(w, err)
		return
	}

	c.mu.Lock()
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
