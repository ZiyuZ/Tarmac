package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

type serviceSpec struct {
	Role    string            // "server" | "worker"
	ExePath string            // resolved tarmac binary path
	Args    []string          // subcommand + args
	Env     map[string]string // sensitive or runtime env vars
	System  bool              // Linux systemd system-level unit (/etc/systemd/system)
	WorkDir string
}

func cmdService(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		printServiceUsage(stdout)
		return nil
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "-h", "--help", "help":
		printServiceUsage(stdout)
		return nil
	case "install":
		return cmdServiceInstall(rest, stdout, stderr)
	case "uninstall", "restart", "start", "stop", "logs":
		return cmdServiceSimple(sub, rest, stdout, stderr)
	case "status":
		return cmdServiceStatus(rest, stdout, stderr)
	default:
		return fmt.Errorf("unknown service subcommand: %s (usage: tarmac service <install|uninstall|status|start|stop|restart|logs> <server|worker>)", sub)
	}
}

func printServiceUsage(w io.Writer) {
	fmt.Fprintln(w, `Usage:
  tarmac service install <server|worker> [flags]   Register and start as a background daemon
  tarmac service uninstall <server|worker> [flags] Stop and remove the background service
  tarmac service status [server|worker] [flags]    Show background service status
  tarmac service start <server|worker> [flags]     Start the background service
  tarmac service stop <server|worker> [flags]      Stop the background service
  tarmac service restart <server|worker> [flags]   Restart the background service
  tarmac service logs <server|worker> [-f] [-n N]  Show service logs (Linux journalctl)

Notes:
  - Worker services require --password (or TARMAC_WORKER_PASSWORD).
  - Linux/WSL2 uses systemd user services by default (~/.config/systemd/user); pass --system
    for system-wide /etc/systemd/system units.
  - Windows uses Task Scheduler (schtasks).`)
}

func parseServiceRole(raw string) (string, error) {
	role := strings.ToLower(strings.TrimSpace(raw))
	if role != "server" && role != "worker" {
		return "", fmt.Errorf("service role must be 'server' or 'worker' (got %q)", raw)
	}
	return role, nil
}

func resolveSelfBinary() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve executable path: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe, nil
}

func buildServiceInstallSpec(role string, args []string, exePath string, stderr io.Writer) (*serviceSpec, error) {
	fs := flag.NewFlagSet("service install "+role, flag.ContinueOnError)
	fs.SetOutput(stderr)

	defData := defaultDataDir()
	system := fs.Bool("system", false, "Install as a system-wide systemd service (Linux, requires root)")

	if role == "server" {
		listen := fs.String("listen", "127.0.0.1:7700", "Controller listen address")
		fs.StringVar(listen, "l", "127.0.0.1:7700", "Shorthand for --listen")
		dataDir := fs.String("data-dir", defData, "Controller data directory")
		fs.StringVar(dataDir, "d", defData, "Shorthand for --data-dir")
		dbPath := fs.String("db", "", "SQLite database path")
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		cmdArgs := []string{"server", "--listen", *listen, "--data-dir", *dataDir}
		if *dbPath != "" {
			cmdArgs = append(cmdArgs, "--db", *dbPath)
		}
		return &serviceSpec{
			Role: "server", ExePath: exePath, Args: cmdArgs, Env: map[string]string{}, System: *system, WorkDir: *dataDir,
		}, nil
	}

	listen := fs.String("listen", "0.0.0.0:7701", "Worker listen address")
	fs.StringVar(listen, "l", "0.0.0.0:7701", "Shorthand for --listen")
	defPassword := os.Getenv("TARMAC_WORKER_PASSWORD")
	password := fs.String("password", defPassword, "Required password for client token enrollment")
	maxCPUJobs := fs.Int("max-cpu-jobs", 1, "Max concurrent CPU jobs on this worker")
	dataDir := fs.String("data-dir", defData, "Worker runtime directory")
	fs.StringVar(dataDir, "d", defData, "Shorthand for --data-dir")
	diskPath := fs.String("disk-path", "", "Path whose mounted filesystem is monitored for free disk space")
	nvidiaSMI := fs.String("nvidia-smi", "nvidia-smi", "Path to nvidia-smi")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(*password) == "" {
		return nil, fmt.Errorf("--password (or TARMAC_WORKER_PASSWORD) is required when installing tarmac worker as a service")
	}

	cmdArgs := []string{"worker", "--listen", *listen, "--data-dir", *dataDir, "--max-cpu-jobs", strconv.Itoa(*maxCPUJobs)}
	if *diskPath != "" {
		cmdArgs = append(cmdArgs, "--disk-path", *diskPath)
	}
	if *nvidiaSMI != "" && *nvidiaSMI != "nvidia-smi" {
		cmdArgs = append(cmdArgs, "--nvidia-smi", *nvidiaSMI)
	}
	return &serviceSpec{
		Role: "worker", ExePath: exePath, Args: cmdArgs,
		Env:     map[string]string{"TARMAC_WORKER_PASSWORD": *password},
		System:  *system,
		WorkDir: *dataDir,
	}, nil
}

