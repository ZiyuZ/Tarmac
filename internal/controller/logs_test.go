package controller

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func offlineLogURL(t *testing.T, content string) string {
	t.Helper()
	env := setupTestController(t)
	dir := t.TempDir()
	job := &model.Job{ID: "offline", BatchID: "test", Name: "offline", Command: []string{"true"}, OutputDir: dir, Status: model.JobStatusSucceeded, ExecutionID: "executed", ExitCode: new(int)}
	ctx := context.Background()
	if err := env.store.CreateBatch(ctx, &model.Batch{ID: job.BatchID}); err != nil {
		t.Fatal(err)
	}
	if err := env.store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "output.log"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return env.baseURL + "/api/jobs/" + job.ID + "/logs"
}

func TestLocalLogStreamSpansMultipleUTF8Pages(t *testing.T) {
	content := strings.Repeat("a", 65535) + "日志" + strings.Repeat("😀", 20000)
	code, body := doJSONReq(t, "GET", offlineLogURL(t, content)+"?follow=1", nil)
	if code != 200 {
		t.Fatalf("HTTP %d: %s", code, body)
	}
	var actual strings.Builder
	for _, event := range strings.Split(string(body), "\n\n") {
		if data, ok := strings.CutPrefix(event, "event: log\ndata: "); ok {
			var page model.WorkerLogsResponse
			if err := json.Unmarshal([]byte(data), &page); err != nil {
				t.Fatal(err)
			}
			actual.WriteString(page.Data)
			if int64(actual.Len()) != page.NextOffset {
				t.Fatal("invalid byte offset")
			}
		}
	}
	if actual.String() != content || !strings.HasSuffix(string(body), "event: eof\ndata: {}\n\n") {
		t.Fatalf("incomplete stream, received %d of %d bytes", actual.Len(), len(content))
	}
}

func TestOfflineLogQuery(t *testing.T) {
	const last = "{\"tarmac_log\":1,\"logger\":\"train\",\"level\":\"ERROR\",\"message\":\"last\"}\n"
	content := "ERROR first\n" + last + "ERROR third\n"
	endpoint := offlineLogURL(t, content)
	code, body := doJSONReq(t, "GET", endpoint+"?tail=1&logger=train&level=ERROR", nil)
	var page model.WorkerLogsResponse
	if code != 200 || json.Unmarshal(body, &page) != nil || page.Data != last || !page.EOF || page.NextOffset != int64(len(content)) {
		t.Fatalf("HTTP %d: %s", code, body)
	}
	for _, bad := range []string{"tail=-1", "tail=invalid", "offset=-10"} {
		if code, _ := doJSONReq(t, "GET", endpoint+"?"+bad, nil); code != 400 {
			t.Fatalf("%s: HTTP %d", bad, code)
		}
	}
}
