package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSPA(t *testing.T) {
	h := SPA(fstest.MapFS{
		"index.html":         {Data: []byte("<html>admin</html>")},
		"assets/app-abc.js":  {Data: []byte("console.log(1)")},
		"favicon.svg":        {Data: []byte("<svg/>")},
		"assets/app-abc.css": {Data: []byte("body{}")},
	})
	cases := []struct {
		name, method, path string
		status             int
		body, cache        string
	}{
		{"root is the app", "GET", "/", 200, "<html>admin</html>", "no-cache"},
		{"client route falls back to the app", "GET", "/maps/harlem-loop/publish", 200, "<html>admin</html>", "no-cache"},
		{"index by name is not redirected", "GET", "/index.html", 200, "<html>admin</html>", "no-cache"},
		{"hashed asset is cached for good", "GET", "/assets/app-abc.js", 200, "console.log(1)", "public, max-age=31536000, immutable"},
		{"other files are served without the long cache", "GET", "/favicon.svg", 200, "<svg/>", ""},
		{"missing hashed asset is 404, not the app", "GET", "/assets/app-old.js", 404, "not_found", ""},
		{"a directory is not listed", "GET", "/assets/", 404, "not_found", ""},
		{"unknown API path stays a problem", "GET", "/v1/nope", 404, "not_found", ""},
		{"writes never reach the app", "POST", "/maps", 404, "not_found", ""},
		{"dot segments cannot escape", "GET", "/../../etc/passwd", 200, "<html>admin</html>", "no-cache"},
		{"HEAD works", "HEAD", "/maps", 200, "", "no-cache"},
		{"the assets folder itself is not a route", "GET", "/assets", 404, "not_found", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), c.method, "http://x"+c.path, nil))
			if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.body) || rec.Header().Get("Cache-Control") != c.cache {
				t.Errorf("%s %s = %d %q cache %q", c.method, c.path, rec.Code, rec.Body.String(), rec.Header().Get("Cache-Control"))
			}
			if c.status == http.StatusOK && rec.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("missing nosniff on %s", c.path)
			}
		})
	}
}

func TestSPAWithoutIndex(t *testing.T) {
	rec := httptest.NewRecorder()
	SPA(fstest.MapFS{}).ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://x/maps", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("got %d, want 404", rec.Code)
	}
}
