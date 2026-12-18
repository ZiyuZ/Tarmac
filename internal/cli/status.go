package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func cmdStatus(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	address := fs.String("address", "", "Controller URL")
	fs.StringVar(address, "a", "", "Shorthand for --address")
	textOut := fs.Bool("text", false, "Human-readable text output (default: JSON)")
	fs.BoolVar(textOut, "t", false, "Shorthand for --text")
	all := fs.Bool("all", false, "List every job in unarchived batches")
	var batch string
	fs.Func("batch", "List jobs in one batch, including archived batches", func(value string) error {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("batch ID is required")
		}
		batch = value
		return nil
	})
	const usage = "tarmac status [-t] [--all | --batch ID | JOB_ID]"
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage:", usage)
		fmt.Fprintln(stderr, "Default output includes nodes, unarchived batch counts and syncing, running or collecting jobs.")
		fs.PrintDefaults()
	}
	if pos, err := parseFlagsInterleaved(fs, args); err != nil {
		return err
	} else if len(pos) > 1 || (len(pos) == 1 && (batch != "" || *all || pos[0] == "")) || (*all && batch != "") {
		return fmt.Errorf("usage: %s", usage)
	} else {
		path := "/api/status"
		switch {
		case *all:
			path += "?all=1"
		case batch != "":
			path += "?batch_id=" + url.QueryEscape(batch)
		case len(pos) == 1:
			path += "?job_id=" + url.QueryEscape(pos[0])
		}
		var snapshot model.StatusSnapshot
		if _, _, err := newAPIClient(*address).doJSON(context.Background(), http.MethodGet, path, nil, &snapshot); err != nil {
			return err
		}
		if !*textOut {
			return json.NewEncoder(stdout).Encode(snapshot)
		}
		return printStatus(stdout, snapshot)
	}
}

func printStatus(stdout io.Writer, s model.StatusSnapshot) error {
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	if s.Nodes != nil {
		fmt.Fprintln(tw, "NODES:")
		fmt.Fprintln(tw, "ID\tSTATUS\tGPUS")
		for _, n := range s.Nodes {
			state := string(n.Status)
			if !n.Enabled {
				state += " (disabled)"
			} else if n.Paused {
				state += " (paused)"
			}
			fmt.Fprintf(tw, "%s\t%s\t%d\n", n.ID, state, n.GPUs)
		}
		fmt.Fprintln(tw)
	}
	if len(s.Batches) > 0 {
		fmt.Fprintln(tw, "BATCHES:")
		for _, b := range s.Batches {
			name := b.ID
			if b.Priority != 0 {
				name += fmt.Sprintf(" (priority %d)", b.Priority)
			}
			if b.TTLSec > 0 {
				name += " (temporary)"
			}
			if b.Archived {
				name += " (archived)"
			} else if b.Paused {
				name += " (paused)"
			}
			var counts []string
			for _, state := range slices.Sorted(maps.Keys(b.Counts)) {
				counts = append(counts, fmt.Sprintf("%d %s", b.Counts[state], state))
			}
			fmt.Fprintf(tw, "%s\t%s\n", name, strings.Join(counts, ", "))
		}
	}
	if len(s.Jobs) > 0 {
		if len(s.Batches) > 0 {
			fmt.Fprintln(tw)
		}
		fmt.Fprintln(tw, "JOBS:")
		fmt.Fprintln(tw, "ID\tBATCH\tNAME\tSTATUS\tNODE\tATTEMPT\tSTAGE")
		for _, j := range s.Jobs {
			progress := stageText(j.StageProgress, j.Percent, j.StageETASeconds)
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%d\t%s\n", j.ID, j.BatchID, j.Name, j.Status, j.AssignedNode, j.Attempt, progress)
		}
	}
	return tw.Flush()
}

func stageText(s model.StageProgress, percent *float64, eta int64) string {
	if s.Stage == "" || s.Current == nil {
		return ""
	}
	text := s.Stage
	if s.Total != nil && percent != nil {
		value := math.Round(*percent*10) / 10
		if *s.Current < *s.Total {
			value = min(value, 99.9)
		}
		text += fmt.Sprintf("  %g%% (%d/%d)", value, *s.Current, *s.Total)
	} else {
		text += fmt.Sprintf("  %d", *s.Current)
	}
	if eta > 0 {
		text += fmt.Sprintf("  ETA %ds", eta)
	}
	return text
}
