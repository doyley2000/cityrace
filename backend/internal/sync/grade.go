package sync

import (
	"slices"
	"strconv"

	"github.com/doyley2000/cityrace/backend/internal/answer"
)

// Challenge is the part of an authoring-form challenge that grading reads.
type Challenge struct {
	Type         string `json:"type"`
	AnswerFormat string `json:"answer_format"`
	Answer       *struct {
		Accepted         []string `json:"accepted_answers"`
		StripArticles    *bool    `json:"strip_articles"`
		NumericTolerance float64  `json:"numeric_tolerance"`
	} `json:"answer"`
	Fallback *Challenge `json:"fallback_challenge"`
}

// Grade is the server's verdict on a challenge attempt, from the plaintext
// answers in the authoring document (clients grade against salted hashes).
// Photo challenges are accepted on capture in V1; the engine checks that the
// attempt carries its media id.
func Grade(ch Challenge, answerText, choiceID string) bool {
	switch ch.Type {
	case "question", "clue_deduction":
	case "photo":
		return true
	default: // a future type plays its fallback
		if ch.Fallback == nil {
			return false
		}
		return Grade(*ch.Fallback, answerText, choiceID)
	}
	if ch.Answer == nil {
		return false
	}
	if ch.AnswerFormat == "multiple_choice" {
		return choiceID != "" && slices.Contains(ch.Answer.Accepted, choiceID)
	}
	strip := ch.Answer.StripArticles == nil || *ch.Answer.StripArticles
	given := answer.Normalize(answerText, strip)
	for _, a := range ch.Answer.Accepted {
		if ch.AnswerFormat == "numeric" {
			if want, err := strconv.ParseFloat(a, 64); err == nil && answer.NumericMatch(answerText, want, ch.Answer.NumericTolerance) {
				return true
			}
		}
		if given != "" && given == answer.Normalize(a, strip) {
			return true
		}
	}
	return false
}
