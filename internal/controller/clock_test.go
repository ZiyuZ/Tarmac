package controller

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestJSONResponsesExposeControllerTime(t *testing.T) {
	start := time.Now().UnixMilli()
	response := httptest.NewRecorder()
	writeJSON(response, http.StatusOK, []int{})
	ms, err := strconv.ParseInt(response.Header().Get("Tarmac-Time"), 10, 64)
	if err != nil || ms < start || ms > time.Now().UnixMilli() || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("invalid clock metadata: %v", response.Header())
	}
}
