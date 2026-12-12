package model

import "encoding/json"

// UISettings contains the dashboard preferences shared by clients of a controller.
// Published settings snapshots, including their maps and slices, are immutable.
type UISettings struct {
	Theme                string                  `json:"theme"`
	Palette              Palette                 `json:"palette"`
	Lang                 string                  `json:"lang"`
	MetricsView          string                  `json:"metricsView"`
	MetricsTransposed    bool                    `json:"metricsTransposed"`
	ComparisonTransposed bool                    `json:"comparisonTransposed"`
	Layout               string                  `json:"layout"`
	MetricDecimals       int                     `json:"metricDecimals"`
	EMAEnabled           bool                    `json:"emaEnabled"`
	EMAAlpha             float64                 `json:"emaAlpha"`
	Sort                 MetricSort              `json:"sort"`
	Projects             map[string]*MetricFocus `json:"projects"`
	Filters              []SavedFilter           `json:"filters"`
}

type Palette string

// Decode into a fresh string so explicit null fails palette validation,
// while an omitted field leaves the saved choice intact.
func (p *Palette) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*p = Palette(value)
	return nil
}

// An empty key sorts on the run's coordinate (epoch, step or sample).
type MetricSort struct {
	Key       string `json:"key"`
	Ascending bool   `json:"ascending"`
}

// Metric IDs are opaque strings, including phase information.
type MetricFocus struct {
	Favorites []string       `json:"favorites"`
	Primary   *PrimaryMetric `json:"primary,omitempty"`
}

type PrimaryMetric struct {
	ID   string `json:"id"`
	Goal string `json:"goal"`
}

type SavedFilter struct {
	Tab    string    `json:"tab"`
	Search string    `json:"search"`
	Status JobStatus `json:"status"`
}
