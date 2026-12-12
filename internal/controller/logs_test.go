package controller

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestLocalLogStreamSpansMultipleUTF8Pages(t *testing.T) {
	dir := t.TempDir()
	job := &model.Job{ID: "offline", OutputDir: dir, Status: model.JobStatusSucceeded}
	content := strings.Repeat("a", 65535) + "日志" + strings.Repeat("😀", 20000)
	if err := os.WriteFile(filepath.Join(dir, "output.log"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &Controller{cfg: Config{DataDir: dir}}
	w := httptest.NewRecorder()
	c.emitLocalLogsSSE(w, w, job, 0)
	var actual strings.Builder
	for _, event := range strings.Split(w.Body.String(), "\n\n") {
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
	if actual.String() != content || !strings.HasSuffix(w.Body.String(), "event: eof\ndata: {}\n\n") {
		t.Fatalf("incomplete stream, received %d of %d bytes", actual.Len(), len(content))
	}
}
