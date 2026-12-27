package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/ZiyuZ/Tarmac/internal/controller"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/notify"
	"github.com/ZiyuZ/Tarmac/internal/store"
	"github.com/ZiyuZ/Tarmac/internal/syncer"
	"github.com/ZiyuZ/Tarmac/internal/transport"
	"github.com/ZiyuZ/Tarmac/internal/worker"
	"github.com/ZiyuZ/Tarmac/web"
)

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
	sy := syncer.New()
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
	token := fs.String("token", "", "Bearer auth token (TARMAC_WORKER_TOKEN, auto-generated if empty)")
	fs.StringVar(token, "t", "", "Shorthand for --token")
	password := fs.String("password", "", "Optional enrollment password (TARMAC_WORKER_PASSWORD)")
	// FlagSet records defaults for --help when flags are registered.
	*token = os.Getenv("TARMAC_WORKER_TOKEN")
	*password = os.Getenv("TARMAC_WORKER_PASSWORD")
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
