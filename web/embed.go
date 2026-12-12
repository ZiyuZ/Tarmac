package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var distFS embed.FS

// Handler returns an http.Handler serving static files from web/dist with SPA fallback to index.html.
func Handler() http.Handler {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return http.NotFoundHandler()
	}
	return staticHandler(sub)
}

func staticHandler(sub fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(sub))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if clean == "" || clean == "." {
			clean = "index.html"
		}

		// A launch must always resolve the current bundle and service worker.
		// Only Vite's content-hashed build artifacts are immutable.
		w.Header().Set("Cache-Control", "no-store")
		if info, err := fs.Stat(sub, clean); err == nil && !info.IsDir() {
			switch {
			case strings.HasPrefix(clean, "assets/"):
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			case clean == "manifest.webmanifest":
				w.Header().Set("Content-Type", "application/manifest+json")
			case clean == "sw.js":
				w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			}
			fileServer.ServeHTTP(w, r)
			return
		}

		// Missing chunks after an upgrade must not masquerade as HTML.
		if strings.HasPrefix(clean, "api/") || strings.HasPrefix(clean, "assets/") || path.Ext(clean) != "" {
			http.NotFound(w, r)
			return
		}

		// SPA fallback to index.html.
		data, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(data)
	})
}
