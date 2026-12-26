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
	pos, err := parseFlagsInterleaved(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 || *textOut && *full {
		return fmt.Errorf("usage: tarmac show [--batch] [--text | --full] <id>")
	}
	id := pos[0]

	client := newAPIClient(*address)
	ctx := context.Background()
	if *batch {
		return showBatch(ctx, client, id, *textOut, *full, stdout)
	}

	endpoint := "/api/jobs/" + url.PathEscape(id)
	if !*full {
		endpoint += "?compact=1"
	}
	var job model.Job
	code, raw, err := client.doJSON(ctx, http.MethodGet, endpoint, nil, &job)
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
			return json.NewEncoder(stdout).Encode(map[string]any{"job": json.RawMessage(raw)})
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
