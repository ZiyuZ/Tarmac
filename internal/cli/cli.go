package cli

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"

	"github.com/ZiyuZ/Tarmac/internal/artifacts"
	"github.com/ZiyuZ/Tarmac/internal/controller"
	"github.com/ZiyuZ/Tarmac/internal/logpage"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/notify"
	"github.com/ZiyuZ/Tarmac/internal/store"
	"github.com/ZiyuZ/Tarmac/internal/syncer"
	"github.com/ZiyuZ/Tarmac/internal/transport"
	"github.com/ZiyuZ/Tarmac/internal/worker"
	"github.com/ZiyuZ/Tarmac/web"
	"gopkg.in/yaml.v3"
)

// Version is set at build time via -ldflags "-X github.com/ZiyuZ/Tarmac/internal/cli.Version=vX.Y.Z".
var Version = "dev"

func init() {
	if Version == "dev" {
		if info, ok := debug.ReadBuildInfo(); ok {
			Version = resolveBuildVersion(Version, info)
		}
	}
}

func resolveBuildVersion(current string, info *debug.BuildInfo) string {
	if current != "" && current != "dev" {
		return current
	}
	if info == nil {
		return "dev"
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	var rev string
	var dirty bool
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return "dev"
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	if dirty {
		return "dev-" + rev + "-dirty"
	}
	return "dev-" + rev
}

// Run executes the tarmac CLI with the given arguments and returns an exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	cleanupOldExecutable()
	var globalAddr string
	for len(args) > 0 {
		switch {
		case args[0] == "--address" || args[0] == "-address" || args[0] == "-a":
			if len(args) < 2 {
				fmt.Fprintln(stderr, "error: --address requires a value")
				return 1
			}
			globalAddr = args[1]
			args = args[2:]
		case strings.HasPrefix(args[0], "--address="):
			globalAddr = strings.TrimPrefix(args[0], "--address=")
			args = args[1:]
		case strings.HasPrefix(args[0], "-address="):
			globalAddr = strings.TrimPrefix(args[0], "-address=")
			args = args[1:]
		case strings.HasPrefix(args[0], "-a="):
			globalAddr = strings.TrimPrefix(args[0], "-a=")
			args = args[1:]
		default:
			goto parsedGlobal
		}
	}

parsedGlobal:
	if len(args) == 0 {
		printUsage(stderr)
		return 1
	}

	sub := args[0]
	rest := args[1:]
	if globalAddr != "" && sub != "server" && sub != "worker" && sub != "service" && sub != "__askpass" && sub != "update" && sub != "skill" && sub != "python" && sub != "-h" && sub != "--help" && sub != "help" && sub != "version" && sub != "--version" && sub != "-v" {
		if sub == "node" || sub == "resource" || sub == "notifier" {
			if len(rest) >= 1 && rest[0] != "-h" && rest[0] != "--help" && rest[0] != "help" {
				rest = append([]string{rest[0], "--address", globalAddr}, rest[1:]...)
			}
		} else {
			rest = append([]string{"--address", globalAddr}, rest...)
		}
	}

	var err error
	switch sub {
	case "server":
		err = cmdServer(rest, stdout, stderr)
	case "worker":
		err = cmdWorker(rest, stdout, stderr)
	case "__askpass":
		err = transport.RunAskpass(stdout)
	case "run":
		err = cmdRun(rest, stdout, stderr)
	case "submit":
		err = cmdSubmit(rest, stdout, stderr)
	case "export":
		err = cmdExport(rest, stdout, stderr)
	case "status":
		err = cmdStatus(rest, stdout, stderr)
	case "result", "compare", "diagnose":
		err = cmdResults(sub, rest, stdout, stderr)
	case "show":
		err = cmdShow(rest, stdout, stderr)
	case "settings":
		err = cmdSettings(rest, stdout, stderr)
	case "edit":
		err = cmdEdit(rest, stdout, stderr)
	case "history":
		err = cmdHistory(rest, stdout, stderr)
	case "logs":
		err = cmdLogs(rest, stdout, stderr)
	case "pull":
		err = cmdPull(rest, stdout, stderr)
	case "cancel":
		err = cmdCancel(rest, stdout, stderr)
	case "retry":
		err = cmdRetry(rest, stdout, stderr)
	case "reorder":
		err = cmdReorder(rest, stdout, stderr)
	case "pause", "resume", "archive", "unarchive":
		err = cmdBatchAction(sub, rest, stdout, stderr)
	case "purge":
		err = cmdPurge(rest, stdout, stderr)
	case "node":
		err = cmdNode(rest, stdout, stderr)
	case "notifier":
		err = cmdNotifier(rest, stdout, stderr)
	case "resource":
		err = cmdResource(rest, stdout, stderr)
	case "service":
		err = cmdService(rest, stdout, stderr)
	case "python":
		err = cmdPython(rest, stdout)
	case "skill":
		err = cmdSkill(rest, stdout, stderr)
	case "update":
		err = cmdUpdate(rest, stdout, stderr)
	case "version", "--version", "-v":
		fmt.Fprintf(stdout, "tarmac %s\n", Version)
		return 0
	case "-h", "--help":
		printUsage(stdout)
		return 0
	case "help":
		if len(rest) > 0 {
			return Run(append(rest, "-h"), stdout, stderr)
		}
		printUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command: %s\n", sub)
		printUsage(stderr)
		return 1
	}

	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `Tarmac - Self-hosted job queue and remote task runner

Usage:
  tarmac [global flags] <command> [flags]

Global Flags:
  -a, --address <url>  Controller URL (default http://127.0.0.1:7700)
  -v, --version        Print tarmac version
  -h, --help           Show help

Commands:
  server     Start the Tarmac Controller & Web UI
  worker     Start a Tarmac Worker HTTP server
  run        Submit a single job
  submit     Submit a batch of jobs from JSON/YAML
  export     Export a batch manifest as YAML or JSON
  status     Summarize the cluster or check one job or batch
  show       Show details for a job or batch
  edit       Edit a pending or failed job, or change batch settings (--batch)
  settings   Show controller settings or change the default retry limit
  history    Show job configuration revisions and their attempts
  result     Summarize a job or batch, including config, metrics and artifacts
  compare    Compare a batch or multiple jobs against a baseline
  diagnose   Inspect queue reasons, worker activity and recent errors
  logs       View logs, follow a job or list its executions
  pull       Download job artifacts or output files
  cancel     Cancel a queued or running job
  retry      Retry a job
  reorder    Move a queued job globally or within its batch, or move a whole batch
  pause      Pause new dispatches for a batch without interrupting running jobs
  resume     Resume dispatching queued jobs from a batch
  archive    Archive one batch or all completed batches (--completed)
  unarchive  Restore an archived batch
  purge      Permanently delete archived batches and their files (--dry-run to preview)
  node       Manage nodes or pause and resume dispatch on a node
  notifier   Install and check a shared notification channel
  resource   Manage project and shared files on a node
  service    Install, uninstall, restart, or inspect server/worker daemon
  python     Show the Python SDK source or vendor it into a project (see --help)
  skill      Print or install the bundled Agent Skill
  update     Check for and install the latest tarmac release
  version    Print tarmac version

Run 'tarmac <command> -h' for command flags, or 'tarmac skill' for the agent guide.`)
}

