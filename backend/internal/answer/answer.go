// Package answer is the Go implementation of answer normalisation and hashing
// (map-schema.json #/$defs/AnswerSpec). The executable spec is
// scripts/reference_impl.py; this package must agree with it on every vector in
// contracts/examples/answer-normalization-vectors.json. Pure functions, no I/O.
package answer

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"
)

// Hyphens/dashes become a space; this punctuation is deleted.
const (
	dashes = "-‐‑‒–—―−"
	punct  = ".,!?:;'\"`()‘’“”"
)

var lower = cases.Lower(language.Und) // full Unicode lowercase, like Python str.lower()

// isSpace matches Python's str.isspace(), which also counts U+001C..U+001F.
func isSpace(r rune) bool { return unicode.IsSpace(r) || (r >= 0x1C && r <= 0x1F) }

// Normalize applies NFKC, lowercase, dash-to-space, punctuation removal,
// whitespace collapse and trim, then (if stripArticles) removes one leading
// "a ", "an " or "the ".
func Normalize(s string, stripArticles bool) string {
	s = lower.String(norm.NFKC.String(s))
	var b strings.Builder
	space := false // pending single space between words
	for _, r := range s {
		switch {
		case strings.ContainsRune(dashes, r) || isSpace(r):
			space = b.Len() > 0
		case strings.ContainsRune(punct, r):
		default:
			if space {
				b.WriteByte(' ')
				space = false
			}
			b.WriteRune(r)
		}
	}
	out := b.String()
	if stripArticles {
		for _, a := range []string{"a ", "an ", "the "} {
			if strings.HasPrefix(out, a) {
				return out[len(a):]
			}
		}
	}
	return out
}

// Hash is hex(sha256(utf8(salt + Normalize(answer)))).
func Hash(salt, answer string, stripArticles bool) string {
	sum := sha256.Sum256([]byte(salt + Normalize(answer, stripArticles)))
	return hex.EncodeToString(sum[:])
}

const saltAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

// NewSalt returns a random 24-character salt matching AnswerSpec.salt.
func NewSalt() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b) // crypto/rand.Read never fails on supported platforms
	for i := range b {
		b[i] = saltAlphabet[int(b[i])%len(saltAlphabet)] // 256 % 64 == 0: unbiased
	}
	return string(b)
}

var numericRe = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)

// NumericMatch grades a numeric answer: NFKC, drop whitespace and ',' separators,
// drop one trailing '.', then require -?digits(.digits)? and accept
// |value - expected| <= tolerance. It does not use Normalize (that would delete
// the decimal point).
func NumericMatch(given string, expected, tolerance float64) bool {
	var b strings.Builder
	for _, r := range norm.NFKC.String(given) {
		switch {
		case isSpace(r) || r == ',':
		case unicode.IsDigit(r):
			b.WriteByte(byte('0' + digitValue(r))) // Python's \d and float() accept any Nd digit
		default:
			b.WriteRune(r)
		}
	}
	s := strings.TrimSuffix(b.String(), ".")
	if !numericRe.MatchString(s) {
		return false
	}
	v, err := strconv.ParseFloat(s, 64)
	return err == nil && math.Abs(v-expected) <= tolerance+1e-9
}

// digitValue returns the value of a Unicode decimal digit. Nd digits come in
// runs of ten starting at zero, so it counts back to the start of the run.
func digitValue(r rune) int {
	start := r
	for unicode.IsDigit(start - 1) {
		start--
	}
	return int(r-start) % 10
}
