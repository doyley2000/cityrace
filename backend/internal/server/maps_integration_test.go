package server

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

const seedMapID = "nyc-midtown-to-the-park"

// signIn returns an access token from dev login with the given roles.
func (a *authHarness) signIn(email string, roles ...string) string {
	a.t.Helper()
	if roles == nil {
		roles = []string{}
	}
	body, _ := json.Marshal(map[string]any{"email": email, "roles": roles})
	code, s := a.do("POST", "/v1/auth/dev", "", string(body))
	if code != 200 {
		a.t.Fatalf("dev login: %d %v", code, s)
	}
	return str(s, "access_token")
}

// adoptSeedAssets gives every seed asset a verified placeholder upload, as cmd/seed does locally.
func (a *authHarness) adoptSeedAssets() {
	a.t.Helper()
	var d struct {
		Assets []struct {
			ID         string `json:"id"`
			Kind       string `json:"kind"`
			MimeType   string `json:"mime_type"`
			StorageKey string `json:"storage_key"`
		} `json:"assets"`
	}
	if err := json.Unmarshal([]byte(seedDraft(a.t)), &d); err != nil {
		a.t.Fatal(err)
	}
	for _, x := range d.Assets {
		if err := a.assets.Adopt(a.t.Context(), seedMapID, x.ID, x.Kind, x.MimeType, x.StorageKey, true); err != nil {
			a.t.Fatal(err)
		}
	}
}

