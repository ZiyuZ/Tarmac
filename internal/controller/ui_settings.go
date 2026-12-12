package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func defaultUISettings() model.UISettings {
	return model.UISettings{
		Theme:          "light",
		LightPalette:   "paper",
		DarkPalette:    "slate",
		Lang:           "auto",
		MetricsView:    "chart",
		Layout:         "auto",
		MetricDecimals: 4,
		EMAAlpha:       0.6,
		Sort:           model.MetricSort{Ascending: true},
		Projects:       make(map[string]*model.MetricFocus),
		Filters:        []model.SavedFilter{},
	}
}

// Overlay partial writes on the latest snapshot. The JSON decoder merges
// maps by key, so each supplied project replaces just that project's focus.
// A null project removes its entry. Filters replace the whole list.
func mergeUISettings(current model.UISettings, raw json.RawMessage) (model.UISettings, error) {
	next := current
	next.Projects = maps.Clone(current.Projects)
	// Don't let Decode overwrite filters held by readers, or reuse old fields.
	next.Filters = nil
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&next); err != nil {
		return current, err
	}
	if next.Filters == nil {
		next.Filters = current.Filters
	}
	for key, focus := range next.Projects {
		if focus == nil {
			delete(next.Projects, key)
		}
	}
	if err := validateUISettings(next); err != nil {
		return current, err
	}
	return next, nil
}

func validateUISettings(ui model.UISettings) error {
	switch {
	case ui.Theme != "dark" && ui.Theme != "light":
		return errors.New("ui.theme must be light or dark")
	case ui.LightPalette != "paper" && ui.LightPalette != "sage" && ui.LightPalette != "sand":
		return errors.New("ui.lightPalette must be paper, sage or sand")
	case ui.DarkPalette != "slate" && ui.DarkPalette != "tokyo-night" && ui.DarkPalette != "one-dark":
		return errors.New("ui.darkPalette must be slate, tokyo-night or one-dark")
	case ui.Lang != "auto" && ui.Lang != "en" && ui.Lang != "zh-CN":
		return errors.New("ui.lang must be auto, en or zh-CN")
	case ui.MetricsView != "chart" && ui.MetricsView != "table":
		return errors.New("ui.metricsView must be chart or table")
	case ui.Layout != "auto" && ui.Layout != "overlay" && ui.Layout != "split":
		return errors.New("ui.layout must be auto, overlay or split")
	case ui.MetricDecimals < 1 || ui.MetricDecimals > 6:
		return errors.New("ui.metricDecimals must be between 1 and 6")
	case ui.EMAAlpha < 0.1 || ui.EMAAlpha > 0.95:
		return errors.New("ui.emaAlpha must be between 0.1 and 0.95")
	case ui.Projects == nil:
		return errors.New("ui.projects must be an object")
	}
	for name, focus := range ui.Projects {
		if strings.TrimSpace(name) == "" || focus.Favorites == nil {
			return errors.New("each UI project requires a name and a favorites list")
		}
		for _, id := range focus.Favorites {
			if id == "" {
				return errors.New("favorite metric IDs cannot be empty")
			}
		}
		if p := focus.Primary; p != nil && (p.ID == "" || (p.Goal != "min" && p.Goal != "max")) {
			return errors.New("primary metric requires an id and a min or max goal")
		}
	}
	for _, f := range ui.Filters {
		if f.Tab != "active" && f.Tab != "archived" {
			return errors.New("saved filter tab must be active or archived")
		}
		switch f.Status {
		case "all", model.JobStatusQueued, model.JobStatusSyncing, model.JobStatusRunning, model.JobStatusCollecting:
		default:
			if !f.Status.IsTerminal() {
				return errors.New("saved filter requires a valid job status or all")
			}
		}
	}
	return nil
}
