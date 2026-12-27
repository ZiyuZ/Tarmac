package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"

	"github.com/ZiyuZ/Tarmac/internal/logpage"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/safefs"
)

func cmdLogs(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("logs", flag.ContinueOnError)
	fs.SetOutput(stderr)
	address := fs.String("address", "", "Controller URL")
	fs.StringVar(address, "a", "", "Shorthand for --address")
	follow := fs.Bool("follow", false, "Follow log stream")
	fs.BoolVar(follow, "f", false, "Shorthand for --follow")
	attempt := 0
	fs.Func("attempt", "Read the log for one execution (1-based)", func(value string) error {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 {
			return fmt.Errorf("expected a positive execution number")
		}
		attempt = n
		return nil
	})
	listAttempts := fs.Bool("list-attempts", false, "Show completed executions and archived logs")
	var query logpage.Query
	fs.Int64Var(&query.Offset, "offset", 0, "Start at this byte offset in the original log")
	tail := fs.Int64("tail", 0, "Last N matching lines (0 skips existing output)")
	fs.StringVar(&query.Level, "level", "", "Match log level, e.g. ERROR or WARNING")
	fs.StringVar(&query.Logger, "logger", "", "Match structured logger name, e.g. train")
	pos, err := parseFlagsInterleaved(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: tarmac logs [--list-attempts|--attempt N|-f|--follow] [--offset N] [--tail N] [--level ERROR] [--logger train] <job_id>")
	}
	if query.Offset < 0 || *tail < 0 {
		return fmt.Errorf("--offset and --tail must be non-negative")
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "tail" {
			query.Tail = tail
		}
	})
	jobID := pos[0]
	client := newAPIClient(*address)
	ctx := context.Background()

	if *listAttempts {
		if *follow || attempt > 0 || query.Offset != 0 || query.Tail != nil || query.Level != "" || query.Logger != "" {
			return fmt.Errorf("--list-attempts cannot be combined with log options")
		}
		_, raw, err := client.doJSON(ctx, http.MethodGet, "/api/jobs/"+url.PathEscape(jobID)+"/attempts", nil, nil)
		if err == nil {
			_, err = fmt.Fprintln(stdout, string(raw))
		}
		return err
	}
	if *follow {
		if attempt > 0 {
			return fmt.Errorf("--attempt cannot be combined with --follow")
		}
		return client.streamLogsSSE(ctx, jobID, query, stdout)
	}

	for {
		var resp model.WorkerLogsResponse
		values := query.Values()
		if attempt > 0 {
			values.Set("attempt", strconv.Itoa(attempt))
		}
		path := "/api/jobs/" + url.PathEscape(jobID) + "/logs?" + values.Encode()
		if _, _, err := client.doJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
			return err
		}
		if resp.Data != "" {
			if _, err := io.WriteString(stdout, resp.Data); err != nil {
				return err
			}
		}
		if resp.EOF || resp.NextOffset <= query.Offset {
			return nil
		}
		query.Offset, query.Tail = resp.NextOffset, nil
	}
}

func cmdPull(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("pull", flag.ContinueOnError)
	fs.SetOutput(stderr)
	address := fs.String("address", "", "Controller URL")
	fs.StringVar(address, "a", "", "Shorthand for --address")
	dest := fs.String("output", ".", "Destination directory")
	fs.StringVar(dest, "o", ".", "Shorthand for --output")
	pos, err := parseFlagsInterleaved(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 1 || len(pos) > 2 {
		return fmt.Errorf("usage: tarmac pull [-o dest] <job_id> [subpath]")
	}
	filesURL := "/api/jobs/" + url.PathEscape(pos[0]) + "/files?path="
	client := newAPIClient(*address)
	download := func(path, name string) error {
		return client.download(filesURL+url.QueryEscape(path)+"&download=1", *dest, name, true)
	}
	if len(pos) == 2 && pos[1] != "" {
		subpath := pos[1]
		dstFile := filepath.Join(*dest, filepath.Base(subpath))
		if err := download(subpath, filepath.Base(subpath)); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Downloaded %s -> %s\n", subpath, dstFile)
		return nil
	}

	var list safefs.ListFunc = func(dir string) (*model.WorkerFilesListResponse, error) {
		var result model.WorkerFilesListResponse
		_, _, err := client.doJSON(context.Background(), http.MethodGet, filesURL+url.QueryEscape(dir), nil, &result)
		return &result, err
	}
	files, err := list("artifacts")
	if err != nil {
		files, err = list("")
		if err != nil {
			return err
		}
		list = nil
	}
	count := 0
	err = safefs.WalkArtifacts(files.Entries, list, func(rel string, entry model.WorkerFileEntry) error {
		if err := download(entry.Path, rel); err != nil {
			return err
		}
		count++
		return nil
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Downloaded %d file(s) to %s\n", count, *dest)
	return nil
}
