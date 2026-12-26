package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

func cmdResults(command string, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var address, objective, goal, baseline string
	var text, full bool
	fs.StringVar(&address, "address", "", "Controller URL")
	fs.StringVar(&address, "a", "", "Controller URL")
	fs.BoolVar(&text, "text", false, "Print a human-readable report")
	fs.BoolVar(&text, "t", false, "Print a human-readable report")
	target := "<job_id|batch_id>"
	if command == "diagnose" {
		target = "<job_id>"
	} else {
		fs.BoolVar(&full, "full", false, "Include reported configuration, all metric summaries and comparison details")
		fs.StringVar(&objective, "objective", "", "Select an observed row by phase/metric, e.g. val/loss")
		fs.StringVar(&goal, "goal", "", "min or max (required for an unfamiliar objective)")
	}
	if command == "compare" {
		target = "<batch_id> | <job_id> <job_id> [...]"
		fs.StringVar(&baseline, "baseline", "", "Reference job ID (default first row)")
	}
	fs.Usage = func() { fmt.Fprintf(stderr, "Usage: tarmac %s [flags] %s\n", command, target); fs.PrintDefaults() }
	pos, err := parseFlagsInterleaved(fs, args)
	if err != nil {
		return err
	}
	if len(pos) == 0 || (command != "compare" && len(pos) != 1) {
		return fmt.Errorf("usage: tarmac %s [flags] %s", command, target)
	}
	path := "/api/results/" + url.PathEscape(pos[0])
	q := url.Values{}
	if command != "diagnose" && !full {
		q.Set("compact", "1")
	}
	if objective != "" {
		q.Set("objective", objective)
	}
	if goal != "" {
		q.Set("goal", goal)
	}
	switch command {
	case "compare":
		path = "/api/compare"
		for _, id := range pos {
			q.Add("id", id)
		}
		if baseline != "" {
			q.Set("baseline", baseline)
		}
	case "diagnose":
		path = "/api/jobs/" + url.PathEscape(pos[0]) + "/diagnose"
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	_, raw, err := newAPIClient(address).doJSON(context.Background(), http.MethodGet, path, nil, nil)
	if err != nil {
		return err
	}
	if !text {
		_, err = stdout.Write(raw)
		return err
	}
	var data map[string]json.RawMessage
	if err = json.Unmarshal(raw, &data); err != nil {
		return err
	}
	if command == "diagnose" {
		for _, key := range []string{"job_id", "status", "attempt", "node", "node_status", "node_error", "gpu_probe_error", "heartbeat_age_sec", "progress", "report_age_sec", "progress_age_sec", "queue_reasons", "activity", "observations", "exit_code", "failure_kind", "failure_reason", "recent_errors", "log_error"} {
			printField(stdout, data, key)
		}
		return nil
	}
	var rows []map[string]json.RawMessage
	if encoded, ok := data["rows"]; ok {
		if err = json.Unmarshal(encoded, &rows); err != nil {
			return err
		}
	} else {
		rows = []map[string]json.RawMessage{data}
	}
	for _, k := range []string{"batch_id", "baseline", "counts", "objective_winner", "winners"} {
		printField(stdout, data, k)
	}
	for _, row := range rows {
		fmt.Fprintln(stdout)
		for _, key := range []string{"job_name", "job_id", "status", "node", "attempt", "duration_sec", "exit_code", "failure_kind", "failure_reason", "config", "phase_metrics", "best", "best_observation", "conclusion", "artifacts"} {
			printField(stdout, row, key)
		}
	}
	printField(stdout, data, "differences")
	return nil
}

func printField(w io.Writer, row map[string]json.RawMessage, key string) {
	raw, ok := row[key]
	if !ok {
		return
	}
	value := string(raw)
	if len(raw) > 0 && raw[0] == '"' {
		_ = json.Unmarshal(raw, &value)
	}
	fmt.Fprintf(w, "%s: %s\n", strings.ReplaceAll(key, "_", " "), value)
}
