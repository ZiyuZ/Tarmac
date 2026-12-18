package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func cmdEdit(args []string, stdout, stderr io.Writer) error {
	const usage = `tarmac edit [flags] JOB_ID [-- command ...]
       tarmac edit --batch [--priority N] [--notify-self | --notify name:target] [--notify-on POLICY] [--on-failure POLICY] [--project-dir DIR] [--notify-debounce SEC] [--ttl 0] BATCH_ID`
	fs := flag.NewFlagSet("edit", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage:", usage)
		fmt.Fprintln(stderr, "Edit a failed job or a job awaiting dispatch. Only specified fields change. Use --node '' or --require '' to clear a constraint.")
		fmt.Fprintln(stderr, "Use --after to replace dependencies or --after '' to clear them. Use --clean=false or --inject-python=false to disable.")
		fmt.Fprintln(stderr, "Environment edits apply in order. Run tarmac retry JOB_ID to restart a failed job after editing.")
		fmt.Fprintln(stderr, "Use --notify-on alone to change the batch policy. Omit it to keep the current policy when changing recipients.")
		fs.PrintDefaults()
	}
	var address string
	var text bool
	fs.StringVar(&address, "address", "", "Controller URL")
	fs.StringVar(&address, "a", "", "Shorthand for --address")
	fs.BoolVar(&text, "text", false, "Human-readable summary (default: JSON)")
	fs.BoolVar(&text, "t", false, "Shorthand for --text")
	batch := fs.Bool("batch", false, "Edit batch settings")
	priority := fs.Int("priority", 0, "Scheduling priority (negative yields to normal batches, positive runs earlier)")
	onFailure := fs.String("on-failure", "", "Batch failure policy (continue|stop_batch, requires --batch)")
	projectDir := fs.String("project-dir", "", "Batch project directory (requires --batch)")
	notifyDebounce := fs.Int("notify-debounce", 0, "Batch failure notification debounce seconds (requires --batch)")
	allowHostPaths := fs.Bool("allow-host-paths", false, "Allow user home or mount paths (/home, /Users, /mnt, ~/) in command arguments")
	var clearTTL bool
	fs.Func("ttl", "Use --batch --ttl 0 to return a temporary batch to global retention", func(raw string) error {
		if raw != "0" {
			return errors.New("only --ttl 0 can be used on an existing batch")
		}
		clearTTL = true
		return nil
	})
	callback := addCallbackFlags(fs)
	flags := addJobFlags(fs, true)
	if err := fs.Parse(args); err != nil {
		return err
	}
	id := fs.Arg(0)
	if strings.TrimSpace(id) == "" || fs.NArg() > 1 && (fs.Arg(1) != "--" || strings.TrimSpace(fs.Arg(2)) == "") {
		return fmt.Errorf("usage: %s", usage)
	}
	opts, err := flags.options(fs)
	if err != nil {
		return err
	}
	var notificationEdit, policySet, onFailureSet, projectDirSet, debounceSet, prioritySet bool
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "notify", "notify-self":
			notificationEdit = true
		case "notify-on":
			policySet = true
		case "on-failure":
			onFailureSet = true
		case "project-dir":
			projectDirSet = true
		case "notify-debounce":
			debounceSet = true
		case "priority":
			prioritySet = true
		}
	})
	if fs.NArg() > 1 {
		opts.Command = fs.Args()[2:]
		if err := checkCommandHostPaths(opts.Command, *allowHostPaths); err != nil {
			return err
		}
	}
	if *batch {
		if !opts.Empty() || len(flags.env) != 0 {
			return errors.New("job changes cannot be combined with --batch")
		}
		if !notificationEdit && !policySet && !clearTTL && !onFailureSet && !projectDirSet && !debounceSet && !prioritySet {
			return errors.New("specify at least one batch field (--priority, --notify-on, --notify-self, --notify, --on-failure, --project-dir, --notify-debounce or --ttl 0)")
		}
		extra := map[string]any{}
		if prioritySet {
			extra["priority"] = *priority
		}
		if onFailureSet {
			extra["on_failure"] = strings.TrimSpace(*onFailure)
		}
		if projectDirSet {
			extra["project_dir"] = strings.TrimSpace(*projectDir)
		}
		if debounceSet {
			extra["notify_debounce_sec"] = *notifyDebounce
		}
		return newAPIClient(address).editBatch(id, callback, notificationEdit, policySet, clearTTL, extra, text, stdout)
	}
	if clearTTL {
		return errors.New("--ttl requires --batch")
	}
	if onFailureSet || projectDirSet || debounceSet {
		return errors.New("--on-failure, --project-dir and --notify-debounce require --batch")
	}
	if notificationEdit || policySet {
		return errors.New("notification flags require --batch and a batch ID")
	}
	hasConfigEdit := !opts.Empty() || len(flags.env) != 0
	if !hasConfigEdit && !prioritySet {
		return errors.New("specify at least one job change")
	}

	client := newAPIClient(address)
	if !hasConfigEdit {
		var updated model.Job
		if _, _, err := client.doJSON(context.Background(), http.MethodPost, "/api/jobs/"+url.PathEscape(id)+"/priority", map[string]int{"priority": *priority}, &updated); err != nil {
			return err
		}
		if text {
			_, err := fmt.Fprintf(stdout, "Job %s priority %d (%s)\n", id, updated.Priority, updated.Status)
			return err
		}
		return json.NewEncoder(stdout).Encode(map[string]any{
			"id": id, "priority": updated.Priority, "status": updated.Status,
		})
	}
	current, err := client.editJobRequest(http.MethodGet, id, nil)
	if err != nil {
		return err
	}
	if prioritySet && (current.Status != model.JobStatusQueued || current.ExecutionID != "") {
		return errors.New("--priority can only be set on a job awaiting dispatch")
	}
	opts.Env = flags.applyEnv(current.Env)
	payload := struct {
		model.JobOptions
		ExpectedStatus   model.JobStatus `json:"expected_status"`
		ExpectedRevision int             `json:"expected_revision"`
		ExpectedAttempt  int             `json:"expected_attempt"`
	}{opts, current.Status, current.ConfigRevision, current.Attempt}
	updated, err := client.editJobRequest(http.MethodPatch, id, payload)
	if err != nil {
		return err
	}
	if prioritySet {
		if _, _, err := client.doJSON(context.Background(), http.MethodPost, "/api/jobs/"+url.PathEscape(id)+"/priority", map[string]int{"priority": *priority}, &updated); err != nil {
			return err
		}
	}
	if text {
		if prioritySet {
			_, err := fmt.Fprintf(stdout, "Job %s revision %d priority %d (%s, attempt %d)\n", id, updated.ConfigRevision, updated.Priority, updated.Status, updated.Attempt)
			return err
		}
		_, err := fmt.Fprintf(stdout, "Job %s revision %d (%s, attempt %d)\n", id, updated.ConfigRevision, updated.Status, updated.Attempt)
		return err
	}
	out := map[string]any{
		"id": id, "config_revision": updated.ConfigRevision, "attempt": updated.Attempt, "status": updated.Status,
	}
	if prioritySet {
		out["priority"] = updated.Priority
	}
	return json.NewEncoder(stdout).Encode(out)
}