func cmdServiceInstall(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printServiceUsage(stdout)
		return nil
	}
	role, err := parseServiceRole(args[0])
	if err != nil {
		return err
	}
	exePath, err := resolveSelfBinary()
	if err != nil {
		return err
	}
	spec, err := buildServiceInstallSpec(role, args[1:], exePath, stderr)
	if err != nil {
		return err
	}
	if spec.WorkDir != "" {
		_ = os.MkdirAll(spec.WorkDir, 0o755)
	}
	switch runtime.GOOS {
	case "linux":
		return installSystemdService(spec, stdout)
	case "windows":
		return installWindowsService(spec, stdout)
	default:
		return fmt.Errorf("service management is not supported on %s", runtime.GOOS)
	}
}

func cmdServiceSimple(action string, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printServiceUsage(stdout)
		return nil
	}
	role, err := parseServiceRole(args[0])
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("service "+action, flag.ContinueOnError)
	fs.SetOutput(stderr)
	system := fs.Bool("system", false, "Target system-wide systemd service (Linux)")
	dataDir := fs.String("data-dir", defaultDataDir(), "Service data directory (Windows uninstall)")
	fs.StringVar(dataDir, "d", defaultDataDir(), "Shorthand for --data-dir")
	follow := fs.Bool("f", false, "Follow logs (logs only)")
	lines := fs.Int("n", 100, "Number of log lines (logs only)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}

	if action == "logs" {
		if runtime.GOOS != "linux" {
			return fmt.Errorf("service logs is only supported on Linux (journalctl)")
		}
		jargs := []string{"-u", systemdUnitName(role), "-n", fmt.Sprint(*lines), "--no-pager"}
		if !*system {
			jargs = append([]string{"--user"}, jargs...)
		}
		if *follow {
			jargs = append(jargs, "-f")
		}
		cmd := exec.Command("journalctl", jargs...)
		cmd.Stdout, cmd.Stderr, cmd.Stdin = stdout, stderr, os.Stdin
		return cmd.Run()
	}

	switch runtime.GOOS {
	case "linux":
		switch action {
		case "start", "stop":
			unitName := systemdUnitName(role)
			if _, err := runSystemctl(*system, action, unitName); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "%s %s\n", map[string]string{"start": "Started", "stop": "Stopped"}[action], unitName)
			return nil
		case "uninstall":
			return uninstallSystemdService(role, *system, stdout)
		default:
			return restartSystemdService(role, *system, stdout)
		}
	case "windows":
		switch action {
		case "start", "stop":
			return startStopWindowsService(role, action, stdout)
		case "uninstall":
			return uninstallWindowsService(role, *dataDir, stdout)
		default:
			return restartWindowsService(role, stdout)
		}
	default:
		return fmt.Errorf("service management is not supported on %s", runtime.GOOS)
	}
}

