package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestPurgeRequiresExplicitTargetsAndConfirmation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.RequestURI)
	}))
	defer server.Close()
	for _, args := range [][]string{
		{}, {"--yes"}, {"batch"}, {"--archived"}, {"batch", "--archived", "--yes"},
		{"batch", "--dry-run", "--yes"}, {"batch", "batch", "--yes"}, {"--dry-run", ""},
	} {
		var out, stderr bytes.Buffer
		code := Run(append([]string{"-a", server.URL, "purge"}, args...), &out, &stderr)
		if code == 0 || out.Len() > 0 || stderr.Len() == 0 {
			t.Errorf("purge %q returned %d, out=%q stderr=%q", args, code, out.String(), stderr.String())
		}
	}
}

func TestPurgePreviewsAndPinsSelection(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		answer string
		fail   bool
		commit bool
	}{
		{"dry run", []string{"a", "b", "--dry-run"}, "", false, false},
		{"explicit", []string{"a", "--yes", "b"}, "", false, true},
		{"empty answer", []string{"--archived"}, "\n", true, false},
		{"declined", []string{"--archived"}, "no\n", true, false},
		{"confirmed", []string{"--archived"}, "yes\n", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var listed, previewed, committed atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" && r.RequestURI == "/api/batches?archived=1" && !listed.Swap(true) {
					fmt.Fprint(w, `[{"id":"a","archived":true},{"id":"b","archived":true}]`)
					return
				}
				var req model.PurgeRequest
				if r.Method != "POST" || r.RequestURI != "/api/batches/purge" || json.NewDecoder(r.Body).Decode(&req) != nil || !slices.Equal(req.IDs, []string{"a", "b"}) {
					t.Errorf("unexpected %s %s %+v", r.Method, r.RequestURI, req)
					http.Error(w, "bad request", 400)
					return
				}
				if req.DryRun {
					if previewed.Swap(true) || len(req.Tokens) > 0 {
						t.Error("duplicate or invalid preview")
					}
					fmt.Fprint(w, `{"batches":[{"id":"b","bytes":1024,"status":"preview","token":"b1"},{"id":"a","bytes":1024,"status":"preview","token":"a1"}]}`)
					return
				}
				if !previewed.Load() || committed.Swap(true) || req.Tokens["a"] != "a1" || req.Tokens["b"] != "b1" {
					t.Errorf("unexpected commit %+v", req)
				}
				fmt.Fprint(w, `{"batches":[{"id":"a","status":"deleted"},{"id":"b","status":"deleted"}]}`)
			}))
			defer server.Close()
			var out, stderr bytes.Buffer
			err := runPurge(append(tc.args, "-a", server.URL), strings.NewReader(tc.answer), &out, &stderr)
			if (err != nil) != tc.fail || !previewed.Load() || committed.Load() != tc.commit || listed.Load() != slices.Contains(tc.args, "--archived") {
				t.Fatalf("err=%v, out=%q, stderr=%q", err, out.String(), stderr.String())
			}
			if tc.answer != "" && (!strings.Contains(stderr.String(), "2 KB") || !strings.Contains(stderr.String(), "Type yes")) {
				t.Errorf("missing confirmation preview: %s", stderr.String())
			}
			if !tc.fail && !json.Valid(out.Bytes()) {
				t.Errorf("invalid JSON: %s", out.String())
			}
		})
	}
}

func TestPurgeIncompleteAndBlocked(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req model.PurgeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if req.DryRun {
			fmt.Fprint(w, `{"batches":[{"id":"a","status":"preview","token":"a1","error":"offline"},{"id":"b","status":"blocked","error":"active"}]}`)
			return
		}
		if len(req.Tokens) != 1 || req.Tokens["a"] != "a1" {
			t.Errorf("unexpected confirmation %+v", req)
		}
		fmt.Fprint(w, `{"batches":[{"id":"a","status":"pending","error":"offline"},{"id":"b","status":"blocked","error":"active"}]}`)
	}))
	defer server.Close()
	for _, text := range []bool{false, true} {
		var out bytes.Buffer
		if Run([]string{"purge", "-a", server.URL, "a", "b", "--yes", fmt.Sprintf("--text=%t", text)}, &out, io.Discard) == 0 {
			t.Fatal("partial cleanup succeeded")
		}
		if json.Valid(out.Bytes()) == text || !strings.Contains(out.String(), "pending") || !strings.Contains(out.String(), "blocked") || !strings.Contains(out.String(), "offline") {
			t.Fatalf("lost per-batch errors: %s", out.String())
		}
	}
}

func TestPurgeRejectsIncompletePreview(t *testing.T) {
	for _, response := range []string{`{}`, `{"batches":[{"id":"a","status":"preview"}]}`, `{"batches":[{"id":"b","status":"preview","token":"b1"}]}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req model.PurgeRequest
			if json.NewDecoder(r.Body).Decode(&req) != nil || !req.DryRun {
				t.Error("committed after invalid preview")
			}
			fmt.Fprint(w, response)
		}))
		if Run([]string{"purge", "-a", server.URL, "a", "--yes"}, io.Discard, io.Discard) == 0 {
			t.Error("incomplete preview accepted")
		}
		server.Close()
	}
}
