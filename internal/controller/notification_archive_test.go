package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func TestNotificationArchiveAPI(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	server := httptest.NewServer(New(Config{}, st, nil, nil, nil).Handler())
	defer server.Close()
	url := server.URL + "/api/notifications"
	for _, id := range []string{"one", "two"} {
		if err := st.CreateBatch(t.Context(), &model.Batch{ID: id}); err != nil {
			t.Fatal(err)
		}
	}
	insert := func(batch string, status string) int64 {
		t.Helper()
		log := &model.NotificationLog{BatchID: batch, EventType: "job_done", Status: status, Payload: "test"}
		if err := st.InsertNotificationLog(t.Context(), log); err != nil {
			t.Fatal(err)
		}
		return log.ID
	}
	check := func(query string, ids ...int64) {
		t.Helper()
		code, data := doJSONReq(t, "GET", url+query, nil)
		var logs []model.NotificationLog
		if code != http.StatusOK || json.Unmarshal(data, &logs) != nil || logs == nil {
			t.Fatalf("GET %s: %d %s", query, code, data)
		}
		got := make([]int64, len(logs))
		for i, l := range logs {
			if l.Payload != "test" {
				t.Fatalf("missing notification payload: %+v", l)
			}
			got[i] = l.ID
		}
		if !slices.Equal(got, ids) {
			t.Fatalf("GET %s: got %v, want %v", query, got, ids)
		}
	}
	put := func(archived bool, want int, ids ...int64) {
		t.Helper()
		code, data := doJSONReq(t, "PUT", url+"/archive", map[string]any{"ids": ids, "archived": archived})
		var result map[string]int
		if code != http.StatusOK || json.Unmarshal(data, &result) != nil || result["count"] != want {
			t.Fatalf("archive %v: %d %s", ids, code, data)
		}
	}
	check("") // An empty list must be encoded as [] rather than null.
	a, b, c := insert("one", "sent"), insert("two", "failed"), insert("one", "sent")
	check("?limit=1", c)
	check("?archived=false&limit=2", c, b)
	// An incoming delivery must stay visible if it wasn't in the selected page.
	d := insert("two", "sent")
	put(true, 2, b, c, b)
	put(true, 0, b, c)
	check("?archived=false", d, a)
	check("?archived=true", c, b)
	check("?batch_id=one", c, a)
	check("?batch_id=one&archived=false", a)
	check("?archived=true&before_id="+strconv.FormatInt(c, 10), b)
	check("?archived=true&limit=1", c)
	put(false, 1, b)
	put(false, 1, c)
	check("?archived=true")
	for _, query := range []string{"?archived=maybe", "?limit=0", "?before_id=-1"} {
		if code, _ := doJSONReq(t, "GET", url+query, nil); code != http.StatusBadRequest {
			t.Errorf("invalid query %s: %d", query, code)
		}
	}
	for _, body := range []map[string]any{
		{"ids": []int64{a}}, {"archived": true}, {"ids": []int64{}, "archived": true}, {"ids": []int64{a, 0}, "archived": true},
	} {
		if code, _ := doJSONReq(t, "PUT", url+"/archive", body); code != http.StatusBadRequest {
			t.Errorf("invalid body %v: %d", body, code)
		}
	}
	check("?archived=false", d, c, b, a)
}
