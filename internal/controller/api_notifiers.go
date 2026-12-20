package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

// --- Notifiers handlers ---

func (c *Controller) handleListNotifiers(w http.ResponseWriter, r *http.Request) {
	list, err := c.store.ListNotifiers(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	if list == nil {
		list = []*model.Notifier{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (c *Controller) handleUpsertNotifier(w http.ResponseWriter, r *http.Request) {
	var n model.Notifier
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&n); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := c.store.UpsertNotifier(r.Context(), &n); err != nil {
		writeErr(w, err)
		return
	}
	// Keep command templates and webhook credentials out of the event stream.
	c.events.Publish("notifiers_changed", nil)
	writeJSON(w, http.StatusOK, n)
}

func (c *Controller) handleDeleteNotifier(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := c.store.DeleteNotifier(r.Context(), name); err != nil {
		writeErr(w, err)
		return
	}
	c.events.Publish("notifiers_changed", nil)
	writeJSON(w, http.StatusOK, map[string]string{"deleted": name})
}

func (c *Controller) handleTestNotifier(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	err := c.notify.SendTest(r.Context(), name)
	if errors.Is(err, model.ErrNotFound) {
		writeErr(w, err)
		return
	}
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (c *Controller) handleListNotifications(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := store.NotificationFilter{BatchID: q.Get("batch_id"), Limit: 100}
	if raw := q.Get("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 {
			writeJSONError(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
		filter.Limit = v
	}
	if raw := q.Get("before_id"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v <= 0 {
			writeJSONError(w, http.StatusBadRequest, "before_id must be a positive integer")
			return
		}
		filter.BeforeID = v
	}
	if raw := q.Get("archived"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "archived must be true or false")
			return
		}
		filter.Archived = &v
	}
	logs, err := c.store.ListNotificationLogs(r.Context(), filter)
	if err != nil {
		writeErr(w, err)
		return
	}
	if logs == nil {
		logs = []*model.NotificationLog{}
	}
	writeJSON(w, http.StatusOK, logs)
}

func (c *Controller) handleArchiveNotifications(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs      []int64 `json:"ids"`
		Archived *bool   `json:"archived"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Archived == nil {
		writeJSONError(w, http.StatusBadRequest, "provide ids and archived")
		return
	}
	count, err := c.store.SetNotificationsArchived(r.Context(), req.IDs, *req.Archived)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"count": count})
}
