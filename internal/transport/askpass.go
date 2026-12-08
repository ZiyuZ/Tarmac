package transport

import (
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	// AskpassFileEnv points to a 0600 temp file holding the SSH password.
	AskpassFileEnv = "TARMAC_ASKPASS_FILE"
)

// PrepareAskpassEnv creates a temporary 0600 file containing the SSH password
// and returns the environment variables required for OpenSSH SSH_ASKPASS.
// Callers must invoke the returned cleanup function when the SSH/rsync command finishes.
func PrepareAskpassEnv(selfBinary, password string) ([]string, func(), error) {
	if selfBinary == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, nil, fmt.Errorf("resolve executable for askpass: %w", err)
		}
		selfBinary = exe
	}

	f, err := os.CreateTemp("", "tarmac-askpass-*")
	if err != nil {
		return nil, nil, fmt.Errorf("create askpass file: %w", err)
	}
	path := f.Name()
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return nil, nil, fmt.Errorf("chmod askpass file: %w", err)
	}
	if _, err := io.WriteString(f, password); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return nil, nil, fmt.Errorf("write askpass file: %w", err)
	}
	_ = f.Close()

	env := []string{
		"SSH_ASKPASS=" + selfBinary,
		"SSH_ASKPASS_REQUIRE=force",
		"DISPLAY=tarmac:0",
		AskpassFileEnv + "=" + path,
	}
	cleanup := func() {
		_ = os.Remove(path)
	}
	return env, cleanup, nil
}

// RunAskpass reads the password from TARMAC_ASKPASS_FILE and writes it to w.
// This is invoked by `tarmac __askpass` when OpenSSH calls SSH_ASKPASS.
func RunAskpass(w io.Writer) error {
	path := os.Getenv(AskpassFileEnv)
	if path == "" {
		return fmt.Errorf("%s is not set", AskpassFileEnv)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read askpass file: %w", err)
	}
	_, err = fmt.Fprintln(w, strings.TrimRight(string(data), "\r\n"))
	return err
}
