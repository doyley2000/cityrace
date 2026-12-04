// Package contracttest checks handlers against contracts/api.yaml in tests.
//
// The ogen-generated server (internal/api/gen) guarantees routes, parameters and
// typed bodies, but it treats the map document as opaque JSON and does not
// check every schema keyword on responses. AssertResponse validates a recorded
// response against the full contract, including map-schema.json (ADR-0006).
//
// Every handler test must call AssertResponse on each response it records.
package contracttest

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/pb33f/libopenapi"
	validator "github.com/pb33f/libopenapi-validator"
	"github.com/pb33f/libopenapi/datamodel"
)

var (
	once    sync.Once
	val     validator.Validator
	loadErr error
)

// contractsDir finds <repo>/contracts relative to this source file.
func contractsDir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "..", "contracts")
}

func load(t testing.TB) {
	t.Helper()
	once.Do(func() {
		dir := contractsDir()
		spec, err := os.ReadFile(filepath.Join(dir, "api.yaml"))
		if err != nil {
			loadErr = err
			return
		}
		doc, err := libopenapi.NewDocumentWithConfiguration(spec, &datamodel.DocumentConfiguration{
			BasePath:            dir,
			AllowFileReferences: true, // api.yaml $refs map-schema.json
		})
		if err != nil {
			loadErr = err
			return
		}
		v, verrs := validator.NewValidator(doc)
		if len(verrs) > 0 {
			loadErr = verrs[0]
			return
		}
		val = v
	})
	if loadErr != nil {
		t.Fatalf("load contract: %v", loadErr)
	}
}

// AssertResponse fails the test if rec does not match the contract for req.
// req's URL host is ignored; the path must match a contract path.
func AssertResponse(t testing.TB, req *http.Request, rec *httptest.ResponseRecorder) {
	t.Helper()
	load(t)
	body := rec.Body.Bytes()
	res := &http.Response{
		StatusCode: rec.Code,
		Header:     rec.Header(),
		Body:       io.NopCloser(bytes.NewReader(body)),
		Request:    req,
	}
	if ok, errs := val.ValidateHttpResponse(req, res); !ok {
		for _, e := range errs {
			msg := e.Message
			if e.Reason != "" {
				msg += ": " + e.Reason
			}
			for _, se := range e.SchemaValidationErrors {
				msg += "\n    " + se.FieldPath + ": " + se.Reason
			}
			t.Errorf("contract violation %s %s -> %d: %s", req.Method, req.URL.Path, rec.Code, msg)
		}
		t.Logf("response body: %s", body)
	}
}
