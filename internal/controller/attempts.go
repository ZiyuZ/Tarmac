package controller

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

type attemptInfo struct {
	model.JobAttempt
	LogAvailable bool `json:"log_available"`
}

// The final log stays at the job path until the next claim. Older archives
// may have a log but no recorded outcome. Don't infer one from a later run.
func (c *Controller) attemptLogs(job *model.Job) (map[int]string, error) {
	path := c.logPath(job.ID)
	dir := filepath.Dir(path)
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	paths := make(map[int]string)
	if job.ExecutionID == "" && job.Attempt > 0 {
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
			paths[job.Attempt] = path
		}
	}
	prefix := job.ID + ".attempt-"
	for _, entry := range entries {
		suffix, ok := strings.CutPrefix(entry.Name(), prefix)
		if !ok || !entry.IsDir() {
			continue
		}
		value, _, ok := strings.Cut(suffix, "-")
		n, err := strconv.Atoi(value)
		if !ok || err != nil || n < 1 || n > job.Attempt || (n == job.Attempt && job.ExecutionID != "") {
			continue
		}
		file := filepath.Join(dir, entry.Name(), filepath.Base(path))
		if info, err := os.Lstat(file); err == nil && info.Mode().IsRegular() {
			if _, exists := paths[n]; exists {
				return nil, errors.New("ambiguous execution log")
			}
			paths[n] = file
		}
	}
	return paths, nil
}

func (c *Controller) handleJobAttempts(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	lock := c.dispatchLock(id)
	lock.Lock()
	defer lock.Unlock()
	job, err := c.store.GetJob(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	attempts, err := c.store.ListJobAttempts(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	paths, err := c.attemptLogs(job)
	if err != nil {
		writeErr(w, err)
		return
	}
	result := make([]attemptInfo, 0, len(attempts))
	for _, a := range attempts {
		available := paths[a.Attempt] != ""
		if a.Attempt == job.Attempt && job.ExecutionID != "" {
			st, err := os.Stat(c.logPath(id))
			available = err == nil && st.Mode().IsRegular()
		}
		result = append(result, attemptInfo{a, available})
		delete(paths, a.Attempt)
	}
	for n := range paths {
		result = append(result, attemptInfo{model.JobAttempt{Attempt: n}, true})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Attempt > result[j].Attempt })
	writeJSON(w, http.StatusOK, result)
}

// Hold the same lock as claimJob until Open so a queued retry cannot
// move the file between lookup and open. Paging needs no lock.
func (c *Controller) openAttemptLog(r *http.Request, n int) (*os.File, error) {
	id := r.PathValue("id")
	lock := c.dispatchLock(id)
	lock.Lock()
	defer lock.Unlock()
	job, err := c.store.GetJob(r.Context(), id)
	if err != nil {
		return nil, err
	}
	paths, err := c.attemptLogs(job)
	if err != nil {
		return nil, err
	}
	path := paths[n]
	if path == "" {
		return nil, model.ErrNotFound
	}
	return os.Open(path)
}
