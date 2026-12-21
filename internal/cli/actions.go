package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func cmdCancel(args []string, stdout, stderr io.Writer) error {
	const usage = `tarmac cancel <job_id>
       tarmac cancel --batch [--archive] <batch_id>`
	fs := flag.NewFlagSet("cancel", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage:", usage)
		fs.PrintDefaults()
	}
	address := fs.String("address", "", "Controller URL")
	fs.StringVar(address, "a", "", "Shorthand for --address")
	batch := fs.Bool("batch", false, "Cancel all remaining non-terminal jobs in a batch")
	archive := fs.Bool("archive", false, "Archive the batch once all jobs are cancelled (requires --batch)")
	textOut := fs.Bool("text", false, "Human-readable text output (default: JSON)")
	fs.BoolVar(textOut, "t", false, "Shorthand for --text")
	pos, err := parseFlagsInterleaved(fs, args)
	if err != nil {
		return err
	}
	if *archive && !*batch {
		return fmt.Errorf("--archive requires --batch")
	}
	if len(pos) != 1 || strings.TrimSpace(pos[0]) == "" {
		return fmt.Errorf("usage: %s", usage)
	}
	id := pos[0]
	client := newAPIClient(*address)
	if *batch {
		body := map[string]any{"archive": *archive}
		if ref, err := selfRef(); err == nil {
			body["acknowledged_by"] = ref
		}
		var resp model.CancelBatchResponse
		_, raw, err := client.doJSON(context.Background(), http.MethodPost, "/api/batches/"+url.PathEscape(id)+"/cancel", body, &resp)
		if err != nil {
			return err
		}
		if *textOut {
			suffix := ""
			if resp.Archived {
				suffix = " (archived)"
			}
			fmt.Fprintf(stdout, "Batch %s: cancelled %d, stopping %d%s\n", resp.BatchID, resp.Cancelled, resp.Cancelling, suffix)
			return nil
		}
		_, err = fmt.Fprintln(stdout, strings.TrimSpace(string(raw)))
		return err
	}
	var body any
	if ref, err := selfRef(); err == nil {
		body = map[string]string{"acknowledged_by": ref}
	}
	return postJobAction(client, id, "cancel", body, stdout)
}