func cmdServiceStatus(args []string, stdout, stderr io.Writer) error {
	roles := []string{"server", "worker"}
	flagArgs := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		role, err := parseServiceRole(args[0])
		if err != nil {
			return err
		}
		roles = []string{role}
		flagArgs = args[1:]
	}
	fs := flag.NewFlagSet("service status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	system := fs.Bool("system", false, "Target system-wide systemd service (Linux)")
	if err := fs.Parse(flagArgs); err != nil {
		return err
	}
	for _, role := range roles {
		switch runtime.GOOS {
		case "linux":
			if err := statusSystemdService(role, *system, stdout); err != nil {
				return err
			}
		case "windows":
			if err := statusWindowsService(role, stdout); err != nil {
				return err
			}
		default:
			return fmt.Errorf("service management is not supported on %s", runtime.GOOS)
		}
	}
	return nil
}

// --- Linux (systemd) ---

func systemdUnitName(role string) string { return fmt.Sprintf("tarmac-%s.service", role) }

func systemdPaths(role string, system bool) (unitPath, envPath string, err error) {
	if system {
		return filepath.Join("/etc/systemd/system", systemdUnitName(role)),
			filepath.Join("/etc/tarmac", role+".env"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", "", fmt.Errorf("cannot determine home directory: %w", err)
	}
	return filepath.Join(home, ".config", "systemd", "user", systemdUnitName(role)),
		filepath.Join(home, ".config", "tarmac", role+".env"), nil
}

func renderSystemdUnit(spec *serviceSpec, envPath string) string {
	var b strings.Builder
	desc := "Tarmac Controller & Web UI"
	if spec.Role == "worker" {
		desc = "Tarmac Worker Daemon"
	}
	b.WriteString("[Unit]\nDescription=" + desc + "\nAfter=network-online.target\nWants=network-online.target\n\n[Service]\nType=simple\n")
	if envPath != "" && len(spec.Env) > 0 {
		b.WriteString("EnvironmentFile=" + envPath + "\n")
	}
	if spec.WorkDir != "" {
		b.WriteString("WorkingDirectory=" + spec.WorkDir + "\n")
	}
	execParts := make([]string, 0, 1+len(spec.Args))
	execParts = append(execParts, quoteSystemdArg(spec.ExePath))
	for _, a := range spec.Args {
		execParts = append(execParts, quoteSystemdArg(a))
	}
	b.WriteString("ExecStart=" + strings.Join(execParts, " ") + "\n")
	if spec.Role == "server" {
		b.WriteString("KillMode=process\n")
	}
	b.WriteString("Restart=on-failure\nRestartSec=3\n\n[Install]\n")
	if spec.System {
		b.WriteString("WantedBy=multi-user.target\n")
	} else {
		b.WriteString("WantedBy=default.target\n")
	}
	return b.String()
}

func quoteSystemdArg(s string) string {
	if s == "" || strings.ContainsAny(s, " \t\"'\\") {
		escaped := strings.ReplaceAll(s, "\\", "\\\\")
		escaped = strings.ReplaceAll(escaped, "\"", "\\\"")
		return "\"" + escaped + "\""
	}
	return s
}

func renderEnvFile(env map[string]string) string {
	var b strings.Builder
	for k, v := range env {
		b.WriteString(k + "=" + v + "\n")
	}
	return b.String()
}

func runSystemctl(system bool, args ...string) (string, error) {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return "", fmt.Errorf("systemctl not found (on WSL2, enable systemd=true in /etc/wsl.conf)")
	}
	full := args
	if !system {
		full = append([]string{"--user"}, args...)
	}
	out, err := exec.Command("systemctl", full...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return "", err
		}
		return msg, fmt.Errorf("systemctl %s: %s", strings.Join(full, " "), msg)
	}
	return strings.TrimSpace(string(out)), nil
}

