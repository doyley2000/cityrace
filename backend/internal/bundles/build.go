// Package bundles builds and serves offline race bundles. Build is the pure
// transform from a frozen authoring document to bundle form (run once, at
// publish); Service serves a stored bundle with freshly presigned asset URLs.
package bundles

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/doyley2000/cityrace/backend/internal/answer"
)

// Built is a bundle-form document and the facts stored with it.
type Built struct {
	Document []byte // canonical JSON (sorted keys)
	SHA256   string // of Document; clients send it in setReady
	// Bytes is the document plus every required_offline asset (MapVersion.bundle_bytes).
	Bytes int64
}

// Build converts a frozen authoring document (every asset has bytes and
// sha256) to bundle form: each challenge's accepted_answers, including those
// of fallback challenges, become accepted_answer_hashes under a fresh salt
// from newSalt (given the stop id; answer.NewSalt ignores it), and assets lose their storage_key (URIs are added per
// download). The result never contains plaintext answers.
func Build(doc []byte, newSalt func(stopID string) string) (Built, error) {
	var d map[string]any
	if err := json.Unmarshal(doc, &d); err != nil {
		return Built{}, fmt.Errorf("decode document: %w", err)
	}
	stops, _ := d["stops"].([]any)
	for _, s := range stops {
		if stop, ok := s.(map[string]any); ok {
			id, _ := stop["id"].(string)
			hashChallenge(stop["challenge"], func() string { return newSalt(id) })
		}
	}
	var offline int64
	assets, _ := d["assets"].([]any)
	for _, a := range assets {
		asset, ok := a.(map[string]any)
		if !ok {
			continue
		}
		delete(asset, "storage_key")
		size, ok := asset["bytes"].(float64)
		if _, hasSum := asset["sha256"].(string); !ok || !hasSum {
			return Built{}, fmt.Errorf("asset %v has no frozen bytes/sha256", asset["id"])
		}
		if req, set := asset["required_offline"].(bool); req || !set { // schema default: true
			offline += int64(size)
		}
	}
	out, err := json.Marshal(d)
	if err != nil {
		return Built{}, err
	}
	if bytes.Contains(out, []byte(`"accepted_answers"`)) {
		return Built{}, errors.New("bundle would contain plaintext answers")
	}
	sum := sha256.Sum256(out)
	return Built{Document: out, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(out)) + offline}, nil
}

func hashChallenge(c any, newSalt func() string) {
	ch, ok := c.(map[string]any)
	if !ok {
		return
	}
	if spec, ok := ch["answer"].(map[string]any); ok {
		if plain, ok := spec["accepted_answers"].([]any); ok {
			strip, set := spec["strip_articles"].(bool)
			if !set {
				strip = true // schema default
			}
			salt := newSalt()
			// Sorted and deduplicated, so the order does not reveal the canonical answer.
			var sums []string
			for _, p := range plain {
				s, _ := p.(string)
				sums = append(sums, answer.Hash(salt, s, strip))
			}
			slices.Sort(sums)
			hashes := []any{}
			for _, h := range slices.Compact(sums) {
				hashes = append(hashes, h)
			}
			delete(spec, "accepted_answers")
			spec["accepted_answer_hashes"], spec["salt"] = hashes, salt
		}
	}
	hashChallenge(ch["fallback_challenge"], newSalt)
}
