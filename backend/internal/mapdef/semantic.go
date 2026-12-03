package mapdef

import (
	"fmt"
	"slices"
)

// document holds only the fields the semantic rules read. Unknown fields are ignored.
type document struct {
	Map struct {
		CoverAssetID string `json:"cover_asset_id"`
	} `json:"map"`
	Route struct {
		Mode              string  `json:"mode"`
		FirstStopID       *string `json:"first_stop_id"`
		LastStopID        *string `json:"last_stop_id"`
		RequiredStopCount *int    `json:"required_stop_count"`
	} `json:"route"`
	Rules struct {
		Team struct {
			MinSize *int `json:"min_size"`
			MaxSize *int `json:"max_size"`
		} `json:"team"`
	} `json:"rules"`
	Assets []struct {
		ID         string `json:"id"`
		StorageKey string `json:"storage_key"`
		URI        string `json:"uri"`
	} `json:"assets"`
	Stops []stop `json:"stops"`
}

type stop struct {
	ID              string    `json:"id"`
	Optional        bool      `json:"optional"`
	RevealAfter     []string  `json:"reveal_after_stop_ids"`
	ArrivalCards    []card    `json:"arrival_cards"`
	CompletionCards []card    `json:"completion_cards"`
	Challenge       challenge `json:"challenge"`
	Geofence        struct {
		Shape   string   `json:"shape"`
		Polygon []latLng `json:"polygon"`
	} `json:"geofence"`
	ARAnchor *struct {
		ImageTargetAssetID *string        `json:"image_target_asset_id"`
		Character          map[string]any `json:"character"`
	} `json:"ar_anchor"`
}

type latLng struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

type card struct {
	AssetID *string `json:"asset_id"`
}

type challenge struct {
	Type             string   `json:"type"`
	AnswerFormat     string   `json:"answer_format"`
	ReferenceAssetID string   `json:"reference_asset_id"`
	UsesAnswersFrom  []string `json:"uses_answers_from_stop_ids"`
	Choices          []struct {
		ID string `json:"id"`
	} `json:"choices"`
	Answer *struct {
		AcceptedAnswers []string `json:"accepted_answers"`
		Hashes          []string `json:"accepted_answer_hashes"`
	} `json:"answer"`
	Fallback *challenge `json:"fallback_challenge"`
}

// Semantic rule ids (ValidationIssue.rule).
const (
	RuleDuplicateID      = "duplicate_id"
	RuleDanglingAssetRef = "dangling_asset_ref"
	RuleDanglingStopRef  = "dangling_stop_ref"
	RuleLinearOptional   = "linear_optional_stop"
	RuleRequiredCount    = "required_stop_count"
	RuleTeamSize         = "team_size"
	RuleChoiceAnswer     = "choice_answer"
	RulePolygonOpen      = "polygon_not_closed"
	RuleWrongForm        = "wrong_form"
)

