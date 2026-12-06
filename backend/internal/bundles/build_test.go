package bundles

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/doyley2000/cityrace/backend/internal/mapdef"
)

// frozenSeed is the seed map with every asset given bytes and sha256, as publish does.
func frozenSeed(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("../../../docs/seed-maps/nyc-midtown-to-the-park.json")
	if err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	for _, a := range d["assets"].([]any) {
		a.(map[string]any)["bytes"], a.(map[string]any)["sha256"] = 1000, strings.Repeat("ab", 32)
	}
	out, _ := json.Marshal(d)
	return out
}

// exampleSalt is the deterministic salt scripts/validate_contracts.py uses for
// contracts/examples/*.bundle.json.
func exampleSalt(stopID string) string {
	s := sha256.Sum256([]byte("example-salt:" + stopID))
	return hex.EncodeToString(s[:])[:24]
}

func stops(t *testing.T, doc []byte) []any {
	t.Helper()
	var d struct {
		Stops []any `json:"stops"`
	}
	if err := json.Unmarshal(doc, &d); err != nil {
		t.Fatal(err)
	}
	return d.Stops
}

// With the example salts, Go's bundle transform must reproduce the Python
// reference's stops exactly (hashes, salts, everything else untouched).
func TestBuildMatchesReferenceExample(t *testing.T) {
	b, err := Build(frozenSeed(t), exampleSalt)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("../../../contracts/examples/nyc-midtown-to-the-park.bundle.json")
	if err != nil {
		t.Fatal(err)
	}
	if got, exp := stops(t, b.Document), stops(t, want); !reflect.DeepEqual(got, exp) {
		g, _ := json.MarshalIndent(got, "", " ")
		e, _ := json.MarshalIndent(exp, "", " ")
		t.Fatalf("stops differ from the reference bundle\n got: %.2000s\nwant: %.2000s", g, e)
	}
	v, err := mapdef.New()
	if err != nil {
		t.Fatal(err)
	}
	if r := v.Validate(b.Document, mapdef.Bundle); !r.Valid {
		t.Errorf("bundle form does not validate: %+v", r.Issues)
	}
	if strings.Contains(string(b.Document), "storage_key") || strings.Contains(string(b.Document), "accepted_answers\"") {
		t.Error("bundle leaks storage keys or plaintext answers")
	}
	sum := sha256.Sum256(b.Document)
	if b.SHA256 != hex.EncodeToString(sum[:]) {
		t.Error("SHA256 is not the document hash")
	}
	var d struct {
		Assets []struct {
			Bytes           int64 `json:"bytes"`
			RequiredOffline *bool `json:"required_offline"`
		} `json:"assets"`
	}
	_ = json.Unmarshal(b.Document, &d)
	want64 := int64(len(b.Document))
	for _, a := range d.Assets {
		if a.RequiredOffline == nil || *a.RequiredOffline {
			want64 += a.Bytes
		}
	}
	if b.Bytes != want64 || b.Bytes <= int64(len(b.Document)) {
		t.Errorf("Bytes = %d, want %d", b.Bytes, want64)
	}
}

func TestBuildSaltsAndFallbacks(t *testing.T) {
	doc := `{"stops":[{"id":"s1","challenge":{"type":"vision_photo","prompt":{},
	  "answer":{"accepted_answers":["The Atlas","atlas","Atlas!"]},
	  "fallback_challenge":{"type":"question","answer":{"accepted_answers":["The Atlas"],"strip_articles":false}}}}],
	  "assets":[]}`
	n := 0
	b, err := Build([]byte(doc), func(string) string { n++; return strings.Repeat(string(rune('a'+n)), 16) })
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Stops []struct {
			Challenge struct {
				Answer   map[string]any `json:"answer"`
				Fallback struct {
					Answer map[string]any `json:"answer"`
				} `json:"fallback_challenge"`
			} `json:"challenge"`
		} `json:"stops"`
	}
	_ = json.Unmarshal(b.Document, &d)
	top, fb := d.Stops[0].Challenge.Answer, d.Stops[0].Challenge.Fallback.Answer
	if len(top["accepted_answer_hashes"].([]any)) != 1 { // three spellings, one normalised answer
		t.Errorf("hashes not deduplicated: %v", top)
	}
	if top["salt"] == fb["salt"] || fb["salt"] == nil {
		t.Errorf("each challenge needs its own salt: %v %v", top, fb)
	}
	if top["accepted_answer_hashes"].([]any)[0] == fb["accepted_answer_hashes"].([]any)[0] {
		t.Error("strip_articles=false must hash differently")
	}
}

func TestBuildErrors(t *testing.T) {
	for name, doc := range map[string]string{
		"not json":       `{`,
		"unfrozen asset": `{"stops":[],"assets":[{"id":"a","storage_key":"k"}]}`,
		"leak":           `{"stops":[],"extensions":{"accepted_answers":["x"]}}`,
	} {
		if _, err := Build([]byte(doc), exampleSalt); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
