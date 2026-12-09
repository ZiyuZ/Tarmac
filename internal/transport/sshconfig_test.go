package transport

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParseSSHConfigHostNames(t *testing.T) {
	dir := t.TempDir()
	confD := filepath.Join(dir, "config.d")
	if err := os.MkdirAll(confD, 0o700); err != nil {
		t.Fatal(err)
	}
	inc := filepath.Join(confD, "lab.conf")
	if err := os.WriteFile(inc, []byte("Host gpu-a100 gpu-h100\n  HostName 10.0.0.10\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mainCfg := filepath.Join(dir, "config")
	content := `
# Global defaults
Include config.d/*.conf

Host *
  ServerAliveInterval 30

Host gpu-4090 !bad-host *.internal
  HostName 10.0.0.5
  User ubuntu

Host gpu-4090
  Port 2222
`
	if err := os.WriteFile(mainCfg, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	got := parseSSHConfigHostNames(mainCfg, dir)
	want := []string{"gpu-a100", "gpu-h100", "gpu-4090"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseSSHConfigHostNames() = %v, want %v", got, want)
	}
}
