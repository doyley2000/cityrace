package httpx

import (
	"bytes"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

// SPA serves a built single-page app (the Web Admin) from fsys: real files as
// they are, and index.html for every other path so client-side routes survive
// a reload. Paths under /v1/ are never the app's; they get the API's 404.
//
// Vite names files under assets/ after their content, so those are cached for a
// year; index.html is always revalidated so a deploy is picked up at once.
func SPA(fsys fs.FS) http.Handler {
	files := http.FileServerFS(fsys)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.Method != http.MethodGet && r.Method != http.MethodHead) || strings.HasPrefix(r.URL.Path, "/v1/") {
			NotFound(w, r)
			return
		}
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")

		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if info, err := fs.Stat(fsys, name); name != "" && name != "index.html" && err == nil && !info.IsDir() {
			if strings.HasPrefix(name, "assets/") {
				h.Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			files.ServeHTTP(w, r)
			return
		}
		if name == "assets" || strings.HasPrefix(name, "assets/") {
			// A missing hashed file is a stale page asking for an old build, not a route.
			NotFound(w, r)
			return
		}
		index, err := fs.ReadFile(fsys, "index.html")
		if err != nil {
			NotFound(w, r)
			return
		}
		h.Set("Cache-Control", "no-cache")
		h.Set("Content-Type", "text/html; charset=utf-8")
		// ServeContent, not ServeFileFS: the latter redirects /index.html to / and
		// refuses request paths with dot segments, which here are just routes.
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(index))
	})
}
