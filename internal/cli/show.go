package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func cmdShow(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	fs.SetOutput(stderr)
	full := fs.Bool("full", false, "Include complete job records with commands and environment values (JSON only)")
	batch := fs.Bool("batch", false, "Look up a batch directly, including its notifier_ref and notify_on")
	address := fs.String("address", "", "Controller URL")
	fs.StringVar(address, "a", "", "Shorthand for --address")
	textOut := fs.Bool("text", false, "Human-readable text output (default: JSON)")
	fs.BoolVar(textOut, "t", false, "Shorthand for --text")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 || *textOut && *full {
		return fmt.Errorf("usage: tarmac show [--batch] [--text | --full] <id>")
	}
	id := fs.Arg(0)

	client := newAPIClient(*address)
	ctx := context.Background()
	if *batch {
		return showBatch(ctx, client, id, *textOut, *full, stdout)
	}

	var job model.Job
	code, _, err := client.doJSON(ctx, http.MethodGet, "/api/jobs/"+url.PathEscape(id), nil, &job)
	if err == nil {
		if !*textOut {
			if *full {
				var count struct {
					Count int `json:"count"`
				}
				if _, _, err := client.doJSON(ctx, http.MethodGet, "/api/jobs/"+url.PathEscape(id)+"/metrics?count=1", nil, &count); err != nil {
					return fmt.Errorf("load job metrics: %w", err)
				}
				return json.NewEncoder(stdout).Encode(map[string]any{"job": job, "metrics_count": count.Count})
			}
			return writeJobSummary(stdout, &job)
		}
		fmt.Fprintf(stdout, "Job: %s (%s)\nBatch: %s\nStatus: %s\nNode: %s GPUs: %v\nArtifacts: %d\n",
			job.ID, job.Name, job.BatchID, job.Status, job.AssignedNode, job.AssignedGPUs, len(job.Artifacts))
		if job.Priority != 0 {
			fmt.Fprintf(stdout, "Priority: %d\n", job.Priority)
		}
		if job.Progress != nil && job.Progress.Stage != "" {
			p := job.Progress
			fmt.Fprintln(stdout, "Stage:", stageText(p.StageProgress, p.Percent, p.StageETASeconds))
		}
		if job.GitCommit != "" {
			fmt.Fprintf(stdout, "Git: %s (dirty=%v)\n", job.GitCommit, job.GitDirty)
		}
		for _, reason := range job.QueueReasons {
			fmt.Fprintf(stdout, "Waiting: %s %s %s\n", reason.Node, reason.Code, reason.Detail)
		}
		if job.FailureReason != "" {
			fmt.Fprintf(stdout, "Failure: %s\n", job.FailureReason)
		}
		return nil
	}
	if code != http.StatusNotFound {
		return err
	}
	return showBatch(ctx, client, id, *textOut, *full, stdout)
}

func showBatch(ctx context.Context, client *apiClient, id string, textOut, full bool, stdout io.Writer) error {
	path := "/api/batches/" + url.PathEscape(id)
	if !full {
		path += "?compact=1"
	}
	_, raw, err := client.doJSON(ctx, http.MethodGet, path, nil, nil)
	if err != nil {
		return err
	}
	if textOut {
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, raw, "", "  "); err != nil {
			return err
		}
		raw = pretty.Bytes()
	}
	_, err = fmt.Fprintln(stdout, strings.TrimSpace(string(raw)))
	return err
}

func writeJobSummary(stdout io.Writer, j *model.Job) error {
	job := map[string]any{
		"id": j.ID, "name": j.Name, "batch_id": j.BatchID, "status": j.Status, "attempt": j.Attempt,
		"config_revision": j.ConfigRevision, "max_retries": j.MaxRetries, "work_dir": j.WorkDir, "node_req": j.NodeReq, "gpus": j.GPUs,
	}
	if j.Priority != 0 {
		job["priority"] = j.Priority
	}
	if j.OutputDir != "" {
		job["output_dir"] = j.OutputDir
	}
	if j.AssignedNode != "" {
		job["assigned_node"] = j.AssignedNode
	}
	if j.ExecutionID != "" {
		job["execution_id"] = j.ExecutionID
	}
	if j.ExitCode != nil {
		job["exit_code"] = j.ExitCode
	}
	if j.FailureKind != "" {
		job["failure_kind"] = j.FailureKind
	}
	if j.FailureReason != "" {
		job["failure_reason"] = j.FailureReason
	}
	if len(j.QueueReasons) > 0 {
		job["queue_reasons"] = j.QueueReasons
	}
	if len(j.DependsOn) > 0 {
		job["depends_on"] = j.DependsOn
	}
	if j.GitCommit != "" {
		job["git_commit"], job["git_dirty"] = j.GitCommit, j.GitDirty
	}
	if j.SyncSummary != nil {
		summary := *j.SyncSummary
		summary.Uploaded, summary.Deleted = nil, nil
		job["sync_summary"] = summary
	}
	if j.Progress != nil {
		job["progress"] = j.Progress
	}
	return json.NewEncoder(stdout).Encode(map[string]any{"job": job})
}
