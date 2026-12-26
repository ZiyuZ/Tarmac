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
	"strings"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func isTerminal(f any) bool {
	file, ok := f.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	return err == nil && (info.Mode()&os.ModeCharDevice) != 0
}

func cmdPurge(args []string, stdout, stderr io.Writer) error {
	var terminal io.Reader
	if isTerminal(os.Stdin) && isTerminal(stderr) {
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
		fmt.Fprintln(stderr, "Permanently delete finished or archived batches and their job files on the controller and workers.")
		fs.PrintDefaults()
	}
	var address string
	var text, all, dryRun, yes bool
	fs.StringVar(&address, "address", "", "Controller URL")
	fs.StringVar(&address, "a", "", "Shorthand for --address")
	fs.BoolVar(&text, "text", false, "Print a human-readable report")
	fs.BoolVar(&text, "t", false, "Shorthand for --text")
	fs.BoolVar(&all, "archived", false, "Select every currently archived batch")
	fs.BoolVar(&dryRun, "dry-run", false, "Preview targets and known file sizes without deleting anything")
	fs.BoolVar(&yes, "yes", false, "Confirm permanent deletion without an interactive prompt")

	ids, err := parseFlagsInterleaved(fs, args)
	if err != nil {
		return err
	}
	if all && len(ids) != 0 || !all && len(ids) == 0 || dryRun && yes {
		return fmt.Errorf("usage: %s", usage)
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

	client.http.Timeout = 10 * time.Minute
	if dryRun || !yes {
		var preview model.PurgeResponse
		if _, _, err := client.doJSON(ctx, http.MethodPost, "/api/batches/purge", model.PurgeRequest{IDs: ids, DryRun: true}, &preview); err != nil {
			return err
		}
		if dryRun {
			return writePurge(stdout, text, preview)
		}
		printPurge(stderr, preview)
		fmt.Fprint(stderr, "Permanently delete the eligible batches and their files? Type yes to continue: ")
		answer, err := bufio.NewReader(terminal).ReadString('\n')
		if err != nil || strings.TrimSpace(answer) != "yes" {
			return fmt.Errorf("deletion cancelled")
		}
	}

	var result model.PurgeResponse
	if _, _, err := client.doJSON(ctx, http.MethodPost, "/api/batches/purge", model.PurgeRequest{IDs: ids, DryRun: false}, &result); err != nil {
		return err
	}
	return writePurge(stdout, text, result)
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
