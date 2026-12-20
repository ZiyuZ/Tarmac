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
	"os"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"gopkg.in/yaml.v3"
)

type stringSliceFlag []string

func (s *stringSliceFlag) String() string { return strings.Join(*s, ",") }
func (s *stringSliceFlag) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			*s = append(*s, part)
		}
	}
	return nil
}

// Job receipts intentionally exclude the command, environment and run payload.
type jobReceipt struct {
	ID             string          `json:"id,omitempty"`
	BatchID        string          `json:"batch_id,omitempty"`
	Name           string          `json:"name,omitempty"`
	Status         model.JobStatus `json:"status"`
	Attempt        int             `json:"attempt,omitempty"`
	ConfigRevision int             `json:"config_revision,omitempty"`
}

func cmdRun(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	address := fs.String("address", "", "Controller URL")
	fs.StringVar(address, "a", "", "Shorthand for --address")
	batchID := fs.String("batch", "", "Batch ID")
	fs.StringVar(batchID, "b", "", "Shorthand for --batch")
	name := fs.String("name", "", "Job name")
	fs.StringVar(name, "n", "", "Shorthand for --name")
	flags := addJobFlags(fs, false)
	priority := fs.Int("priority", 0, "Scheduling priority (default 0; negative yields to normal batches, positive runs earlier)")
	retention := addRetentionFlags(fs)
	callback := addSubmissionCallbacks(fs, "tarmac run [flags] -- command ...", "tarmac run --notify-self -- uv run python train.py")
	onFailure := fs.String("on-failure", "", "Batch failure policy (continue|stop_batch, default from controller)")
	allowHostPaths := fs.Bool("allow-host-paths", false, "Allow user home or mount paths (/home, /Users, /mnt, ~/) in command arguments")
	textOut := fs.Bool("text", false, "Human-readable submission receipt (default: JSON)")
	fs.BoolVar(textOut, "t", false, "Shorthand for --text")

	if err := fs.Parse(args); err != nil {
		return err
	}
	prioritySet := flagWasSet(fs, "priority")
	cmdArgs := fs.Args()
	if len(cmdArgs) > 0 && cmdArgs[0] == "--" {
		cmdArgs = cmdArgs[1:]
	}
	if len(cmdArgs) == 0 {
		return fmt.Errorf("command is required (e.g. tarmac run -- ./run.sh)")
	}
	if err := checkCommandHostPaths(cmdArgs, *allowHostPaths); err != nil {
		return err
	}

	notifyRef, notifyOn, err := callback.resolve("", "")
	if err != nil {
		return err
	}
	opts, err := flags.options(fs)
	if err != nil {
		return err
	}
	ttl, err := retention.resolve(0)
	if err != nil {
		return err
	}
	opts.Command = cmdArgs
	opts.Env = flags.applyEnv(nil)
	payload := struct {
		model.JobOptions
		TTLSec      int64  `json:"ttl_sec,omitempty"`
		BatchID     string `json:"batch_id,omitempty"`
		Name        string `json:"name,omitempty"`
		Priority    *int   `json:"priority,omitempty"`
		ProjectDir  string `json:"project_dir"`
		OnFailure   string `json:"on_failure,omitempty"`
		NotifierRef string `json:"notifier_ref,omitempty"`
		NotifyOn    string `json:"notify_on,omitempty"`
	}{
		JobOptions: opts, TTLSec: ttl, BatchID: *batchID, Name: *name,
		OnFailure: *onFailure, NotifierRef: notifyRef, NotifyOn: notifyOn,
	}
	if prioritySet {
		p := *priority
		payload.Priority = &p
	}
	// project_dir initializes a new batch. Only work_dir overrides its
	// stored project directory when appending a job.
	if opts.WorkDir != nil {
		payload.ProjectDir = *opts.WorkDir
	} else {
		payload.ProjectDir, err = os.Getwd()
		if err != nil {
			return fmt.Errorf("get default project directory: %w", err)
		}
	}
	client := newAPIClient(*address)
	var job jobReceipt
	_, _, err = client.doJSON(context.Background(), http.MethodPost, "/api/jobs", payload, &job)
	if err != nil {
		return err
	}
	if *textOut {
		fmt.Fprintf(stdout, "Submitted job %s (name=%s, batch=%s, status=%s)\n", job.ID, job.Name, job.BatchID, job.Status)
		return nil
	}
	return json.NewEncoder(stdout).Encode(job)
}