func installSystemdService(spec *serviceSpec, stdout io.Writer) error {
	unitPath, envPath, err := systemdPaths(spec.Role, spec.System)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(unitPath), 0o755); err != nil {
		return fmt.Errorf("create systemd dir: %w", err)
	}
	if len(spec.Env) > 0 {
		if err := os.MkdirAll(filepath.Dir(envPath), 0o700); err != nil {
			return fmt.Errorf("create env dir: %w", err)
		}
		if err := os.WriteFile(envPath, []byte(renderEnvFile(spec.Env)), 0o600); err != nil {
			return fmt.Errorf("write env file %s: %w", envPath, err)
		}
	}
	if err := os.WriteFile(unitPath, []byte(renderSystemdUnit(spec, envPath)), 0o644); err != nil {
		return fmt.Errorf("write unit file %s: %w", unitPath, err)
	}
	unitName := systemdUnitName(spec.Role)
	if _, err := runSystemctl(spec.System, "daemon-reload"); err != nil {
		return err
	}
	if _, err := runSystemctl(spec.System, "enable", "--now", unitName); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Installed and started %s (%s)\n", unitName, unitPath)
	return nil
}

func uninstallSystemdService(role string, system bool, stdout io.Writer) error {
	unitPath, envPath, err := systemdPaths(role, system)
	if err != nil {
		return err
	}
	unitName := systemdUnitName(role)
	_, _ = runSystemctl(system, "disable", "--now", unitName)
	_ = os.Remove(unitPath)
	_ = os.Remove(envPath)
	_, _ = runSystemctl(system, "daemon-reload")
	fmt.Fprintf(stdout, "Uninstalled %s\n", unitName)
	return nil
}

func restartSystemdService(role string, system bool, stdout io.Writer) error {
	unitName := systemdUnitName(role)
	if _, err := runSystemctl(system, "restart", unitName); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Restarted %s\n", unitName)
	return nil
}

func statusSystemdService(role string, system bool, stdout io.Writer) error {
	unitName := systemdUnitName(role)
	out, err := runSystemctl(system, "is-active", unitName)
	if err != nil {
		if out == "" {
			out = "inactive"
		}
		fmt.Fprintf(stdout, "%s: %s\n", unitName, out)
		return nil
	}
	fmt.Fprintf(stdout, "%s: %s\n", unitName, out)
	return nil
}

// --- Windows (Task Scheduler / schtasks) ---

func windowsTaskName(role string) string {
	if role == "worker" {
		return "TarmacWorker"
	}
	return "TarmacServer"
}

func installWindowsService(spec *serviceSpec, stdout io.Writer) error {
	taskName := windowsTaskName(spec.Role)
	scriptDir := spec.WorkDir
	if scriptDir == "" {
		scriptDir = defaultDataDir()
	}
	if err := os.MkdirAll(scriptDir, 0o755); err != nil {
		return err
	}
	scriptPath := filepath.Join(scriptDir, fmt.Sprintf("run-%s.cmd", spec.Role))
	var b strings.Builder
	b.WriteString("@echo off\r\n")
	for k, v := range spec.Env {
		b.WriteString(fmt.Sprintf("set \"%s=%s\"\r\n", k, escapeCmdValue(v)))
	}
	parts := make([]string, 0, 1+len(spec.Args))
	parts = append(parts, `"`+spec.ExePath+`"`)
	for _, a := range spec.Args {
		parts = append(parts, `"`+a+`"`)
	}
	b.WriteString(strings.Join(parts, " ") + "\r\n")
	if err := os.WriteFile(scriptPath, []byte(b.String()), 0o600); err != nil {
		return err
	}
	if out, err := exec.Command("schtasks", "/Create", "/F", "/SC", "ONLOGON", "/TN", taskName, "/TR", `"`+scriptPath+`"`).CombinedOutput(); err != nil {
		return fmt.Errorf("schtasks create: %s", strings.TrimSpace(string(out)))
	}
	_ = exec.Command("schtasks", "/Run", "/TN", taskName).Run()
	fmt.Fprintf(stdout, "Installed and started Windows task %s (%s)\n", taskName, scriptPath)
	return nil
}