func semantic(r *Report, d *document, form Form) {
	stopIDs := make([]string, len(d.Stops))
	stopIdx := map[string]bool{}
	for i, s := range d.Stops {
		stopIDs[i] = s.ID
		if stopIdx[s.ID] {
			r.add(fmt.Sprintf("/stops/%d/id", i), RuleDuplicateID, "duplicate stop id %q", s.ID)
		}
		stopIdx[s.ID] = true
	}
	assetIdx := map[string]bool{}
	for i, a := range d.Assets {
		if assetIdx[a.ID] {
			r.add(fmt.Sprintf("/assets/%d/id", i), RuleDuplicateID, "duplicate asset id %q", a.ID)
		}
		assetIdx[a.ID] = true
		switch {
		case form == Authoring && a.URI != "":
			r.add(fmt.Sprintf("/assets/%d/uri", i), RuleWrongForm, "authoring documents use storage_key, not uri")
		case form == Bundle && a.StorageKey != "":
			r.add(fmt.Sprintf("/assets/%d/storage_key", i), RuleWrongForm, "bundles must not expose storage_key")
		}
	}
	needAsset := func(ref, path string) {
		if !assetIdx[ref] {
			r.add(path, RuleDanglingAssetRef, "references unknown asset %q", ref)
		}
	}

	if d.Map.CoverAssetID != "" {
		needAsset(d.Map.CoverAssetID, "/map/cover_asset_id")
	}

	rt := d.Route
	for key, ref := range map[string]*string{"first_stop_id": rt.FirstStopID, "last_stop_id": rt.LastStopID} {
		if ref != nil && !stopIdx[*ref] {
			r.add("/route/"+key, RuleDanglingStopRef, "%q is not a stop", *ref)
		}
	}
	required := 0
	for _, s := range d.Stops {
		if !s.Optional {
			required++
		}
	}
	if rt.Mode == "linear" && required != len(d.Stops) {
		r.add("/route/mode", RuleLinearOptional, "linear routes cannot contain optional stops")
	}
	if rt.RequiredStopCount != nil && *rt.RequiredStopCount > required {
		r.add("/route/required_stop_count", RuleRequiredCount,
			"required_stop_count %d exceeds the %d non-optional stops", *rt.RequiredStopCount, required)
	}

	minSize, maxSize := 1, 6 // schema defaults
	if p := d.Rules.Team.MinSize; p != nil {
		minSize = *p
	}
	if p := d.Rules.Team.MaxSize; p != nil {
		maxSize = *p
	}
	if minSize > maxSize {
		r.add("/rules/team/min_size", RuleTeamSize, "min_size %d is greater than max_size %d", minSize, maxSize)
	}

	for i, s := range d.Stops {
		base := fmt.Sprintf("/stops/%d", i)
		for name, cards := range map[string][]card{"arrival_cards": s.ArrivalCards, "completion_cards": s.CompletionCards} {
			for j, c := range cards {
				if c.AssetID != nil {
					needAsset(*c.AssetID, fmt.Sprintf("%s/%s/%d/asset_id", base, name, j))
				}
			}
		}
		checkChallenge(r, &s.Challenge, base+"/challenge", stopIdx, needAsset, form)
		for j, dep := range s.RevealAfter {
			if !stopIdx[dep] || dep == s.ID {
				r.add(fmt.Sprintf("%s/reveal_after_stop_ids/%d", base, j), RuleDanglingStopRef,
					"%q must be another stop in this map", dep)
			}
		}
		if s.Geofence.Shape == "polygon" && len(s.Geofence.Polygon) > 0 {
			ring := s.Geofence.Polygon
			if ring[0] != ring[len(ring)-1] {
				r.add(base+"/geofence/polygon", RulePolygonOpen, "polygon ring must be closed (first point == last point)")
			}
		}
		if ar := s.ARAnchor; ar != nil {
			for _, k := range []string{"model_asset_id", "script_asset_id", "voice_asset_id"} {
				if ref, ok := ar.Character[k].(string); ok {
					needAsset(ref, base+"/ar_anchor/character/"+k)
				}
			}
			if ar.ImageTargetAssetID != nil {
				needAsset(*ar.ImageTargetAssetID, base+"/ar_anchor/image_target_asset_id")
			}
		}
	}
}

func checkChallenge(r *Report, ch *challenge, path string, stopIdx map[string]bool, needAsset func(string, string), form Form) {
	if ch.ReferenceAssetID != "" {
		needAsset(ch.ReferenceAssetID, path+"/reference_asset_id")
	}
	if a := ch.Answer; a != nil {
		switch {
		case form == Authoring && len(a.Hashes) > 0:
			r.add(path+"/answer", RuleWrongForm, "authoring documents use accepted_answers; hashes are generated on publish")
		case form == Bundle && len(a.AcceptedAnswers) > 0:
			r.add(path+"/answer", RuleWrongForm, "bundles must not contain plaintext answers")
		}
		if ch.Type == "question" && ch.AnswerFormat == "multiple_choice" {
			ids := make([]string, len(ch.Choices))
			for i, c := range ch.Choices {
				ids[i] = c.ID
			}
			for i, ans := range a.AcceptedAnswers {
				if !slices.Contains(ids, ans) {
					r.add(fmt.Sprintf("%s/answer/accepted_answers/%d", path, i), RuleChoiceAnswer,
						"multiple_choice answer %q is not a choice id", ans)
				}
			}
		}
	}
	for i, dep := range ch.UsesAnswersFrom {
		if !stopIdx[dep] {
			r.add(fmt.Sprintf("%s/uses_answers_from_stop_ids/%d", path, i), RuleDanglingStopRef, "%q is not a stop", dep)
		}
	}
	if ch.Fallback != nil {
		checkChallenge(r, ch.Fallback, path+"/fallback_challenge", stopIdx, needAsset, form)
	}
}
