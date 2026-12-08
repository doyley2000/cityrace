package sync

import (
	"encoding/json"
	"testing"
)

func TestGrade(t *testing.T) {
	const (
		numeric = `{"type":"question","answer_format":"numeric","answer":{"accepted_answers":["4","four"],"numeric_tolerance":0.5}}`
		choice  = `{"type":"question","answer_format":"multiple_choice","answer":{"accepted_answers":["patience-fortitude"]}}`
		text    = `{"type":"clue_deduction","answer":{"accepted_answers":["The Croton Aqueduct"]}}`
		strict  = `{"type":"question","answer_format":"free_text","answer":{"accepted_answers":["The Who"],"strip_articles":false}}`
		photo   = `{"type":"photo"}`
		future  = `{"type":"vision_photo","fallback_challenge":` + text + `}`
	)
	cases := []struct {
		name, challenge, text, choice string
		want                          bool
	}{
		{"numeric exact", numeric, "4", "", true},
		{"numeric within tolerance", numeric, " 4.5 ", "", true},
		{"numeric outside tolerance", numeric, "4.6", "", false},
		{"numeric as a word", numeric, "Four", "", true},
		{"numeric nonsense", numeric, "lots", "", false},
		{"choice right", choice, "", "patience-fortitude", true},
		{"choice wrong", choice, "", "truth-beauty", false},
		{"choice missing", choice, "patience-fortitude", "", false},
		{"text normalised", text, "croton  aqueduct!", "", true},
		{"text wrong", text, "hudson", "", false},
		{"text empty", text, "  ", "", false},
		{"articles kept", strict, "who", "", false},
		{"articles kept, exact", strict, "the who", "", true},
		{"photo", photo, "", "", true},
		{"future type plays fallback", future, "Croton Aqueduct", "", true},
		{"future type without fallback", `{"type":"vision_photo"}`, "x", "", false},
		{"no answer spec", `{"type":"question","answer_format":"free_text"}`, "x", "", false},
	}
	for _, c := range cases {
		var ch Challenge
		if err := json.Unmarshal([]byte(c.challenge), &ch); err != nil {
			t.Fatal(err)
		}
		if got := Grade(ch, c.text, c.choice); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}
