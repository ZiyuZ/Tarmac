package syncer

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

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

	// Modify tracked file to produce dirty state + diff.
	if err := os.WriteFile(filepath.Join(dir, "main.py"), []byte("print('v2')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	snapDirty := CaptureGitSnapshot(context.Background(), dir)
	if !snapDirty.Dirty || !strings.Contains(snapDirty.Diff, "print('v2')") {
		t.Fatalf("unexpected dirty snapshot: %+v", snapDirty)
	}
}

func TestSyncLocalSkipAndRSyncWithFilters(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, ".gitignore"), []byte("*.ignored\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, ".tarmac.toml"), []byte(`
sync_exclude = ["*.ckpt"]
post_sync = ["touch .synced_ok"]
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "train.py"), []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "secret.ignored"), []byte("skip\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "model.ckpt"), []byte("skip\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := New("")
	localNode := &model.Node{ID: "local", Kind: model.NodeKindLocal}

	// Same path -> skips rsync.
	resSame, err := s.Sync(context.Background(), localNode, src, src)
	if err != nil {
		t.Fatalf("Sync same path: %v", err)
	}
	if !resSame.SkippedRSync {
		t.Fatalf("expected SkippedRSync=true when src == target")
	}

	if _, err := exec.LookPath("rsync"); err != nil {
		t.Skip("rsync not installed")
	}

	// Different target path -> runs rsync respecting .gitignore, .tarmac.toml, and post_sync.
	dst := t.TempDir()
	resDiff, err := s.Sync(context.Background(), localNode, src, dst)
	if err != nil {
		t.Fatalf("Sync diff path: %v", err)
	}
	if resDiff.SkippedRSync {
		t.Fatalf("expected SkippedRSync=false")
	}
	if _, err := os.Stat(filepath.Join(dst, "train.py")); err != nil {
		t.Fatalf("expected train.py in dst: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, ".synced_ok")); err != nil {
		t.Fatalf("expected post_sync marker .synced_ok in dst: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "secret.ignored")); !os.IsNotExist(err) {
		t.Fatalf("expected secret.ignored to be excluded")
	}
	if _, err := os.Stat(filepath.Join(dst, "model.ckpt")); !os.IsNotExist(err) {
		t.Fatalf("expected model.ckpt to be excluded")
	}
}