type batchSubmitJobDoc struct {
	Name             string `json:"name" yaml:"name"`
	Priority         *int   `json:"priority,omitempty" yaml:"priority,omitempty"`
	model.JobOptions `yaml:",inline"`
}

type batchSubmitDoc struct {
	TTLSec            int64               `json:"ttl_sec,omitempty" yaml:"ttl_sec,omitempty"`
	BatchID           string              `json:"batch_id,omitempty" yaml:"batch_id,omitempty"`
	ProjectDir        string              `json:"project_dir,omitempty" yaml:"project_dir,omitempty"`
	Priority          *int                `json:"priority,omitempty" yaml:"priority,omitempty"`
	OnFailure         string              `json:"on_failure,omitempty" yaml:"on_failure,omitempty"`
	NotifyOn          string              `json:"notify_on,omitempty" yaml:"notify_on,omitempty"`
	NotifierRef       string              `json:"notifier_ref,omitempty" yaml:"notifier_ref,omitempty"`
	NotifyDebounceSec int                 `json:"notify_debounce_sec,omitempty" yaml:"notify_debounce_sec,omitempty"`
	Jobs              []batchSubmitJobDoc `json:"jobs" yaml:"jobs"`
}

func parseBatchSubmitDoc(data []byte) (batchSubmitDoc, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return batchSubmitDoc{}, fmt.Errorf("batch file is empty")
	}

	var doc batchSubmitDoc
	dec := yaml.NewDecoder(bytes.NewReader(trimmed))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil {
		return batchSubmitDoc{}, fmt.Errorf("parse batch file: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return batchSubmitDoc{}, fmt.Errorf("parse batch file: unexpected trailing document")
	}
	// Resolve relative paths in the CLI's working directory, never in the
	// controller service's working directory. Omitted paths stay omitted.
	dir, err := model.SourceDir(doc.ProjectDir)
	if err != nil {
		return batchSubmitDoc{}, fmt.Errorf("project_dir: %w", err)
	}
	doc.ProjectDir = dir
	for i, j := range doc.Jobs {
		if j.WorkDir != nil {
			dir, err := model.SourceDir(*j.WorkDir)
			if err != nil {
				return batchSubmitDoc{}, fmt.Errorf("jobs[%d].work_dir: %w", i, err)
			}
			doc.Jobs[i].WorkDir = &dir
		}
	}
	return doc, nil
}

func cmdSubmit(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("submit", flag.ContinueOnError)
	fs.SetOutput(stderr)
	retention := addRetentionFlags(fs)
	callback := addSubmissionCallbacks(fs, `tarmac submit [flags] <file|->
Relative paths resolve from the CLI working directory. If work_dir is omitted, jobs inherit
the file's project_dir, then the stored batch directory. Appending keeps the batch default.
Set work_dir: "" to skip project sync for a job.`, "tarmac submit --notify-self batch.yaml")
	address := fs.String("address", "", "Controller URL")
	fs.StringVar(address, "a", "", "Shorthand for --address")
	priority := fs.Int("priority", 0, "Batch scheduling priority (negative yields to normal batches, positive runs earlier)")
	allowHostPaths := fs.Bool("allow-host-paths", false, "Allow user home or mount paths (/home, /Users, /mnt, ~/) in job commands")
	textOut := fs.Bool("text", false, "Human-readable submission receipt (default: JSON)")
	fs.BoolVar(textOut, "t", false, "Shorthand for --text")
	if err := fs.Parse(args); err != nil {
		return err
	}
	prioritySet := flagWasSet(fs, "priority")
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: tarmac submit [--notify-self | --notify name:target] [--notify-on policy] [--text] <file|->")
	}
	target := fs.Arg(0)

	var data []byte
	var err error
	if target == "-" {
		data, err = io.ReadAll(os.Stdin)
	} else {
		data, err = os.ReadFile(target)
	}
	if err != nil {
		return err
	}

	doc, err := parseBatchSubmitDoc(data)
	if err != nil {
		return err
	}
	for i, j := range doc.Jobs {
		if err := checkCommandHostPaths(j.Command, *allowHostPaths); err != nil {
			label := j.Name
			if label == "" {
				label = fmt.Sprintf("jobs[%d]", i)
			}
			return fmt.Errorf("%s: %w", label, err)
		}
	}
	if prioritySet {
		p := *priority
		doc.Priority = &p
	}
	doc.TTLSec, err = retention.resolve(doc.TTLSec)
	if err != nil {
		return err
	}
	doc.NotifierRef, doc.NotifyOn, err = callback.resolve(doc.NotifierRef, doc.NotifyOn)
	if err != nil {
		return err
	}

	client := newAPIClient(*address)
	var resp struct {
		BatchID string       `json:"batch_id"`
		Jobs    []jobReceipt `json:"jobs"`
	}
	_, _, err = client.doJSON(context.Background(), http.MethodPost, "/api/batches/submit", doc, &resp)
	if err != nil {
		return err
	}
	if *textOut {
		fmt.Fprintf(stdout, "Submitted batch %s (%d jobs)\n", resp.BatchID, len(resp.Jobs))
		return nil
	}
	return json.NewEncoder(stdout).Encode(resp)
}