func defaultDataDir() string {
	if v := strings.TrimSpace(os.Getenv("TARMAC_DATA_DIR")); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "/tmp/tarmac"
	}
	return filepath.Join(home, ".local", "share", "tarmac")
}

func cmdServer(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("server", flag.ContinueOnError)
	fs.SetOutput(stderr)
	defData := defaultDataDir()
	listen := fs.String("listen", "127.0.0.1:7700", "Controller listen address")
	fs.StringVar(listen, "l", "127.0.0.1:7700", "Shorthand for --listen")
	dataDir := fs.String("data-dir", defData, "Controller data directory")
	fs.StringVar(dataDir, "d", defData, "Shorthand for --data-dir")
	dbPath := fs.String("db", "", "SQLite database path (default <data-dir>/tarmac.db)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dbPath == "" {
		*dbPath = filepath.Join(*dataDir, "tarmac.db")
	}
	if err := os.MkdirAll(*dataDir, 0o755); err != nil {
		return err
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	tm := transport.NewManager(transport.ManagerConfig{Version: Version})
	sy := syncer.New("")
	ne := notify.NewEngine(st, nil)
	ctrl := controller.New(controller.Config{
		Version:       Version,
		ListenAddr:    *listen,
		DataDir:       *dataDir,
		StaticHandler: web.Handler(),
	}, st, tm, sy, ne)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Auto-register and start default local node if none exist.
	nodes, err := st.ListNodes(ctx)
	if err != nil {
		return err
	}
	if len(nodes) == 0 {
		tok := make([]byte, 16)
		_, _ = rand.Read(tok)
		localNode := &model.Node{
			ID:          "local",
			Kind:        model.NodeKindLocal,
			WorkRoot:    filepath.Join(*dataDir, "workspaces"),
			DataDir:     *dataDir,
			IsDefault:   true,
			AutoConnect: true,
			Enabled:     true,
			Token:       hex.EncodeToString(tok),
			Status:      model.NodeStatusOffline,
		}
		if err := st.CreateNode(ctx, localNode); err != nil {
			return err
		}
	}

	fmt.Fprintf(stdout, "Tarmac Controller listening on http://%s\n", *listen)
	err = ctrl.Start(ctx)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

func cmdWorker(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("worker", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listen := fs.String("listen", "127.0.0.1:7701", "Worker listen address")
	fs.StringVar(listen, "l", "127.0.0.1:7701", "Shorthand for --listen")
	defToken := os.Getenv("TARMAC_WORKER_TOKEN")
	token := fs.String("token", defToken, "Bearer auth token (auto-generated if empty)")
	fs.StringVar(token, "t", defToken, "Shorthand for --token")
	defPassword := os.Getenv("TARMAC_WORKER_PASSWORD")
	password := fs.String("password", defPassword, "Optional password for client token enrollment (POST /enroll)")
	maxCPUJobs := fs.Int("max-cpu-jobs", 1, "Max concurrent CPU jobs on this worker")
	defData := defaultDataDir()
	dataDir := fs.String("data-dir", defData, "Worker runtime directory")
	fs.StringVar(dataDir, "d", defData, "Shorthand for --data-dir")
	diskPath := fs.String("disk-path", "", "Path whose mounted filesystem is monitored for free disk space")
	nvidiaSMI := fs.String("nvidia-smi", "nvidia-smi", "Path to nvidia-smi")
	if err := fs.Parse(args); err != nil {
		return err
	}

	generatedToken := false
	tok := strings.TrimSpace(*token)
	if tok == "" {
		buf := make([]byte, 24)
		if _, err := rand.Read(buf); err != nil {
			return fmt.Errorf("generate worker token: %w", err)
		}
		tok = hex.EncodeToString(buf)
		generatedToken = true
	}

	srv, err := worker.NewServer(worker.Config{
		ListenAddr: *listen,
		Token:      tok,
		Password:   *password,
		DataDir:    *dataDir,
		DiskPath:   *diskPath,
		NvidiaSMI:  *nvidiaSMI,
		MaxCPUJobs: *maxCPUJobs,
		Version:    Version,
	})
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	fmt.Fprintf(stdout, "Tarmac Worker listening on http://%s\n", *listen)
	if generatedToken {
		fmt.Fprintf(stdout, "Worker token: %s\n", tok)
	}
	if *password != "" {
		fmt.Fprintln(stdout, "Password enrollment enabled (POST /enroll)")
	}
	err = srv.Start(ctx)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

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

func cmdShow(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	fs.SetOutput(stderr)
	full := fs.Bool("full", false, "Include complete job records with commands and environment values (JSON only)")
	batch := fs.Bool("batch", false, "Look up a batch directly, including its notifier_ref and notify_on")
	address := fs.String("address", "", "Controller URL")
	fs.StringVar(address, "a", "", "Shorthand for --address")
	textOut := fs.Bool("text", false, "Human-readable text output (default: JSON)")
	fs.BoolVar(textOut, "t", false, "Shorthand for --text")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 || *textOut && *full {
		return fmt.Errorf("usage: tarmac show [--batch] [--text | --full] <id>")
	}
	id := fs.Arg(0)

	client := newAPIClient(*address)
	ctx := context.Background()
	if *batch {
		return showBatch(ctx, client, id, *textOut, *full, stdout)
	}

	var job model.Job
	code, _, err := client.doJSON(ctx, http.MethodGet, "/api/jobs/"+url.PathEscape(id), nil, &job)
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
			return writeJobSummary(stdout, &job)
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

func writeJobSummary(stdout io.Writer, j *model.Job) error {
	job := map[string]any{
		"id": j.ID, "name": j.Name, "batch_id": j.BatchID, "status": j.Status, "attempt": j.Attempt,
		"config_revision": j.ConfigRevision, "max_retries": j.MaxRetries, "work_dir": j.WorkDir, "node_req": j.NodeReq, "gpus": j.GPUs,
	}
	if j.Priority != 0 {
		job["priority"] = j.Priority
	}
	if j.OutputDir != "" {
		job["output_dir"] = j.OutputDir
	}
	if j.AssignedNode != "" {
		job["assigned_node"] = j.AssignedNode
	}
	if j.ExecutionID != "" {
		job["execution_id"] = j.ExecutionID
	}
	if j.ExitCode != nil {
		job["exit_code"] = j.ExitCode
	}
	if j.FailureReason != "" {
		job["failure_reason"] = j.FailureReason
	}
	if len(j.QueueReasons) > 0 {
		job["queue_reasons"] = j.QueueReasons
	}
	if len(j.DependsOn) > 0 {
		job["depends_on"] = j.DependsOn
	}
	if j.GitCommit != "" {
		job["git_commit"], job["git_dirty"] = j.GitCommit, j.GitDirty
	}
	if j.SyncSummary != nil {
		summary := *j.SyncSummary
		summary.Uploaded, summary.Deleted = nil, nil
		job["sync_summary"] = summary
	}
	if j.Progress != nil {
		job["progress"] = j.Progress
	}
	return json.NewEncoder(stdout).Encode(map[string]any{"job": job})
}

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
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: tarmac pull [-o dest] <job_id> [subpath]")
	}
	jobID := fs.Arg(0)
	subpath := ""
	if fs.NArg() >= 2 {
		subpath = fs.Arg(1)
	}

	client := newAPIClient(*address)
	ctx := context.Background()

	if subpath != "" {
		dstFile := filepath.Join(*dest, filepath.Base(subpath))
		if err := client.downloadToFile(ctx, jobID, subpath, *dest, filepath.Base(subpath)); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Downloaded %s -> %s\n", subpath, dstFile)
		return nil
	}

	var list artifacts.ListFunc = func(dir string) (*model.WorkerFilesListResponse, error) {
		var result model.WorkerFilesListResponse
		endpoint := "/api/jobs/" + url.PathEscape(jobID) + "/files?path=" + url.QueryEscape(dir)
		_, _, err := client.doJSON(ctx, http.MethodGet, endpoint, nil, &result)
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
	err = artifacts.Walk(files.Entries, list, func(rel string, entry model.WorkerFileEntry) error {
		if err := client.downloadToFile(ctx, jobID, entry.Path, *dest, rel); err != nil {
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

func cmdNode(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: tarmac node <list|add|start|stop|pause|resume|default|rm> [flags]")
	}
	sub := args[0]
	rest := args[1:]

	switch sub {
	case "-h", "--help", "help":
		fmt.Fprintln(stdout, `Usage:
  tarmac node <subcommand> [flags]

Subcommands:
  list (ls)  List configured nodes
  add        Add a local or SSH node
  start      Start a node worker
  stop       Stop a node worker
  pause      Pause job dispatch on a node
  resume     Resume job dispatch on a node
  default    Set a node as the default node
  rm         Delete a node`)
		return nil
	case "list", "ls":
		fs := flag.NewFlagSet("node list", flag.ContinueOnError)
		fs.SetOutput(stderr)
		address := fs.String("address", "", "Controller URL")
		fs.StringVar(address, "a", "", "Shorthand for --address")
		textOut := fs.Bool("text", false, "Human-readable text output (default: JSON)")
		fs.BoolVar(textOut, "t", false, "Shorthand for --text")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		client := newAPIClient(*address)
		var nodes []*model.Node
		_, raw, err := client.doJSON(context.Background(), http.MethodGet, "/api/nodes", nil, &nodes)
		if err != nil {
			return err
		}
		if !*textOut {
			fmt.Fprintln(stdout, string(raw))
			return nil
		}
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tKIND\tHOST\tSTATUS\tPAUSED\tDEFAULT")
		for _, n := range nodes {
			endpoint := n.SSHHost
			if n.Kind == model.NodeKindDirect {
				endpoint = n.WorkerURL
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%v\t%v\n", n.ID, n.Kind, endpoint, n.Status, n.Paused, n.IsDefault)
		}
		return tw.Flush()

	case "add":
		fs := flag.NewFlagSet("node add", flag.ContinueOnError)
		fs.SetOutput(stderr)
		address := fs.String("address", "", "Controller URL")
		fs.StringVar(address, "a", "", "Shorthand for --address")
		id := fs.String("id", "", "Node ID")
		kind := fs.String("kind", "ssh", "Node kind (local|ssh|direct)")
		fs.StringVar(kind, "k", "ssh", "Shorthand for --kind")
		workerURL := fs.String("url", "", "Direct worker URL (for --kind direct)")
		token := fs.String("token", "", "Direct worker bearer token")
		password := fs.String("password", "", "SSH or direct worker enrollment password")
		rotateToken := fs.Bool("rotate-token", false, "Rotate token when enrolling with password")
		host := fs.String("host", "", "SSH host")
		user := fs.String("user", "", "SSH user")
		fs.StringVar(user, "u", "", "Shorthand for --user")
		port := fs.Int("port", 22, "SSH port")
		fs.IntVar(port, "p", 22, "Shorthand for --port")
		workRoot := fs.String("work-root", "", "Work root directory")
		resourceRoot := fs.String("resource-root", "", "Node resource directory (relative path required for direct nodes)")
		dataDir := fs.String("data-dir", "", "Worker data directory")
		fs.StringVar(dataDir, "d", "", "Shorthand for --data-dir")
		nvidiaSMI := fs.String("nvidia-smi", "nvidia-smi", "Path to nvidia-smi")
		priority := fs.Int("priority", 0, "Scheduling priority")
		isDefault := fs.Bool("default", false, "Set as default node")
		var tags stringSliceFlag
		fs.Var(&tags, "tags", "Comma-separated tags")
		textOut := fs.Bool("text", false, "Human-readable text output (default: JSON)")
		fs.BoolVar(textOut, "t", false, "Shorthand for --text")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		wr := *workRoot
		dd := *dataDir
		if *kind != "direct" {
			if wr == "" {
				wr = "~/tarmac/workspaces"
			}
			if dd == "" {
				dd = "~/.local/share/tarmac"
			}
		}
		payload := map[string]any{
			"id":            *id,
			"kind":          *kind,
			"worker_url":    *workerURL,
			"token":         *token,
			"password":      *password,
			"rotate_token":  *rotateToken,
			"ssh_host":      *host,
			"ssh_user":      *user,
			"ssh_port":      *port,
			"work_root":     wr,
			"resource_root": *resourceRoot,
			"data_dir":      dd,
			"nvidia_smi":    *nvidiaSMI,
			"priority":      *priority,
			"is_default":    *isDefault,
			"tags":          []string(tags),
		}
		client := newAPIClient(*address)
		_, raw, err := client.doJSON(context.Background(), http.MethodPost, "/api/nodes", payload, nil)
		if err != nil {
			return err
		}
		if *textOut {
			fmt.Fprintf(stdout, "Added node %s\n", *id)
			return nil
		}
		fmt.Fprintln(stdout, string(raw))
		return nil

	case "start", "stop", "pause", "resume", "default":
		fs := flag.NewFlagSet("node "+sub, flag.ContinueOnError)
		fs.SetOutput(stderr)
		address := fs.String("address", "", "Controller URL")
		fs.StringVar(address, "a", "", "Shorthand for --address")
		pos, err := parseFlagsInterleaved(fs, rest)
		if err != nil {
			return err
		}
		if len(pos) < 1 {
			return fmt.Errorf("usage: tarmac node %s <id>", sub)
		}
		id := pos[0]
		client := newAPIClient(*address)
		_, raw, err := client.doJSON(context.Background(), http.MethodPost, fmt.Sprintf("/api/nodes/%s/%s", url.PathEscape(id), sub), nil, nil)
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, string(raw))
		return nil

	case "rm", "delete":
		fs := flag.NewFlagSet("node rm", flag.ContinueOnError)
		fs.SetOutput(stderr)
		address := fs.String("address", "", "Controller URL")
		fs.StringVar(address, "a", "", "Shorthand for --address")
		pos, err := parseFlagsInterleaved(fs, rest)
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return fmt.Errorf("usage: tarmac node rm <id>")
		}
		id := pos[0]
		client := newAPIClient(*address)
		_, raw, err := client.doJSON(context.Background(), http.MethodDelete, fmt.Sprintf("/api/nodes/%s", url.PathEscape(id)), nil, nil)
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, string(raw))
		return nil

	default:
		return fmt.Errorf("unknown node subcommand: %s", sub)
	}
}