func cmdRequeue(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("requeue", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: tarmac requeue <job_id>")
		fmt.Fprintln(stderr, "Stop an active job and return it to the queue so higher- or equal-priority queued jobs can run first.")
		fs.PrintDefaults()
	}
	address := fs.String("address", "", "Controller URL")
	fs.StringVar(address, "a", "", "Shorthand for --address")
	pos, err := parseFlagsInterleaved(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 || strings.TrimSpace(pos[0]) == "" {
		return fmt.Errorf("usage: tarmac requeue <job_id>")
	}
	return postJobAction(newAPIClient(*address), pos[0], "requeue", nil, stdout)
}

func cmdRestart(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("restart", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: tarmac restart <job_id>")
		fmt.Fprintln(stderr, "Stop an active job, re-sync the latest workspace files, and restart it immediately without re-queuing.")
		fs.PrintDefaults()
	}
	address := fs.String("address", "", "Controller URL")
	fs.StringVar(address, "a", "", "Shorthand for --address")
	pos, err := parseFlagsInterleaved(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 || strings.TrimSpace(pos[0]) == "" {
		return fmt.Errorf("usage: tarmac restart <job_id>")
	}
	return postJobAction(newAPIClient(*address), pos[0], "restart", nil, stdout)
}

func cmdRetry(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("retry", flag.ContinueOnError)
	fs.SetOutput(stderr)
	address := fs.String("address", "", "Controller URL")
	fs.StringVar(address, "a", "", "Shorthand for --address")
	pos, err := parseFlagsInterleaved(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: tarmac retry <job_id>")
	}
	return postJobAction(newAPIClient(*address), pos[0], "retry", nil, stdout)
}

func postJobAction(client *apiClient, id, action string, body any, stdout io.Writer) error {
	var receipt jobReceipt
	_, _, err := client.doJSON(context.Background(), http.MethodPost, fmt.Sprintf("/api/jobs/%s/%s", url.PathEscape(id), action), body, &receipt)
	if err != nil {
		return err
	}
	// An accepted asynchronous cancellation only carries job_id and status.
	if action == "cancel" && receipt.ID == "" && receipt.Status == "cancelling" {
		receipt.ID = id
	}
	if receipt.ID != id || receipt.Status == "" {
		return fmt.Errorf("unexpected %s receipt, check tarmac status %s", action, id)
	}
	return json.NewEncoder(stdout).Encode(receipt)
}

func cmdReorder(args []string, stdout, stderr io.Writer) error {
	const usage = `tarmac reorder [--within-batch] (--front|--back|--up|--down|--pos N) <job_id>
       tarmac reorder --batch (--front|--back) <batch_id>`
	fs := flag.NewFlagSet("reorder", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage:", usage)
		fs.PrintDefaults()
	}
	address := fs.String("address", "", "Controller URL")
	fs.StringVar(address, "a", "", "Shorthand for --address")
	batch := fs.Bool("batch", false, "Move all pending jobs in a batch together, preserving their order")
	within := fs.Bool("within-batch", false, "Move one job among its batch's pending jobs, keeping other batches in place")
	var actions []string
	move := func(name, help string) {
		fs.BoolFunc(name, help, func(s string) error {
			enabled, err := strconv.ParseBool(s)
			if enabled {
				actions = append(actions, name)
			}
			return err
		})
	}
	move("front", "Move to the front of the queue")
	move("back", "Move to the back of the queue")
	move("up", "Move a job one position earlier")
	move("down", "Move a job one position later")
	var pos int
	fs.Func("pos", "Move a job to a zero-based position `N`", func(s string) error {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			return fmt.Errorf("expected a non-negative integer")
		}
		pos = n
		actions = append(actions, "position")
		return nil
	})
	textOut := fs.Bool("text", false, "Human-readable text output (default: JSON)")
	fs.BoolVar(textOut, "t", false, "Shorthand for --text")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" {
		return fmt.Errorf("usage: %s", usage)
	}
	if len(actions) != 1 {
		return fmt.Errorf("specify exactly one of --front, --back, --up, --down, or --pos N")
	}
	if *batch && *within {
		return fmt.Errorf("--batch and --within-batch cannot be combined")
	}

	id := fs.Arg(0)
	action := actions[0]
	kind, path := "job", "/api/jobs/"
	payload := map[string]any{"action": action}
	if *batch {
		if action != "front" && action != "back" {
			return fmt.Errorf("--batch requires --front or --back")
		}
		kind, path = "batch", "/api/batches/"
	} else if *within {
		payload["scope"] = "batch"
	}
	if action == "position" {
		payload["position"] = pos
	}
	client := newAPIClient(*address)
	_, raw, err := client.doJSON(context.Background(), http.MethodPost, path+url.PathEscape(id)+"/reorder", payload, nil)
	if err != nil {
		return err
	}
	if *textOut {
		fmt.Fprintf(stdout, "Reordered %s %s (%s)\n", kind, id, action)
		return nil
	}
	fmt.Fprintln(stdout, string(raw))
	return nil
}

func cmdBatchAction(action string, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(action, flag.ContinueOnError)
	fs.SetOutput(stderr)
	address := fs.String("address", "", "Controller URL")
	fs.StringVar(address, "a", "", "Shorthand for --address")
	var completed, text bool
	switch action {
	case "archive":
		fs.BoolVar(&completed, "completed", false, "Archive every nonempty batch whose jobs have all ended")
	case "pause", "resume":
		fs.BoolVar(&text, "text", false, "Human-readable text output (default: JSON)")
		fs.BoolVar(&text, "t", false, "Shorthand for --text")
		fs.Usage = func() {
			fmt.Fprintf(stderr, "Usage: tarmac %s [flags] <batch_id>\n", action)
			fmt.Fprintln(stderr, "Only affects future dispatches. Jobs already sent to workers continue normally.")
			fs.PrintDefaults()
		}
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	client := newAPIClient(*address)
	if completed {
		if fs.NArg() != 0 {
			return fmt.Errorf("usage: tarmac archive --completed")
		}
		_, raw, err := client.doJSON(context.Background(), http.MethodPost, "/api/batches/archive-completed", map[string]bool{"all": true}, nil)
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, string(raw))
		return nil
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" {
		return fmt.Errorf("usage: tarmac %s <batch_id>", action)
	}
	id := fs.Arg(0)
	var batch model.Batch
	_, raw, err := client.doJSON(context.Background(), http.MethodPost, fmt.Sprintf("/api/batches/%s/%s", url.PathEscape(id), action), nil, &batch)
	if err != nil {
		return err
	}
	if text {
		state := "enabled"
		if batch.Paused {
			state = "paused"
		}
		fmt.Fprintf(stdout, "Batch %s: dispatch %s\n", batch.ID, state)
		return nil
	}
	fmt.Fprintln(stdout, string(raw))
	return nil
}
