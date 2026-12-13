package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestServiceInstallWorkerRequiresPassword(t *testing.T) {
	t.Setenv("TARMAC_WORKER_PASSWORD", "")
	var stderr bytes.Buffer
	_, err := buildServiceInstallSpec("worker", []string{"-l", "0.0.0.0:7701"}, "/usr/local/bin/tarmac", &stderr)
	if err == nil || !strings.Contains(err.Error(), "--password") {
		t.Fatalf("expected error requiring --password, got: %v", err)
	}
}

func TestServiceInstallSpecAndTemplates(t *testing.T) {
	t.Setenv("TARMAC_WORKER_PASSWORD", "")
	var stderr bytes.Buffer

	wSpec, err := buildServiceInstallSpec("worker", []string{
		"-l", "0.0.0.0:7701",
		"--password", "my-secret",
		"-d", "/var/lib/tarmac",
		"--max-cpu-jobs", "2",
	}, "/usr/local/bin/tarmac", &stderr)
	if err != nil {
		t.Fatalf("buildServiceInstallSpec worker: %v", err)
	}
	if wSpec.Env["TARMAC_WORKER_PASSWORD"] != "my-secret" {
		t.Fatalf("expected password in env, got %+v", wSpec.Env)
	}
	for _, a := range wSpec.Args {
		if strings.Contains(a, "my-secret") || strings.Contains(a, "--token") {
			t.Fatalf("worker service args must not contain password or static token: %v", wSpec.Args)
		}
	}

	unit := renderSystemdUnit(wSpec, "/home/u/.config/tarmac/worker.env")
	if !strings.Contains(unit, "EnvironmentFile=/home/u/.config/tarmac/worker.env") {
		t.Fatalf("systemd unit missing EnvironmentFile:\n%s", unit)
	}
	if !strings.Contains(unit, "ExecStart=/usr/local/bin/tarmac worker --listen 0.0.0.0:7701 --data-dir /var/lib/tarmac --max-cpu-jobs 2") {
		t.Fatalf("unexpected ExecStart:\n%s", unit)
	}
	if strings.Contains(unit, "my-secret") {
		t.Fatalf("systemd unit must not inline plaintext password:\n%s", unit)
	}

	plist := renderLaunchdPlist(wSpec)
	if !strings.Contains(plist, "<key>TARMAC_WORKER_PASSWORD</key><string>my-secret</string>") {
		t.Fatalf("launchd plist missing env var:\n%s", plist)
	}

	sSpec, err := buildServiceInstallSpec("server", []string{"-l", "0.0.0.0:7700"}, "/usr/local/bin/tarmac", &stderr)
	if err != nil {
		t.Fatalf("buildServiceInstallSpec server: %v", err)
	}
	sUnit := renderSystemdUnit(sSpec, "")
	if !strings.Contains(sUnit, "KillMode=process\n") || strings.Contains(unit, "KillMode=process") {
		t.Fatal("only the controller should leave the local worker alive on restart")
	}
	if !strings.Contains(sUnit, "ExecStart=/usr/local/bin/tarmac server --listen 0.0.0.0:7700") {
		t.Fatalf("unexpected server ExecStart:\n%s", sUnit)
	}
}

func TestServiceHelpFlag(t *testing.T) {
	out := runCLI(t, "service", "-h")
	if !strings.Contains(out, "tarmac service install") {
		t.Fatalf("unexpected service -h output: %s", out)
	}
}