func uninstallWindowsService(role, dataDir string, stdout io.Writer) error {
	taskName := windowsTaskName(role)
	_ = exec.Command("schtasks", "/End", "/TN", taskName).Run()
	if out, err := exec.Command("schtasks", "/Delete", "/F", "/TN", taskName).CombinedOutput(); err != nil {
		return fmt.Errorf("schtasks delete: %s", strings.TrimSpace(string(out)))
	}
	if dataDir != "" {
		_ = os.Remove(filepath.Join(dataDir, fmt.Sprintf("run-%s.cmd", role)))
	}
	_ = os.Remove(filepath.Join(defaultDataDir(), fmt.Sprintf("run-%s.cmd", role)))
	fmt.Fprintf(stdout, "Uninstalled Windows task %s\n", taskName)
	return nil
}

func escapeCmdValue(v string) string {
	return strings.NewReplacer("%", "%%", "^", "^^", "&", "^&", "|", "^|", "<", "^<", ">", "^>", "\"", "^\"").Replace(v)
}

func restartWindowsService(role string, stdout io.Writer) error {
	taskName := windowsTaskName(role)
	_ = exec.Command("schtasks", "/End", "/TN", taskName).Run()
	if out, err := exec.Command("schtasks", "/Run", "/TN", taskName).CombinedOutput(); err != nil {
		return fmt.Errorf("schtasks run: %s", strings.TrimSpace(string(out)))
	}
	fmt.Fprintf(stdout, "Restarted Windows task %s\n", taskName)
	return nil
}

func startStopWindowsService(role, action string, stdout io.Writer) error {
	taskName := windowsTaskName(role)
	flag := "/Run"
	verb := "Started"
	if action == "stop" {
		flag, verb = "/End", "Stopped"
	}
	if out, err := exec.Command("schtasks", flag, "/TN", taskName).CombinedOutput(); err != nil {
		return fmt.Errorf("schtasks %s: %s", action, strings.TrimSpace(string(out)))
	}
	fmt.Fprintf(stdout, "%s Windows task %s\n", verb, taskName)
	return nil
}

func statusWindowsService(role string, stdout io.Writer) error {
	taskName := windowsTaskName(role)
	out, err := exec.Command("schtasks", "/Query", "/TN", taskName, "/FO", "LIST").CombinedOutput()
	if err != nil {
		fmt.Fprintf(stdout, "%s: not installed\n", taskName)
		return nil
	}
	state := "installed"
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "Status:") {
			state = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "Status:"))
			break
		}
	}
	fmt.Fprintf(stdout, "%s: %s\n", taskName, state)
	return nil
}

func detectInstalledServices() []string {
	var hints []string
	roles := []string{"server", "worker"}
	switch runtime.GOOS {
	case "linux":
		for _, role := range roles {
			if unitPath, _, err := systemdPaths(role, false); err == nil {
				if _, statErr := os.Stat(unitPath); statErr == nil {
					hints = append(hints, "tarmac service restart "+role)
				}
			}
			if unitPath, _, err := systemdPaths(role, true); err == nil {
				if _, statErr := os.Stat(unitPath); statErr == nil {
					hints = append(hints, "sudo tarmac service restart "+role+" --system")
				}
			}
		}
	case "windows":
		for _, role := range roles {
			if err := exec.Command("schtasks", "/Query", "/TN", windowsTaskName(role)).Run(); err == nil {
				hints = append(hints, "tarmac service restart "+role)
			}
		}
	}
	return hints
}
