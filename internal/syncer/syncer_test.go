package syncer

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/transport"
	"github.com/ZiyuZ/Tarmac/internal/worker"
)

func startSyncTestWorker(t *testing.T) transport.WorkerClient {
	t.Helper()
	srv, err := worker.NewServer(worker.Config{
		ListenAddr: "127.0.0.1:0",
		Token:      "sync-tok",
		DataDir:    t.TempDir(),
		NvidiaSMI:  "/nonexistent",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Start(ctx) }()

	var addr string
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		a := srv.ListenAddr()
		if a != "" && !strings.HasSuffix(a, ":0") {
			addr = a
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if addr == "" {
		cancel()
		t.Fatalf("worker server failed to bind")
	}
	t.Cleanup(func() {
		cancel()
		<-errCh
	})
	return transport.NewHTTPWorkerClient("http://"+addr, "sync-tok", nil)
}

func TestCaptureGitSnapshot(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, string(out))
		}
	}

	run("init")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(dir, "main.py"), []byte("print('v1')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "main.py")
	run("commit", "-m", "init")

	snapClean := CaptureGitSnapshot(context.Background(), dir)
	if snapClean.Commit == "" || snapClean.Dirty || snapClean.Diff != "" {
		t.Fatalf("unexpected clean snapshot: %+v", snapClean)
	}

	if err := os.WriteFile(filepath.Join(dir, "main.py"), []byte("print('v2')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	snapDirty := CaptureGitSnapshot(context.Background(), dir)
	if !snapDirty.Dirty || !strings.Contains(snapDirty.Diff, "print('v2')") {
		t.Fatalf("unexpected dirty snapshot: %+v", snapDirty)
	}
}

func TestPureGoIncrementalSync(t *testing.T) {
	client := startSyncTestWorker(t)
	ctx := context.Background()

	src := t.TempDir()
	dst := t.TempDir()

	// Create .gitignore, .tarmac.toml, regular files, executable script, and ignored files.
	if err := os.WriteFile(filepath.Join(src, ".gitignore"), []byte("*.ignored\nignored_dir/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, ".tarmac.toml"), []byte("sync_exclude = [\"*.ckpt\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "train.py"), []byte("print('v1')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "run.sh"), []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The source permission being tested must not depend on the caller's umask.
	if err := os.Chmod(filepath.Join(src, "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "sub", "helper.py"), []byte("def f(): pass\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "secret.ignored"), []byte("skip\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, "ignored_dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "ignored_dir", "a.txt"), []byte("skip\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "model.ckpt"), []byte("skip\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := New("")
	localNode := &model.Node{ID: "local", Kind: model.NodeKindLocal}

	// 0. Same path -> skips sync.
	resSame, err := s.Sync(ctx, client, localNode, src, src)
	if err != nil {
		t.Fatalf("Sync same path: %v", err)
	}
	if resSame.Mode != model.SyncLocal {
		t.Fatalf("expected local mode when src == target")
	}

	// 1. Initial sync to dst.
	alias := filepath.Join(t.TempDir(), "project")
	if err := os.Symlink(src, alias); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SyncWithReset(ctx, client, localNode, alias, src, true); err == nil {
		t.Fatal("resetting source through alias")
	}
	if _, err := s.Sync(ctx, client, localNode, filepath.Join(src, "train.py"), dst); err == nil {
		t.Fatal("file accepted as sync root")
	}
	res1, err := s.Sync(ctx, client, localNode, alias, dst)
	if err != nil {
		t.Fatalf("initial Sync: %v", err)
	}
	if res1.Mode != model.SyncTransferred || res1.UploadedFiles != 5 {
		// .gitignore, .tarmac.toml, train.py, run.sh, sub/helper.py = 5 files
		t.Fatalf("expected 5 uploaded files, got %+v", res1)
	}
	if _, err := os.Stat(filepath.Join(dst, "secret.ignored")); !os.IsNotExist(err) {
		t.Fatalf("expected secret.ignored to be excluded")
	}
	if _, err := os.Stat(filepath.Join(dst, "ignored_dir", "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected ignored_dir to be excluded")
	}
	if _, err := os.Stat(filepath.Join(dst, "model.ckpt")); !os.IsNotExist(err) {
		t.Fatalf("expected model.ckpt to be excluded")
	}
	if _, err := os.Stat(filepath.Join(dst, ".git", "HEAD")); !os.IsNotExist(err) {
		t.Fatalf("expected .git to be excluded")
	}
	runInfo, err := os.Stat(filepath.Join(dst, "run.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if runInfo.Mode().Perm() != 0o755 {
		t.Fatalf("expected run.sh mode 0755, got %v", runInfo.Mode().Perm())
	}

	// 2. No-op second sync -> 0 uploads, 0 deletes.
	res2, err := s.Sync(ctx, client, localNode, src, dst)
	if err != nil {
		t.Fatalf("no-op Sync: %v", err)
	}
	if res2.UploadedFiles != 0 || res2.DeletedFiles != 0 {
		t.Fatalf("expected 0 uploads and 0 deletes on no-op sync, got %+v", res2)
	}

	// 3. Modify single file -> incremental upload of 1 file.
	if err := os.WriteFile(filepath.Join(src, "train.py"), []byte("print('v2')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res3, err := s.Sync(ctx, client, localNode, src, dst)
	if err != nil {
		t.Fatalf("incremental Sync: %v", err)
	}
	if res3.UploadedFiles != 1 || res3.DeletedFiles != 0 {
		t.Fatalf("expected 1 upload and 0 deletes, got %+v", res3)
	}
	b, err := os.ReadFile(filepath.Join(dst, "train.py"))
	if err != nil || string(b) != "print('v2')\n" {
		t.Fatalf("unexpected train.py content: %q (err=%v)", string(b), err)
	}

	// 4. Delete sub/helper.py -> deleted on dst and empty sub/ pruned.
	if err := os.Remove(filepath.Join(src, "sub", "helper.py")); err != nil {
		t.Fatal(err)
	}
	res4, err := s.Sync(ctx, client, localNode, src, dst)
	if err != nil {
		t.Fatalf("delete Sync: %v", err)
	}
	if res4.UploadedFiles != 0 || res4.DeletedFiles != 1 {
		t.Fatalf("expected 0 uploads and 1 delete, got %+v", res4)
	}
	if _, err := os.Stat(filepath.Join(dst, "sub")); !os.IsNotExist(err) {
		t.Fatalf("expected empty dst/sub dir to be pruned, got err=%v", err)
	}
}

func TestResolveProjectName(t *testing.T) {
	if got := ResolveProjectName(""); got != "default" {
		t.Fatalf("empty workDir: got %q, want %q", got, "default")
	}
	if got := ResolveProjectName("/"); got != "default" {
		t.Fatalf("root workDir: got %q, want %q", got, "default")
	}

	// Fallback to sanitized directory basename.
	baseDir := t.TempDir()
	projDir := filepath.Join(baseDir, "My Project@v2")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := ResolveProjectName(projDir); got != "My-Project-v2" {
		t.Fatalf("basename fallback: got %q, want %q", got, "My-Project-v2")
	}

	// .tarmac.toml project overrides basename.
	if err := os.WriteFile(filepath.Join(projDir, ".tarmac.toml"), []byte("project = \"llm_pretrain.v1\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ResolveProjectName(projDir); got != "llm_pretrain.v1" {
		t.Fatalf("toml override: got %q, want %q", got, "llm_pretrain.v1")
	}

	// Empty project in .tarmac.toml falls back to directory basename.
	if err := os.WriteFile(filepath.Join(projDir, ".tarmac.toml"), []byte("sync_exclude = [\"*.pt\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ResolveProjectName(projDir); got != "My-Project-v2" {
		t.Fatalf("empty toml project fallback: got %q, want %q", got, "My-Project-v2")
	}
}
