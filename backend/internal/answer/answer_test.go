package answer

import (
	"encoding/json"
	"os"
	"regexp"
	"testing"
)

// vectors is contracts/examples/answer-normalization-vectors.json (C1).
type vectors struct {
	Normalize []struct {
		Input         string `json:"input"`
		StripArticles bool   `json:"strip_articles"`
		Expected      string `json:"expected"`
		Note          string `json:"note"`
	} `json:"normalize"`
	Hash []struct {
		Salt          string `json:"salt"`
		Answer        string `json:"answer"`
		StripArticles bool   `json:"strip_articles"`
		Expected      string `json:"expected_sha256"`
	} `json:"hash"`
	Numeric []struct {
		Input     string  `json:"input"`
		Expected  float64 `json:"expected_value"`
		Tolerance float64 `json:"tolerance"`
		Match     bool    `json:"expected_match"`
	} `json:"numeric"`
}

func load(t *testing.T) vectors {
	t.Helper()
	b, err := os.ReadFile("../../../contracts/examples/answer-normalization-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Normalize) == 0 || len(v.Hash) == 0 || len(v.Numeric) == 0 {
		t.Fatal("vector file has an empty section")
	}
	return v
}

func TestSharedVectors(t *testing.T) {
	v := load(t)
	for _, c := range v.Normalize {
		if got := Normalize(c.Input, c.StripArticles); got != c.Expected {
			t.Errorf("Normalize(%q, %v) = %q, want %q (%s)", c.Input, c.StripArticles, got, c.Expected, c.Note)
		}
	}
	for _, c := range v.Hash {
		if got := Hash(c.Salt, c.Answer, c.StripArticles); got != c.Expected {
			t.Errorf("Hash(%q, %q, %v) = %s, want %s", c.Salt, c.Answer, c.StripArticles, got, c.Expected)
		}
	}
	for _, c := range v.Numeric {
		if got := NumericMatch(c.Input, c.Expected, c.Tolerance); got != c.Match {
			t.Errorf("NumericMatch(%q, %v, %v) = %v, want %v", c.Input, c.Expected, c.Tolerance, got, c.Match)
		}
	}
}

// Cases beyond the shared vectors where Go and Python could plausibly differ.
func TestPythonParity(t *testing.T) {
	norm := []struct{ in, want string }{
		{" Croton　Aqueduct ", "croton aqueduct"}, // NBSP, ideographic space, line separator
		{"x\x1cy", "x y"},                // Python counts U+001C as whitespace
		{"ΟΔΟΣ", "οδος"},                 // final sigma, as Python's full lowercase
		{"the - croton", "croton"},       // dash between spaces collapses to one space
		{"  The   An apple", "an apple"}, // only one article
	}
	for _, c := range norm {
		if got := Normalize(c.in, true); got != c.want {
			t.Errorf("Normalize(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	num := []struct {
		in   string
		want bool
	}{
		{"٤٢", true}, // Arabic-Indic 42: Python's \d and float() accept it
		{"４２", true}, // full-width, folded by NFKC
		{"42.", true}, {"4 2", true}, {".5", false}, {"--42", false}, {"", false}, {"4.2.1", false},
	}
	for _, c := range num {
		if got := NumericMatch(c.in, 42, 0.5); got != c.want {
			t.Errorf("NumericMatch(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestNewSalt(t *testing.T) {
	re := regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`) // AnswerSpec.salt
	a, b := NewSalt(), NewSalt()
	if !re.MatchString(a) || a == b {
		t.Fatalf("salts %q %q", a, b)
	}
}