func cmdExport(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: tarmac export [flags] BATCH_ID")
		fmt.Fprintln(stderr, "Exports a batch for tarmac submit, including commands and environment values.")
		fs.PrintDefaults()
	}
	address := fs.String("address", "", "Controller URL")
	fs.StringVar(address, "a", "", "Shorthand for --address")
	format := fs.String("format", "yaml", "Output format (yaml|json)")
	fs.StringVar(format, "f", "yaml", "Shorthand for --format")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: tarmac export [--format yaml|json] <batch_id>")
	}
	batchID := fs.Arg(0)

	client := newAPIClient(*address)
	var resp struct {
		Batch model.Batch  `json:"batch"`
		Jobs  []*model.Job `json:"jobs"`
	}
	if _, _, err := client.doJSON(context.Background(), http.MethodGet, "/api/batches/"+url.PathEscape(batchID), nil, &resp); err != nil {
		return err
	}

	idToName := make(map[string]string, len(resp.Jobs))
	for _, j := range resp.Jobs {
		idToName[j.ID] = j.Name
	}

	doc := batchSubmitDoc{
		TTLSec:            resp.Batch.TTLSec,
		BatchID:           resp.Batch.ID,
		ProjectDir:        resp.Batch.ProjectDir,
		OnFailure:         string(resp.Batch.OnFailure),
		NotifyOn:          string(resp.Batch.NotifyOn),
		NotifierRef:       resp.Batch.NotifierRef,
		NotifyDebounceSec: resp.Batch.NotifyDebounceSec,
		Jobs:              make([]batchSubmitJobDoc, 0, len(resp.Jobs)),
	}
	if resp.Batch.Priority != 0 {
		p := resp.Batch.Priority
		doc.Priority = &p
	}
	for _, j := range resp.Jobs {
		var deps []string
		for _, depID := range j.DependsOn {
			if name, ok := idToName[depID]; ok {
				deps = append(deps, name)
			} else {
				deps = append(deps, depID)
			}
		}
		opts := model.JobOptions{
			Command: j.Command, Node: &j.NodeReq, RequireTags: j.RequireTags,
			GPUs: &j.GPUs, MaxRetries: &j.MaxRetries, Env: j.Env, DependsOn: deps,
		}
		if j.WorkDir != resp.Batch.ProjectDir {
			opts.WorkDir = &j.WorkDir
		}
		if j.InjectPython {
			opts.InjectPython = &j.InjectPython
		}
		if j.CleanWorkspace {
			opts.CleanWorkspace = &j.CleanWorkspace
		}
		if j.CollectGlob != "" {
			opts.CollectGlob = &j.CollectGlob
		}
		if j.MinVRAMMB != 0 {
			opts.MinVRAMMB = &j.MinVRAMMB
		}
		if j.MinDiskGB != 0 {
			opts.MinDiskGB = &j.MinDiskGB
		}
		var jobPriority *int
		if j.Priority != resp.Batch.Priority {
			p := j.Priority
			jobPriority = &p
		}
		doc.Jobs = append(doc.Jobs, batchSubmitJobDoc{Name: j.Name, Priority: jobPriority, JobOptions: opts})
	}

	switch strings.ToLower(*format) {
	case "json":
		b, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, string(b))
	case "yaml", "yml":
		b, err := yaml.Marshal(doc)
		if err != nil {
			return err
		}
		fmt.Fprint(stdout, string(b))
	default:
		return fmt.Errorf("unsupported format %q (expected yaml or json)", *format)
	}
	return nil
}