func seedDraft(t *testing.T) string {
	b, err := os.ReadFile("../../../docs/seed-maps/" + seedMapID + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return strings.Replace(string(b), `"version": 1`, `"version": 0`, 1)
}

func TestAdminMapsLifecycle(t *testing.T) {
	a := newAuthHarness(t, true)
	ed := a.signIn("editor@example.com", "editor")
	player := a.signIn("player@example.com")

	// Role and auth checks.
	if code, p := a.do("GET", "/v1/admin/maps", player, ""); code != 403 || p["code"] != "forbidden" {
		t.Fatalf("player listing maps: %d %v", code, p)
	}
	if code, _ := a.do("GET", "/v1/admin/maps", "", ""); code != 401 {
		t.Errorf("anonymous listing maps: %d", code)
	}

	// Create with the seed as the draft; ETag comes back.
	code, m, h := a.doH("POST", "/v1/admin/maps", ed, `{"map_id":"`+seedMapID+`","draft":`+seedDraft(t)+`}`, nil)
	if code != 201 || m["status"] != "draft" || m["title"] != "Midtown to the Park" || h.Get("ETag") != `"r1"` {
		t.Fatalf("create: %d %v %v", code, m, h)
	}
	if m["validation"].(map[string]any)["valid"] != true {
		t.Errorf("seed draft should validate: %v", m["validation"])
	}
	if code, p := a.do("POST", "/v1/admin/maps", ed, `{"map_id":"`+seedMapID+`"}`); code != 409 || p["code"] != "map_exists" {
		t.Errorf("duplicate create: %d %v", code, p)
	}
	if code, p := a.do("POST", "/v1/admin/maps", ed, `{"map_id":"remix","clone_from":{"map_id":"nope","version":1}}`); code != 422 {
		t.Errorf("clone of missing version: %d %v", code, p)
	}

	// Save: needs If-Match (428); stale tag (412); unknown map (404); broken draft saves with issues.
	path := "/v1/admin/maps/" + seedMapID
	if code, p, _ := a.doH("PUT", path+"/draft", ed, seedDraft(t), nil); code != 428 || p["code"] != "if_match_required" {
		t.Errorf("save without If-Match: %d %v", code, p)
	}
	if code, _, _ := a.doH("PUT", path+"/draft", ed, seedDraft(t), map[string]string{"If-Match": `"r7"`}); code != 412 {
		t.Errorf("stale save: %d", code)
	}
	if code, _, _ := a.doH("PUT", "/v1/admin/maps/nope/draft", ed, seedDraft(t), map[string]string{"If-Match": `"r1"`}); code != 404 {
		t.Errorf("save unknown map: %d", code)
	}
	broken := strings.Replace(seedDraft(t), `"patience-fortitude"]`, `"patience-and-fortitude"]`, 1)
	code, saved, h := a.doH("PUT", path+"/draft", ed, broken, map[string]string{"If-Match": `"r1"`})
	if code != 200 || h.Get("ETag") != `"r2"` {
		t.Fatalf("save: %d %v", code, saved)
	}
	val := saved["validation"].(map[string]any)
	if val["valid"] != false || val["issues"].([]any)[0].(map[string]any)["rule"] != "choice_answer" {
		t.Errorf("broken draft report: %v", val)
	}

	// Validate endpoint agrees; publish refuses with the issues.
	if code, r := a.do("POST", path+"/validate", ed, ""); code != 200 || r["valid"] != false {
		t.Errorf("validate: %d %v", code, r)
	}
	code, p, _ := a.doH("POST", path+"/publish", ed, "", map[string]string{"If-Match": `"r2"`})
	if code != 422 || p["code"] != "draft_invalid" || len(p["errors"].([]any)) == 0 {
		t.Errorf("publish invalid: %d %v", code, p)
	}

	// Fix the draft; publishing still needs its assets uploaded.
	if code, _, _ := a.doH("PUT", path+"/draft", ed, seedDraft(t), map[string]string{"If-Match": `"r2"`}); code != 200 {
		t.Fatalf("fix save: %d", code)
	}
	code, p, _ = a.doH("POST", path+"/publish", ed, "", map[string]string{"If-Match": `"r3"`})
	if code != 422 || p["code"] != "draft_invalid" || p["errors"].([]any)[0].(map[string]any)["rule"] != "asset_not_uploaded" {
		t.Errorf("publish without uploaded assets: %d %v", code, p)
	}
	a.adoptSeedAssets()
	if code, p, _ := a.doH("POST", path+"/publish", ed, "", nil); code != 428 {
		t.Errorf("publish without If-Match: %d %v", code, p)
	}
	code, v1, _ := a.doH("POST", path+"/publish", ed, `{"release_notes":"Launch"}`, map[string]string{"If-Match": `"r3"`})
	if code != 201 || v1["version"] != float64(1) || v1["status"] != "current" || v1["release_notes"] != "Launch" {
		t.Fatalf("publish: %d %v", code, v1)
	}
	if code, p, _ := a.doH("POST", path+"/publish", ed, "", map[string]string{"If-Match": `"r3"`}); code != 409 || p["code"] != "already_published" {
		t.Errorf("republish: %d %v", code, p)
	}

	// Versions: list, get (authoring form with version 1), retire.
	if code, l := a.do("GET", path+"/versions", ed, ""); code != 200 || len(l["items"].([]any)) != 1 {
		t.Errorf("versions: %d %v", code, l)
	}
	code, got := a.do("GET", path+"/versions/1", ed, "")
	if code != 200 || got["document"].(map[string]any)["map"].(map[string]any)["version"] != float64(1) {
		t.Errorf("get version: %d", code)
	}
	if code, _ := a.do("GET", path+"/versions/5", ed, ""); code != 404 {
		t.Errorf("missing version: %d", code)
	}
	if code, v := a.do("PATCH", path+"/versions/1", ed, `{"status":"retired"}`); code != 200 || v["status"] != "retired" {
		t.Errorf("retire: %d %v", code, v)
	}

	// Map summary reflects all of it.
	code, m = a.do("GET", path, ed, "")
	if code != 200 || m["status"] != "published" || m["current_version"] != nil || m["draft_has_unpublished_changes"] != false {
		t.Errorf("get map: %d %v", code, m)
	}
	if code, l := a.do("GET", "/v1/admin/maps?q=park", ed, ""); code != 200 || len(l["items"].([]any)) != 1 {
		t.Errorf("search: %d %v", code, l)
	}

	// Archive, then edits conflict.
	if code, _ := a.do("DELETE", path, ed, ""); code != 204 {
		t.Errorf("archive: %d", code)
	}
	if code, p := a.do("PATCH", path+"/versions/1", ed, `{"status":"current"}`); code != 409 || p["code"] != "map_archived" {
		t.Errorf("status change on archived map: %d %v", code, p)
	}
	if code, _ := a.do("DELETE", "/v1/admin/maps/nope", ed, ""); code != 404 {
		t.Errorf("archive unknown: %d", code)
	}
}

// Drafts may be incomplete: a new map's skeleton and a half-written draft both
// save and load within the contract, with the report listing what publishing needs.
func TestAdminIncompleteDraft(t *testing.T) {
	a := newAuthHarness(t, true)
	ed := a.signIn("editor@example.com", "editor")

	code, m, h := a.doH("POST", "/v1/admin/maps", ed, `{"map_id":"work-in-progress"}`, nil)
	if code != 201 || m["validation"].(map[string]any)["valid"] != false {
		t.Fatalf("create skeleton: %d %v", code, m)
	}
	half := `{"schema_version":"1.0.0","map":{"id":"work-in-progress","title":{"en-US":"WIP"}},"stops":[]}`
	code, saved, _ := a.doH("PUT", "/v1/admin/maps/work-in-progress/draft", ed, half, map[string]string{"If-Match": h.Get("ETag")})
	if code != 200 || saved["validation"].(map[string]any)["valid"] != false {
		t.Fatalf("save half draft: %d %v", code, saved)
	}
	code, m = a.do("GET", "/v1/admin/maps/work-in-progress", ed, "")
	if code != 200 || m["title"] != "WIP" || m["draft"].(map[string]any)["route"] != nil {
		t.Errorf("get half draft: %d %v", code, m)
	}
}
