// Package mapdef validates map documents against contracts/map-schema.json plus
// the semantic rules JSON Schema cannot express. The semantic rules mirror
// semantic_checks in scripts/validate_contracts.py; mapdef_test.go runs both
// over the same seed maps and negative fixtures so they cannot drift.
//
// map-schema.json in this directory is a generated copy (go generate); edit
// contracts/map-schema.json and run `make codegen`.
package mapdef

//go:generate cp ../../../contracts/map-schema.json map-schema.json

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

//go:embed map-schema.json
var schemaJSON []byte

const schemaURL = "https://schemas.cityrace.app/map/map-schema.json"

// Severity of an Issue. Only errors make a document invalid.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
)

// Issue is one problem, in the shape of the API's ValidationIssue.
type Issue struct {
	Path     string `json:"path"` // JSON Pointer into the document
	Message  string `json:"message"`
	Severity string `json:"severity"`
	Rule     string `json:"rule,omitempty"` // schema keyword or semantic rule id
}

// Report is the API's ValidationReport.
type Report struct {
	Valid  bool    `json:"valid"`
	Issues []Issue `json:"issues"`
}

func (r *Report) add(path, rule, format string, args ...any) {
	r.Issues = append(r.Issues, Issue{Path: path, Rule: rule, Severity: SeverityError, Message: fmt.Sprintf(format, args...)})
}

// Form says which document form is expected.
type Form int

const (
	// Authoring is what editors save and publish: plaintext accepted_answers, storage_key.
	Authoring Form = iota
	// Bundle is what clients download: hashed answers, presigned uri.
	Bundle
)

// Validator is safe for concurrent use.
type Validator struct{ schema *jsonschema.Schema }

// New compiles the embedded schema.
func New() (*Validator, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaJSON))
	if err != nil {
		return nil, fmt.Errorf("parse map schema: %w", err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(schemaURL, doc); err != nil {
		return nil, fmt.Errorf("add map schema: %w", err)
	}
	s, err := c.Compile(schemaURL)
	if err != nil {
		return nil, fmt.Errorf("compile map schema: %w", err)
	}
	return &Validator{schema: s}, nil
}

// Validate checks raw JSON. Semantic rules run only once the document is
// schema-valid, because they assume its shape (as the Python validator does).
func (v *Validator) Validate(raw []byte, form Form) Report {
	var r Report
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		r.add("", "json", "not valid JSON: %v", err)
		return r.finish()
	}
	if err := v.schema.Validate(inst); err != nil {
		var ve *jsonschema.ValidationError
		if !errors.As(err, &ve) {
			r.add("", "schema", "%v", err)
			return r.finish()
		}
		schemaIssues(&r, ve)
		dedupe(&r)
		return r.finish()
	}
	var doc document
	if err := json.Unmarshal(raw, &doc); err != nil {
		r.add("", "json", "decode: %v", err)
		return r.finish()
	}
	semantic(&r, &doc, form)
	return r.finish()
}

func dedupe(r *Report) {
	seen := map[Issue]bool{}
	out := r.Issues[:0]
	for _, is := range r.Issues {
		if !seen[is] {
			seen[is] = true
			out = append(out, is)
		}
	}
	r.Issues = out
}

func (r Report) finish() Report {
	if r.Issues == nil {
		r.Issues = []Issue{}
	}
	sort.SliceStable(r.Issues, func(i, j int) bool { return r.Issues[i].Path < r.Issues[j].Path })
	r.Valid = true
	for _, is := range r.Issues {
		if is.Severity == SeverityError {
			r.Valid = false
			break
		}
	}
	return r
}

var printer = message.NewPrinter(language.English)

// schemaIssues flattens the cause tree into the specific failures an editor can
// act on. Wrapper nodes (allOf, $ref, groups) are skipped. At a oneOf/anyOf,
// branches whose discriminator (a "type" const) did not match are dropped, so a
// question challenge reports what the question branch needs, not why it is
// not a photo challenge.
func schemaIssues(r *Report, e *jsonschema.ValidationError) {
	path := pointer(e.InstanceLocation)
	switch e.ErrorKind.(type) {
	case *kind.OneOf, *kind.AnyOf:
		var keep []*jsonschema.ValidationError
		for _, c := range e.Causes {
			if !discriminatorMismatch(c) {
				keep = append(keep, c)
			}
		}
		if len(keep) == 0 {
			r.add(path, keyword(e), "%s", e.ErrorKind.LocalizedString(printer))
			return
		}
		for _, c := range keep {
			schemaIssues(r, c)
		}
		return
	case *kind.FalseSchema:
		r.add(path, "not_allowed", "property is not allowed here")
		return
	}
	if len(e.Causes) == 0 {
		r.add(path, keyword(e), "%s", e.ErrorKind.LocalizedString(printer))
		return
	}
	for _, c := range e.Causes {
		schemaIssues(r, c)
	}
}

// discriminatorMismatch reports whether a branch failed because of its "type"
// (a const/enum that did not match, or a "not" excluding known types).
func discriminatorMismatch(e *jsonschema.ValidationError) bool {
	if n := len(e.InstanceLocation); n > 0 && e.InstanceLocation[n-1] == "type" {
		switch e.ErrorKind.(type) {
		case *kind.Const, *kind.Enum, *kind.Not:
			return true
		}
	}
	for _, c := range e.Causes {
		if discriminatorMismatch(c) {
			return true
		}
	}
	return false
}

func pointer(loc []string) string {
	var b strings.Builder
	for _, s := range loc {
		b.WriteByte('/')
		b.WriteString(strings.NewReplacer("~", "~0", "/", "~1").Replace(s))
	}
	return b.String()
}

// keyword returns the schema keyword that failed, e.g. "required".
func keyword(e *jsonschema.ValidationError) string {
	if kp := e.ErrorKind.KeywordPath(); len(kp) > 0 {
		return kp[0]
	}
	return "schema"
}