func (c *apiClient) editBatch(id string, flags *callbackFlags, changeRef, policySet, clearTTL bool, extra map[string]any, text bool, stdout io.Writer) error {
	payload := map[string]any{}
	for k, v := range extra {
		payload[k] = v
	}
	if clearTTL {
		payload["ttl_sec"] = 0
	}
	if changeRef {
		ref, err := flags.destination()
		if err != nil {
			return err
		}
		if ref == "" {
			return errors.New("specify --notify-self or --notify name:target for the batch")
		}
		payload["notifier_ref"] = ref
	}
	if policySet {
		payload["notify_on"] = strings.TrimSpace(flags.policy)
	}
	var updated model.Batch
	_, raw, err := c.doJSON(context.Background(), http.MethodPatch, "/api/batches/"+url.PathEscape(id), payload, &updated)
	if err != nil {
		return err
	}
	if text {
		suffix := ""
		if _, ok := extra["priority"]; ok || updated.Priority != 0 {
			suffix += fmt.Sprintf(" (priority=%d)", updated.Priority)
		}
		if clearTTL {
			suffix += " (global retention)"
		}
		_, err = fmt.Fprintf(stdout, "Batch %s: %s (notify_on=%s)%s\n", updated.ID, updated.NotifierRef, updated.NotifyOn, suffix)
	} else {
		_, err = stdout.Write(raw)
	}
	return err
}

func (c *apiClient) editJobRequest(method, id string, body any) (*model.Job, error) {
	var job model.Job
	_, _, err := c.doJSON(context.Background(), method, "/api/jobs/"+url.PathEscape(id), body, &job)
	if err != nil {
		return nil, err
	}
	if job.ID != id {
		return nil, errors.New("controller returned a different job")
	}
	if job.ConfigRevision < 1 {
		return nil, errors.New("controller returned no valid config_revision. Update and restart the controller to migrate job configurations")
	}
	return &job, nil
}

func cmdHistory(args []string, stdout, stderr io.Writer) error {
	const usage = "tarmac history [flags] JOB_ID"
	fs := flag.NewFlagSet("history", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage:", usage)
		fmt.Fprintln(stderr, "Newest first. Use --full only when you need the configuration.")
		fs.PrintDefaults()
	}
	var address string
	var text bool
	fs.StringVar(&address, "address", "", "Controller URL")
	fs.StringVar(&address, "a", "", "Shorthand for --address")
	full := fs.Bool("full", false, "Include commands and environment values (JSON only)")
	fs.BoolVar(&text, "text", false, "Show revision numbers, creation times and attempts only")
	fs.BoolVar(&text, "t", false, "Shorthand for --text")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" || (text && *full) {
		return fmt.Errorf("usage: %s", usage)
	}
	var rows []struct {
		Revision  int   `json:"revision"`
		CreatedAt int64 `json:"created_at"`
		Attempts  []int `json:"attempts"`
	}
	_, raw, err := newAPIClient(address).doJSON(context.Background(), http.MethodGet, "/api/jobs/"+url.PathEscape(fs.Arg(0))+"/revisions", nil, &rows)
	if err != nil {
		return err
	}
	if *full {
		_, err = stdout.Write(raw)
		return err
	}
	if !text {
		return json.NewEncoder(stdout).Encode(rows)
	}
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "REVISION\tCREATED\tATTEMPTS")
	for _, row := range rows {
		var attempts []string
		for _, n := range row.Attempts {
			attempts = append(attempts, strconv.Itoa(n))
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\n", row.Revision, time.Unix(row.CreatedAt, 0).Format(time.DateTime), strings.Join(attempts, ", "))
	}
	return tw.Flush()
}
