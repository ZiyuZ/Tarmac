package controller

import (
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestNodeActivityOnlyExposesCurrentAttempts(t *testing.T) {
	active := &model.ExecutionActivity{SampledAt: 11, CPUAt: 10}
	status := &model.WorkerStatusResponse{
		WorkerTime: 12, GPUSampledAt: 10,
		Running: []model.WorkerExecSummary{
			{ExecutionID: "current", Activity: active},
			{ExecutionID: "legacy"},
		},
		Completed: []model.WorkerExecSummary{{ExecutionID: "old", Activity: active}},
	}
	c := Controller{nodeStatuses: map[string]*model.WorkerStatusResponse{"node": status}}
	n := model.Node{ID: "node", Status: model.NodeStatusOnline, LastSeenAt: 10012}
	c.decorateNode(&n)
	if len(n.ExecutionActivity) != 1 || n.ExecutionActivity["current"] != (model.ExecutionActivity{SampledAt: 10011, CPUAt: 10010}) || n.GPUSampledAt != 10010 || active.CPUAt != 10 {
		t.Fatalf("unexpected activity: %+v", n)
	}
	n.Status = model.NodeStatusOffline
	c.decorateNode(&n)
	if n.ExecutionActivity != nil || n.GPUSampledAt != 0 {
		t.Fatalf("stale worker telemetry: %+v", n)
	}
}
