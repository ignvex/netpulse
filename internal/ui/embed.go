package ui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var embeddedDist embed.FS

var knownSPARoutes = map[string]struct{}{
	"/":     {},
	"/dns":  {},
	"/tls":  {},
	"/ping": {},
}

var fallbackIndexHTML = []byte("<!doctype html><html lang=\"zh-CN\"><head><meta charset=\"utf-8\"><title>NetPulse</title></head><body><div id=\"app\">NetPulse UI bundle not built; run scripts/package.sh.</div></body></html>\n")

// NewHandler creates an embedded static & SPA handler that returns genuine HTTP 404
// status codes on unknown routes while still serving the SPA shell for custom 404 rendering.
func NewHandler() (http.Handler, error) {
	sub, err := fs.Sub(embeddedDist, "dist")
	if err != nil {
		return nil, err
	}

	indexBytes, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		indexBytes = fallbackIndexHTML
	}

	assetSet := make(map[string]struct{}, 16)
	_ = fs.WalkDir(sub, ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return nil
		}
		assetSet["/"+p] = struct{}{}
		return nil
	})

	fileServer := http.FileServer(http.FS(sub))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}

		cleanPath := path.Clean("/" + r.URL.Path)

		// 1. Known SPA routes -> HTTP 200 + index.html
		if _, isSPA := knownSPARoutes[cleanPath]; isSPA {
			serveHTMLShell(w, r, http.StatusOK, indexBytes)
			return
		}

		// 2. Exact static asset in embedded dist/ -> immutable cache for hashed /assets/*
		if _, isAsset := assetSet[cleanPath]; isAsset && cleanPath != "/index.html" {
			if strings.HasPrefix(cleanPath, "/assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "public, max-age=3600")
			}
			fileServer.ServeHTTP(w, r)
			return
		}

		// 3. Unknown route -> genuine HTTP 404 status with SPA shell so client router displays custom 404 view
		serveHTMLShell(w, r, http.StatusNotFound, indexBytes)
	}), nil
}

func serveHTMLShell(w http.ResponseWriter, r *http.Request, status int, htmlBytes []byte) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	w.WriteHeader(status)
	if r.Method == http.MethodGet {
		_, _ = w.Write(htmlBytes)
	}
}
