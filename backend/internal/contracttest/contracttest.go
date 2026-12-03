// Package contracttest checks handlers against contracts/api.yaml in tests.
//
// We write chi handlers by hand (Go OpenAPI generators do not yet handle our
// OpenAPI 3.1 + JSON Schema 2020-12 contract; see ADR-0006) and instead prove
// conformance in tests:
//
//   - AssertResponse validates a recorded response (status, headers, body schema).
//   - AssertRoutesInContract fails if the router serves a path the contract lacks.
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
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/pb33f/libopenapi"
	validator "github.com/pb33f/libopenapi-validator"
	"github.com/pb33f/libopenapi/datamodel"
	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"
)

var (
	once    sync.Once
	val     validator.Validator
	model   *v3.Document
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
		m, errs := doc.BuildV3Model()
		if len(errs) > 0 {
			loadErr = errs[0]
			return
		}
		model = &m.Model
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
				msg += "\n    " + se.Location + ": " + se.Reason
			}
			t.Errorf("contract violation %s %s -> %d: %s", req.Method, req.URL.Path, rec.Code, msg)
		}
		t.Logf("response body: %s", body)
	}
}

// AssertRoutesInContract fails for any route served by r that has no matching
// method+path in api.yaml. chi and OpenAPI both use {param} placeholders.
func AssertRoutesInContract(t testing.TB, r chi.Routes) {
	t.Helper()
	load(t)
	err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		route = strings.TrimSuffix(route, "/*")
		if route == "" {
			route = "/"
		}
		item, ok := model.Paths.PathItems.Get(route)
		if !ok {
			t.Errorf("route %s %s is not in contracts/api.yaml", method, route)
			return nil
		}
		if item.GetOperations().GetOrZero(strings.ToLower(method)) == nil {
			t.Errorf("route %s %s: method not in contracts/api.yaml", method, route)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk routes: %v", err)
	}
}
