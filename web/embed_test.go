package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestDashboardAssets(t *testing.T) {
	h := staticHandler(fstest.MapFS{
		"index.html":           {Data: []byte("<html>Tarmac</html>")},
		"sw.js":                {Data: []byte("// worker")},
		"manifest.webmanifest": {Data: []byte("{}")},
		"assets/index-abc.js":  {Data: []byte("// content hashed")},
	})
	for _, tc := range []struct {
		url       string
		status    int
		mime      string
		immutable bool
	}{
		{"/", 200, "text/html", false},
		{"/jobs", 200, "text/html", false},
		{"/sw.js", 200, "text/javascript", false},
		{"/manifest.webmanifest", 200, "application/manifest+json", false},
		{"/assets/index-abc.js", 200, "", true},
		{"/assets/removed.js", 404, "", false},
		{"/api/missing", 404, "", false},
	} {
		t.Run(tc.url, func(t *testing.T) {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.url, nil))
			if w.Code != tc.status || !strings.HasPrefix(w.Header().Get("Content-Type"), tc.mime) {
				t.Fatalf("response: %d %v", w.Code, w.Header())
			}
			cache := w.Header().Get("Cache-Control")
			if tc.immutable && !strings.Contains(cache, "immutable") || !tc.immutable && cache != "no-store" {
				t.Fatalf("unexpected cache policy %q", cache)
			}
		})
	}
}
