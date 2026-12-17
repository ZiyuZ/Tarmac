package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func cmdPurge(args []string, stdout, stderr io.Writer) error {
	// Never treat redirected input as approval for an irreversible operation.
	var terminal io.Reader
	if newTermUI(os.Stdin, true).tty && newTermUI(stderr, true).tty {
		terminal = os.Stdin
	}
	return runPurge(args, terminal, stdout, stderr)
}

func runPurge(args []string, terminal io.Reader, stdout, stderr io.Writer) error {
	const usage = "tarmac purge [--dry-run | --yes] [flags] (<batch_id> [<batch_id> ...] | --archived)"
	fs := flag.NewFlagSet("purge", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage:", usage)
		fmt.Fprintln(stderr, "Permanently delete archived batches and their job files on the controller and workers.")
		fs.PrintDefaults()
	}
	var address string
	var text, all, dryRun, yes, force bool
	fs.StringVar(&address, "address", "", "Controller URL")
	fs.StringVar(&address, "a", "", "Shorthand for --address")
	fs.BoolVar(&text, "text", false, "Print a human-readable report")
	fs.BoolVar(&text, "t", false, "Shorthand for --text")
	fs.BoolVar(&all, "archived", false, "Select every currently archived batch")
	fs.BoolVar(&dryRun, "dry-run", false, "Preview targets and known file sizes without deleting anything")
	fs.BoolVar(&force, "force", false, "Accept incomplete history for one blocked archive. Unrecorded files may remain")
	fs.BoolVar(&yes, "yes", false, "Confirm permanent deletion without an interactive prompt")

	// Parse flags on either side of IDs. A trailing --dry-run must never be
	// mistaken for another batch to delete.
	var ids, positional []string
	if i := slices.Index(args, "--"); i >= 0 {
		args, positional = args[:i], args[i+1:]
	}
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return err
		}
		if fs.NArg() == 0 {
			break
		}
		ids = append(ids, fs.Arg(0))
		args = fs.Args()[1:]
	}
	ids = append(ids, positional...)
	if all && len(ids) != 0 || !all && len(ids) == 0 || dryRun && yes {
		return fmt.Errorf("usage: %s", usage)
	}
	if force && (all || len(ids) != 1) {
		return fmt.Errorf("--force requires exactly one archived batch ID")
	}
	if !dryRun && !yes && terminal == nil {
		return fmt.Errorf("permanent deletion requires a terminal or --yes. Preview with --dry-run")
	}

	client := newAPIClient(address)
	ctx := context.Background()
	if all {
		var batches []model.Batch
		if _, _, err := client.doJSON(ctx, http.MethodGet, "/api/batches?archived=1", nil, &batches); err != nil {
			return err
		}
		for _, b := range batches {
			ids = append(ids, b.ID)
		}
		if len(ids) == 0 {
			return writePurge(stdout, text, model.PurgeResponse{Batches: []model.PurgeResult{}})
		}
	}

	// Pin both the ID list and the exact archived generations, even for --yes.
	client.http.Timeout = 10 * time.Minute
	req := model.PurgeRequest{IDs: ids, DryRun: true}
	preview, err := requestPurge(ctx, client, req)
	if err != nil {
		return err
	}
	if dryRun {
		return writePurge(stdout, text, preview)
	}
	req.DryRun = false
	req.Tokens = make(map[string]string, len(ids))
	for _, row := range preview.Batches {
		if force && row.Status == "blocked" && row.ForceToken != "" {
			req.Force = true
			req.Tokens[row.ID] = row.ForceToken
		} else if row.Status == "preview" {
			if force {
				return fmt.Errorf("batch does not require forced deletion. Omit --force")
			}
			req.Tokens[row.ID] = row.Token
		}
	}
	if len(req.Tokens) == 0 {
		return writePurge(stdout, text, preview)
	}
	if !yes {
		printPurge(stderr, preview)
		if req.Force {
			fmt.Fprint(stderr, "Permanently delete this archive and its verified files? Unrecorded files may remain. Type yes to continue: ")
		} else {
			fmt.Fprint(stderr, "Permanently delete the eligible batches and their files? Offline workers will be retried. Type yes to continue: ")
		}
		answer, err := bufio.NewReader(terminal).ReadString('\n')
		if err != nil || strings.TrimSpace(answer) != "yes" {
			return fmt.Errorf("deletion cancelled")
		}
	}
	result, err := requestPurge(ctx, client, req)
	if err != nil {
		return err
	}
	return writePurge(stdout, text, result)
}

// Never approve a partial preview or report success for missing results.
func requestPurge(ctx context.Context, client *apiClient, req model.PurgeRequest) (model.PurgeResponse, error) {
	var response model.PurgeResponse
	want := make(map[string]bool, len(req.IDs))
	for _, id := range req.IDs {
		if strings.TrimSpace(id) == "" || want[id] {
			return response, fmt.Errorf("empty or duplicate batch ID %q", id)
		}
		want[id] = true
	}
	if _, _, err := client.doJSON(ctx, http.MethodPost, "/api/batches/purge", req, &response); err != nil {
		return response, err
	}
	for _, row := range response.Batches {
		valid := row.Status == "blocked"
		switch row.Status {
		case "preview":
			valid = req.DryRun && row.Token != ""
		case "deleted", "pending":
			valid = !req.DryRun
		}
		if !want[row.ID] || !valid {
			return response, fmt.Errorf("invalid purge response for batch %q", row.ID)
		}
		delete(want, row.ID)
	}
	if len(want) > 0 {
		return response, fmt.Errorf("missing purge results for %d batches", len(want))
	}
	return response, nil
}

func printPurge(w io.Writer, result model.PurgeResponse) {
	if len(result.Batches) == 0 {
		fmt.Fprintln(w, "No archived batches.")
		return
	}
	var total int64
	for _, row := range result.Batches {
		total += row.Bytes
		fmt.Fprintf(w, "%s  %q  %s", row.Status, row.ID, formatBytes(row.Bytes))
		if row.Error != "" {
			fmt.Fprintf(w, "  %q", row.Error)
		}
		if row.ForceToken != "" {
			fmt.Fprint(w, "  (eligible for --force, unrecorded files may remain)")
		}
		fmt.Fprintln(w)
	}
	fmt.Fprintf(w, "Known file size: %s\n", formatBytes(total))
}

func writePurge(w io.Writer, text bool, result model.PurgeResponse) error {
	if text {
		printPurge(w, result)
	} else if err := json.NewEncoder(w).Encode(result); err != nil {
		return err
	}
	for _, row := range result.Batches {
		if row.Status != "deleted" && row.Status != "preview" {
			return fmt.Errorf("some batches require attention. Check the per-batch status")
		}
	}
	return nil
}
