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
       tarmac edit --batch (--notify-self | --notify name:target) [--notify-on POLICY] BATCH_ID`
	fs := flag.NewFlagSet("edit", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage:", usage)
		fmt.Fprintln(stderr, "Edit a failed job or a job awaiting dispatch. Only specified fields change. Use --node '' or --require '' to clear a constraint.")
		fmt.Fprintln(stderr, "Environment edits apply in order. Run tarmac retry JOB_ID to restart a failed job after editing.")
		fmt.Fprintln(stderr, "Batch edits affect future notifications only. The existing policy (including none) is kept unless --notify-on is supplied.")
		fs.PrintDefaults()
	}
	var address string
	var text bool
	fs.StringVar(&address, "address", "", "Controller URL")
	fs.StringVar(&address, "a", "", "Shorthand for --address")
	fs.BoolVar(&text, "text", false, "Human-readable summary (default: JSON)")
	fs.BoolVar(&text, "t", false, "Shorthand for --text")
	batch := fs.Bool("batch", false, "Change the notification recipient for an existing batch")
	callback := addCallbackFlags(fs)
	placement := addPlacementFlags(fs, "")
	retries := addRetryFlags(fs)
	type change struct {
		key, value string
		unset      bool
	}
	var env []change
	fs.Func("env", "Set KEY=VALUE (repeatable)", func(s string) error {
		key, value, ok := strings.Cut(s, "=")
		if !ok {
			key = ""
		}
		env = append(env, change{key: key, value: value})
		return nil
	})
	fs.Func("unset-env", "Remove KEY (repeatable)", func(key string) error {
		env = append(env, change{key: key, unset: true})
		return nil
	})
	if err := fs.Parse(args); err != nil {
		return err
	}
	id := fs.Arg(0)
	if strings.TrimSpace(id) == "" || fs.NArg() > 1 && (fs.Arg(1) != "--" || strings.TrimSpace(fs.Arg(2)) == "") {
		return fmt.Errorf("usage: %s", usage)
	}
	if *retries < 0 {
		return errors.New("retries must be non-negative")
	}
	if placement.gpus < 0 || placement.minVRAM < 0 || placement.minDisk < 0 {
		return errors.New("resource requirements must be non-negative")
	}
	// flag.Func includes the argument in a parse error. Validate here so even
	// malformed input cannot print a secret to stderr.
	for _, e := range env {
		if e.key == "" || strings.TrimSpace(e.key) != e.key || strings.ContainsAny(e.key, "=\x00") || strings.ContainsRune(e.value, 0) {
			return errors.New("expected --env KEY=VALUE or --unset-env KEY")
		}
	}
	payload := map[string]any{}
	var notificationEdit, policySet bool
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "notify", "notify-self":
			notificationEdit = true
		case "notify-on":
			policySet = true
		case "retries", "r":
			payload["max_retries"] = *retries
		case "node":
			payload["node"] = placement.node
		case "require":
			payload["require_tags"] = append([]string{}, placement.tags...)
		case "gpus", "g":
			payload["gpus"] = placement.gpus
		case "min-vram":
			payload["min_vram_mb"] = placement.minVRAM
		case "min-disk":
			payload["min_disk_gb"] = placement.minDisk
		}
	})
	if fs.NArg() > 1 {
		payload["command"] = fs.Args()[2:]
	}
	if *batch {
		if len(payload) != 0 || len(env) != 0 {
			return errors.New("job changes cannot be combined with --batch")
		}
		return newAPIClient(address).editBatchNotifier(id, callback, policySet, text, stdout)
	}
	if notificationEdit || policySet {
		return errors.New("notification flags require --batch and a batch ID")
	}
	if len(payload) == 0 && len(env) == 0 {
		return errors.New("specify at least one job change")
	}

	client := newAPIClient(address)
	current, err := client.editJobRequest(http.MethodGet, id, nil)
	if err != nil {
		return err
	}
	payload["expected_status"] = current.Status
	payload["expected_revision"] = current.ConfigRevision
	payload["expected_attempt"] = current.Attempt
	if len(env) > 0 {
		if current.Env == nil {
			current.Env = make(map[string]string)
		}
		for _, e := range env {
			if e.unset {
				delete(current.Env, e.key)
			} else {
				current.Env[e.key] = e.value
			}
		}
		payload["env"] = current.Env
	}

	updated, err := client.editJobRequest(http.MethodPatch, id, payload)
	if err != nil {
		return err
	}
	if text {
		_, err := fmt.Fprintf(stdout, "Job %s revision %d (%s, attempt %d)\n", id, updated.ConfigRevision, updated.Status, updated.Attempt)
		return err
	}
	return json.NewEncoder(stdout).Encode(map[string]any{
		"id": id, "config_revision": updated.ConfigRevision, "attempt": updated.Attempt, "status": updated.Status,
	})
}

func (c *apiClient) editBatchNotifier(id string, flags *callbackFlags, policySet, text bool, stdout io.Writer) error {
	ref, err := flags.destination()
	if err != nil {
		return err
	}
	if ref == "" {
		return errors.New("specify --notify-self or --notify name:target for the batch")
	}
	payload := map[string]string{"notifier_ref": ref}
	if policySet {
		payload["notify_on"] = strings.TrimSpace(flags.policy)
	}
	var updated model.Batch
	_, raw, err := c.doJSON(context.Background(), http.MethodPatch, "/api/batches/"+url.PathEscape(id), payload, &updated)
	if err != nil {
		return err
	}
	if text {
		_, err = fmt.Fprintf(stdout, "Batch %s: %s (notify_on=%s)\n", updated.ID, updated.NotifierRef, updated.NotifyOn)
	} else {
		_, err = stdout.Write(raw)
	}
	return err
}

// A response may contain private command arguments or environment values.
// Only the controller's error message is suitable for display on failure.
func (c *apiClient) editJobRequest(method, id string, body any) (*model.Job, error) {
	var job model.Job
	code, raw, err := c.doJSON(context.Background(), method, "/api/jobs/"+url.PathEscape(id), body, &job)
	if code >= 400 {
		var failure struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &failure) != nil || failure.Error == "" {
			failure.Error = http.StatusText(code)
		}
		return nil, fmt.Errorf("HTTP %d: %s", code, failure.Error)
	}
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
		fmt.Fprintln(stderr, "Newest first. JSON includes commands and environment values. Use -t to omit them.")
		fs.PrintDefaults()
	}
	var address string
	var text bool
	fs.StringVar(&address, "address", "", "Controller URL")
	fs.StringVar(&address, "a", "", "Shorthand for --address")
	fs.BoolVar(&text, "text", false, "Show revision numbers, creation times and attempts only")
	fs.BoolVar(&text, "t", false, "Shorthand for --text")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" {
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
	if !text {
		_, err = stdout.Write(raw)
		return err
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
