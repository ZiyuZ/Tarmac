package worker

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestActivityGroup(t *testing.T) {
	sample := func(states string, ticks int) *groupSample {
		g := &groupSample{}
		for _, state := range states {
			g.addProcess(fmt.Sprintf("23 (my ) process) %c 1 7 4 0 1 2 3 4 5 6 %d 3 0 0", state, ticks), 7)
		}
		g.addProcess("23 (unrelated) T 1 8 4 0 1 2 3 4 5 6 100 3", 7)
		g.addProcess("23 (truncated) T", 7)
		return g
	}
	var ex execution
	ex.recordActivity(10, 0, sample("SRZ", 5))
	if ex.previousTicks != 16 || ex.activity.CPUAt != 0 || !ex.activity.ProcessSampled {
		t.Fatalf("bad baseline: %d, %+v", ex.previousTicks, ex.activity)
	}
	ex.recordActivity(12, 11, sample("TR", 6))
	if ex.activity.CPUAt != 12 || ex.activity.Stopped || ex.activity.LogAt != 11 {
		t.Fatalf("active child: %+v", ex.activity)
	}
	ex.recordActivity(14, 0, sample("TD", 6))
	ex.recordActivity(16, 0, sample("SD", 6))
	if ex.activity.BlockedSince != 14 || ex.activity.CPUAt != 12 || ex.activity.LogAt != 11 {
		t.Fatalf("blocked: %+v", ex.activity)
	}
	ex.recordActivity(18, 0, sample("TT", 6))
	snapshot := ex.summaryLocked().Activity
	ex.recordActivity(20, 0, &groupSample{})
	if !snapshot.Stopped || snapshot.BlockedSince != 0 || ex.activity.Stopped || ex.activity.ProcessSampled {
		t.Fatalf("snapshot=%+v current=%+v", snapshot, ex.activity)
	}
}

func TestActivityStatusStopResume(t *testing.T) {
	srv, base := startTestServer(t, "activity", 0)
	resp := doAuthReq(t, "POST", base+"/exec", "activity", model.WorkerExecRequest{
		StorageID:   srv.storageID(""),
		ExecutionID: "live", JobID: "job", OutputDir: filepath.Join(t.TempDir(), "output"),
		Command: []string{"echo ready; exec sleep 30"},
	})
	var run model.WorkerExecResponse
	err := json.NewDecoder(resp.Body).Decode(&run)
	resp.Body.Close()
	if err != nil || run.PID <= 0 || resp.StatusCode != http.StatusCreated {
		t.Fatalf("exec: %v %+v", err, run)
	}
	defer func() {
		_ = syscall.Kill(run.PID, syscall.SIGKILL)
		waitExecCompleted(t, base, "activity", "live")
	}()
	ex, ok := srv.getExec("live")
	if !ok {
		t.Fatal("missing execution")
	}
	resp = doAuthReq(t, "POST", base+"/report/live?token="+ex.reportToken, "", map[string]any{"stage": "wait", "current": 0})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("report status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	check := func(stopped bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for {
			srv.sampleActivity()
			resp := doAuthReq(t, "GET", base+"/status", "activity", nil)
			var st model.WorkerStatusResponse
			err := json.NewDecoder(resp.Body).Decode(&st)
			resp.Body.Close()
			if err != nil || len(st.Running) != 1 || st.WorkerTime == 0 || st.Running[0].Activity == nil {
				t.Fatalf("status: %v %+v", err, st)
			}
			a := st.Running[0].Activity
			if a.ProcessSampled && a.Stopped == stopped && a.ReportAt > 0 && a.LogAt > 0 {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("want stopped=%v, got %+v", stopped, a)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	check(false)
	if err := syscall.Kill(run.PID, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	check(true)
	if err := syscall.Kill(run.PID, syscall.SIGCONT); err != nil {
		t.Fatal(err)
	}
	check(false)
}
