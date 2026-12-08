package httpx

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGunzip(t *testing.T) {
	zip := func(s string) string {
		var b bytes.Buffer
		zw := gzip.NewWriter(&b)
		_, _ = zw.Write([]byte(s))
		_ = zw.Close()
		return b.String()
	}
	echo := Gunzip(16)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		_, _ = w.Write(b)
	}))
	cases := []struct {
		name, body, encoding string
		status               int
		want                 string
	}{
		{"plain", "hello", "", 200, "hello"},
		{"plain, too large", strings.Repeat("x", 17), "", 413, ""},
		{"gzip", zip("hello"), "gzip", 200, "hello"},
		{"gzip, too large once inflated", zip(strings.Repeat("x", 17)), "gzip", 413, ""},
		{"not gzip", "hello", "gzip", 400, ""},
		{"truncated gzip", zip("hello")[:12], "gzip", 400, ""},
		{"no body", "", "gzip", 200, ""},
	}
	for _, c := range cases {
		var body io.Reader = http.NoBody
		if c.body != "" {
			body = strings.NewReader(c.body)
		}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", body)
		req.Header.Set("Content-Encoding", c.encoding)
		rec := httptest.NewRecorder()
		echo.ServeHTTP(rec, req)
		if rec.Code != c.status || (c.status == 200 && rec.Body.String() != c.want) {
			t.Errorf("%s: %d %q", c.name, rec.Code, rec.Body.String())
		}
	}
}
