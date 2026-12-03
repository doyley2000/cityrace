package mapdef

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const repo = "../../.."

func validator(t *testing.T) *Validator {
	t.Helper()
	v, err := New()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The same files scripts/validate_contracts.py checks in `make contracts`.
func TestContractFixtures(t *testing.T) {
	v := validator(t)

	seeds, _ := filepath.Glob(repo + "/docs/seed-maps/*.json")
	if len(seeds) == 0 {
		t.Fatal("no seed maps found")
	}
	for _, p := range seeds {
		if r := v.Validate(read(t, p), Authoring); !r.Valid {
			t.Errorf("%s: %+v", p, r.Issues)
		}
	}

	bundles, _ := filepath.Glob(repo + "/contracts/examples/*.bundle.json")
	for _, p := range bundles {
		if r := v.Validate(read(t, p), Bundle); !r.Valid {
			t.Errorf("%s: %+v", p, r.Issues)
		}
	}

	invalid, _ := filepath.Glob(repo + "/contracts/examples/invalid/map-*.json")
	if len(invalid) == 0 {
		t.Fatal("no negative fixtures found")
	}
	for _, p := range invalid {
		if r := v.Validate(read(t, p), Authoring); r.Valid {
			t.Errorf("%s: expected rejection", p)
		}
	}
}

func TestEmbeddedSchemaIsCurrent(t *testing.T) {
	if string(read(t, repo+"/contracts/map-schema.json")) != string(schemaJSON) {
		t.Fatal("internal/mapdef/map-schema.json is stale; run `make codegen`")
	}
}

// seed returns the seed map decoded, for mutation.
func seed(t *testing.T) map[string]any {
	t.Helper()
	var d map[string]any
	if err := json.Unmarshal(read(t, repo+"/docs/seed-maps/nyc-midtown-to-the-park.json"), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func stops(d map[string]any) []any { return d["stops"].([]any) }
func stopN(d map[string]any, i int) map[string]any {
	return stops(d)[i].(map[string]any)
}
func challengeN(d map[string]any, i int) map[string]any {
	return stopN(d, i)["challenge"].(map[string]any)
}

func ll(lat, lng float64) map[string]any { return map[string]any{"lat": lat, "lng": lng} }

func TestSemanticRules(t *testing.T) {
	v := validator(t)
	cases := []struct {
		name     string
		form     Form
		mutate   func(d map[string]any)
		wantRule string
		wantPath string
	}{
		{"duplicate stop id", Authoring, func(d map[string]any) {
			stopN(d, 1)["id"] = stopN(d, 0)["id"]
		}, RuleDuplicateID, "/stops/1/id"},
		{"duplicate asset id", Authoring, func(d map[string]any) {
			a := d["assets"].([]any)
			d["assets"] = append(a, a[0])
		}, RuleDuplicateID, "/assets/6/id"},
		{"unknown cover asset", Authoring, func(d map[string]any) {
			d["map"].(map[string]any)["cover_asset_id"] = "nope"
		}, RuleDanglingAssetRef, "/map/cover_asset_id"},
		{"unknown card asset", Authoring, func(d map[string]any) {
			stopN(d, 0)["arrival_cards"] = []any{map[string]any{"type": "audio", "asset_id": "missing-audio"}}
		}, RuleDanglingAssetRef, "/stops/0/arrival_cards/0/asset_id"},
		{"unknown first stop", Authoring, func(d map[string]any) {
			d["route"] = map[string]any{"mode": "nonlinear", "first_stop_id": "nowhere"}
		}, RuleDanglingStopRef, "/route/first_stop_id"},
		{"optional stop in linear route", Authoring, func(d map[string]any) {
			stopN(d, 2)["optional"] = true
		}, RuleLinearOptional, "/route/mode"},
		{"required count too high", Authoring, func(d map[string]any) {
			d["route"] = map[string]any{"mode": "nonlinear", "reveal": "all", "required_stop_count": 9}
		}, RuleRequiredCount, "/route/required_stop_count"},
		{"team min above max", Authoring, func(d map[string]any) {
			team := d["rules"].(map[string]any)["team"].(map[string]any)
			team["min_size"], team["max_size"] = 4, 2
		}, RuleTeamSize, "/rules/team/min_size"},
		{"choice answer not a choice", Authoring, func(d map[string]any) {
			challengeN(d, 1)["answer"] = map[string]any{"accepted_answers": []any{"patience-and-fortitude"}}
		}, RuleChoiceAnswer, "/stops/1/challenge/answer/accepted_answers/0"},
		{"reveal after itself", Authoring, func(d map[string]any) {
			stopN(d, 1)["reveal_after_stop_ids"] = []any{stopN(d, 1)["id"]}
		}, RuleDanglingStopRef, "/stops/1/reveal_after_stop_ids/0"},
		{"open polygon", Authoring, func(d map[string]any) {
			stopN(d, 0)["geofence"] = map[string]any{"shape": "polygon", "polygon": []any{
				ll(40.75, -73.97), ll(40.76, -73.97), ll(40.76, -73.98), ll(40.75, -73.98)}}
		}, RulePolygonOpen, "/stops/0/geofence/polygon"},
		{"hashes in a draft", Authoring, func(d map[string]any) {
			challengeN(d, 1)["answer"] = map[string]any{
				"accepted_answer_hashes": []any{strings.Repeat("a", 64)}, "salt": "abcdefghijklmnop"}
		}, RuleWrongForm, "/stops/1/challenge/answer"},
		{"plaintext answers in a bundle", Bundle, func(map[string]any) {}, RuleWrongForm, "/stops/1/challenge/answer"},
		{"schema error reported with pointer", Authoring, func(d map[string]any) {
			delete(d["map"].(map[string]any), "title")
		}, "required", "/map"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := seed(t)
			tc.mutate(d)
			raw, _ := json.Marshal(d)
			r := v.Validate(raw, tc.form)
			if r.Valid {
				t.Fatal("expected invalid")
			}
			if !slices.ContainsFunc(r.Issues, func(i Issue) bool {
				return i.Rule == tc.wantRule && i.Path == tc.wantPath && i.Severity == SeverityError && i.Message != ""
			}) {
				t.Errorf("want %s at %s, got %+v", tc.wantRule, tc.wantPath, r.Issues)
			}
		})
	}
}

// Negative fixtures report the specific failure, not oneOf/allOf wrappers.
func TestSchemaMessagesAreSpecific(t *testing.T) {
	v := validator(t)
	want := map[string]Issue{
		"map-future-challenge-without-fallback.json": {Path: "/stops/0/challenge", Rule: "required"},
		"map-linear-with-required-count.json":        {Path: "/route/required_stop_count", Rule: "not_allowed"},
		"map-multiple-choice-without-choices.json":   {Path: "/stops/1/challenge", Rule: "required"},
		"map-time-penalty-without-seconds.json":      {Path: "/rules/movement/rules/0", Rule: "required"},
	}
	for name, w := range want {
		r := v.Validate(read(t, repo+"/contracts/examples/invalid/"+name), Authoring)
		if len(r.Issues) != 1 || r.Issues[0].Path != w.Path || r.Issues[0].Rule != w.Rule {
			t.Errorf("%s: want one %s at %s, got %+v", name, w.Rule, w.Path, r.Issues)
		}
	}
}

func TestNotJSON(t *testing.T) {
	r := validator(t).Validate([]byte("{"), Authoring)
	if r.Valid || len(r.Issues) != 1 || r.Issues[0].Rule != "json" {
		t.Fatalf("%+v", r)
	}
}

func TestValidReportHasEmptyIssues(t *testing.T) {
	r := validator(t).Validate(read(t, repo+"/docs/seed-maps/nyc-midtown-to-the-park.json"), Authoring)
	if !r.Valid || r.Issues == nil || len(r.Issues) != 0 {
		t.Fatalf("%+v", r)
	}
}
