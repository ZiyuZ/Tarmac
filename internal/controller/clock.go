package controller

import "github.com/ZiyuZ/Tarmac/internal/model"

// A worker heartbeat supplies a pair of observations of the same instant.
// Use this offset for the entire poll, including reports fetched during it.
// Never subtract timestamps from different machines to compute a duration.
type workerOffset int64

func (d workerOffset) at(ts int64) int64 {
	if ts == 0 {
		return 0
	}
	return ts + int64(d)
}

func (d workerOffset) activity(sample model.ExecutionActivity) model.ExecutionActivity {
	sample.SampledAt = d.at(sample.SampledAt)
	sample.LogAt = d.at(sample.LogAt)
	sample.CPUAt = d.at(sample.CPUAt)
	sample.ReportAt = d.at(sample.ReportAt)
	sample.BlockedSince = d.at(sample.BlockedSince)
	return sample
}
