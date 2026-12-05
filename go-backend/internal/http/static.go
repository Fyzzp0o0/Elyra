package httpserver

import (
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// staticHandler serves the built frontend (Vite/React SPA) with the same
// cache policy nginx used to apply, so the panel can run PFG-style: one
// process owns TLS and the static files, no reverse proxy required.
func staticHandler(webDir string) http.Handler {
	root := filepath.Clean(webDir)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		upath := r.URL.Path
		if upath == "" || upath[0] != '/' {
			upath = "/"
		}
		// Clean the path and keep it inside the web root.
		clean := filepath.Clean("/" + upath)
		full := filepath.Join(root, clean)
		rel, err := filepath.Rel(root, full)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			http.NotFound(w, r)
			return
		}

		if info, err := os.Stat(full); err == nil && !info.IsDir() {
			serveFileWithPolicy(w, r, full, info)
			return
		}
		// SPA fallback: unknown routes serve the app shell.
		index := filepath.Join(root, "index.html")
		if info, err := os.Stat(index); err == nil {
			serveFileWithPolicy(w, r, index, info)
			return
		}
		http.NotFound(w, r)
	})
}

// noCacheFiles are entries that must never be cached (PWA lifecycle).
var noCacheFiles = map[string]bool{
	"sw.js":                true,
	"service-worker.js":    true,
	"manifest.webmanifest": true,
	"index.html":           true,
}

// immutableExts get long-lived public caching (Vite emits hashed filenames).
func hasImmutableExt(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".js", ".css", ".png", ".jpg", ".jpeg", ".gif", ".ico", ".svg", ".webp", ".woff", ".woff2":
		return true
	}
	return false
}

func serveFileWithPolicy(w http.ResponseWriter, r *http.Request, full string, info os.FileInfo) {
	base := filepath.Base(full)
	ext := strings.ToLower(filepath.Ext(base))
	h := w.Header()
	switch {
	case noCacheFiles[base] || strings.HasPrefix(base, "workbox-"):
		h.Set("Cache-Control", "no-cache, no-store, must-revalidate")
		h.Set("Pragma", "no-cache")
		h.Set("Expires", "0")
	case ext == ".html" || ext == ".htm":
		h.Set("Cache-Control", "no-cache, no-store, must-revalidate")
		h.Set("Pragma", "no-cache")
		h.Set("Expires", "0")
	case hasImmutableExt(base):
		h.Set("Cache-Control", "public, max-age=2592000, immutable")
		h.Set("Expires", time.Now().Add(30*24*time.Hour).UTC().Format(http.TimeFormat))
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		h.Set("Content-Type", ct)
	}
	http.ServeContent(w, r, base, info.ModTime(), fileAt(full))
}

func fileAt(path string) *os.File {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	return f
}
