package httpx

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
)

// Gunzip caps request bodies at maxBytes and transparently decompresses
// `Content-Encoding: gzip` bodies (the mobile outbox gzips sync batches); the
// cap applies to the decompressed size. A body that is not valid gzip is 400.
func Gunzip(maxBytes int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body == nil || r.Body == http.NoBody {
				next.ServeHTTP(w, r)
				return
			}
			if r.Header.Get("Content-Encoding") != "gzip" {
				r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
				next.ServeHTTP(w, r)
				return
			}
			zr, err := gzip.NewReader(r.Body)
			if err != nil {
				WriteProblem(w, r, http.StatusBadRequest, "bad_request", "body is not valid gzip")
				return
			}
			raw, err := io.ReadAll(io.LimitReader(zr, maxBytes+1))
			switch {
			case err != nil:
				WriteProblem(w, r, http.StatusBadRequest, "bad_request", "body is not valid gzip")
				return
			case int64(len(raw)) > maxBytes:
				WriteProblem(w, r, http.StatusRequestEntityTooLarge, "payload_too_large", "request body is too large")
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
			r.ContentLength = int64(len(raw))
			next.ServeHTTP(w, r)
		})
	}
}
