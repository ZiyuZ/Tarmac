package worker

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/python"
)

// Only an explicit per-job request materializes the SDK. Each attempt gets
// its own import path so no other job sees a modified module or bytecode.
func preparePython() (string, error) {
	dir, err := os.MkdirTemp("", "tarmac-python-*")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, python.Filename), []byte(python.Module), 0600); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

func (ex *execution) cleanupPython() {
	if ex.pythonDir != "" {
		_ = os.RemoveAll(ex.pythonDir)
	}
}

func (s *Server) prepareTmpDir(owner string) (string, error) {
	base := s.cfg.DataDir
	if owner != "" {
		base = filepath.Join(base, "owners", owner)
	}
	root := filepath.Join(base, "tmp")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	return os.MkdirTemp(root, "exec-*")
}

func (ex *execution) cleanupTmp() {
	if ex.tmpDir != "" {
		_ = os.RemoveAll(ex.tmpDir)
	}
}

func randomReportToken() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("crypto/rand failed: %v", err))
	}
	return hex.EncodeToString(b[:])
}

func buildEnv(req model.WorkerExecRequest, listenAddr, pythonDir, tmpDir, reportToken string) []string {
	envMap := make(map[string]string)
	for _, entry := range os.Environ() {
		if k, v, ok := strings.Cut(entry, "="); ok {
			envMap[k] = v
		}
	}

	// Default PYTHONUNBUFFERED=1 (user env can override).
	envMap["PYTHONUNBUFFERED"] = "1"
	for k, v := range req.Env {
		envMap[k] = v
	}

	if pythonDir != "" {
		path := envMap["PYTHONPATH"]
		if path != "" {
			path += string(os.PathListSeparator)
		}
		envMap["PYTHONPATH"] = path + pythonDir
	}

	// Tarmac-managed GPU & protocol variables.
	envMap["CUDA_DEVICE_ORDER"] = "PCI_BUS_ID"
	if len(req.GPUs) == 0 {
		envMap["CUDA_VISIBLE_DEVICES"] = ""
	} else {
		envMap["CUDA_VISIBLE_DEVICES"] = strings.Join(req.GPUs, ",")
	}
	envMap["TARMAC_JOB_ID"] = req.JobID
	envMap["TARMAC_JOB_NAME"] = req.JobName
	envMap["TARMAC_BATCH_ID"] = req.BatchID
	envMap["TARMAC_EXECUTION_ID"] = req.ExecutionID
	if req.Attempt > 0 {
		envMap["TARMAC_ATTEMPT"] = strconv.Itoa(req.Attempt)
	}
	if req.NodeID != "" {
		envMap["TARMAC_NODE_ID"] = req.NodeID
	}
	if req.Project != "" {
		envMap["TARMAC_PROJECT"] = req.Project
	}
	envMap["TARMAC_GPUS"] = strconv.Itoa(len(req.GPUs))
	envMap["TARMAC_OUTPUT_DIR"] = req.OutputDir
	envMap["TARMAC_ARTIFACTS_DIR"] = req.ArtifactsDir
	if len(req.DepOutputs) > 0 {
		if data, err := json.Marshal(req.DepOutputs); err == nil {
			envMap["TARMAC_DEPS"] = string(data)
		}
	}
	if tmpDir != "" {
		envMap["TARMAC_TMPDIR"] = tmpDir
	}
	envMap["TARMAC_REPORT_DIGITS"] = strconv.Itoa(req.ReportSignificantDigits)
	// Jobs run on this host. A wildcard bind address is not a portable HTTP destination.
	if host, port, err := net.SplitHostPort(listenAddr); err == nil {
		if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
			host = "::1"
			if ip.To4() != nil {
				host = "127.0.0.1"
			}
			listenAddr = net.JoinHostPort(host, port)
		}
	}
	reportURL := fmt.Sprintf("http://%s/report/%s", listenAddr, req.ExecutionID)
	if reportToken != "" {
		reportURL += "?token=" + reportToken
	}
	envMap["TARMAC_REPORT_URL"] = reportURL
	envMap["TARMAC_REPORT_BATCH"] = "1"

	out := make([]string, 0, len(envMap))
	for k, v := range envMap {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}
