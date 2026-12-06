package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// publishSeed creates the seed map with placeholder assets and publishes v1.
func (a *authHarness) publishSeed(ed string) {
	a.t.Helper()
	code, _, h := a.doH("POST", "/v1/admin/maps", ed, `{"map_id":"`+seedMapID+`","draft":`+seedDraft(a.t)+`}`, nil)
	if code != 201 {
		a.t.Fatalf("create: %d", code)
	}
	a.adoptSeedAssets()
	if code, p, _ := a.doH("POST", "/v1/admin/maps/"+seedMapID+"/publish", ed, "", map[string]string{"If-Match": h.Get("ETag")}); code != 201 {
		a.t.Fatalf("publish: %d %v", code, p)
	}
}

func TestRaceBundle(t *testing.T) {
	a := newAuthHarness(t, true)
	ed := a.signIn("editor@example.com", "editor")
	player := a.signIn("player@example.com")
	a.publishSeed(ed)

	// Bundle: hashed answers, presigned asset URIs, ETag and 304.
	path := "/v1/maps/" + seedMapID + "/versions/1/bundle"
	code, b, h := a.doH("GET", path, player, "", nil)
	if code != 200 || h.Get("ETag") != `"`+str(b, "bundle_sha256")+`"` {
		t.Fatalf("bundle: %d %v %v", code, h, b)
	}
	raw := mustMarshal(t, b)
	if strings.Contains(raw, "accepted_answers\"") || strings.Contains(raw, "storage_key") || !strings.Contains(raw, "accepted_answer_hashes") {
		t.Error("bundle must carry hashes only, and no storage keys")
	}
	assets := b["assets"].([]any)
	first := assets[0].(map[string]any)
	if len(assets) == 0 || !strings.Contains(str(first, "uri"), "X-Amz-Expires=86400") || len(str(first, "sha256")) != 64 {
		t.Errorf("manifest: %v", first)
	}
	req, _ := http.NewRequestWithContext(t.Context(), "GET", str(first, "uri"), nil)
	res, err := http.DefaultClient.Do(req) // the presigned URL really downloads the asset
	if err != nil || res.StatusCode != 200 {
		t.Errorf("download %v: %v %v", first["id"], res, err)
	} else {
		_ = res.Body.Close()
	}
	// The same version downloads with the same bundle_sha256 (stable for setReady).
	if _, b2, _ := a.doH("GET", path, player, "", nil); b2["bundle_sha256"] != b["bundle_sha256"] {
		t.Error("bundle_sha256 changed between downloads")
	}
	if code, _, _ := a.doH("GET", path, player, "", map[string]string{"If-None-Match": h.Get("ETag")}); code != 304 {
		t.Errorf("conditional GET: %d", code)
	}
	if code, _, _ := a.doH("GET", path, player, "", map[string]string{"If-None-Match": `"other"`}); code != 200 {
		t.Errorf("conditional GET, other tag: %d", code)
	}
	if code, _ := a.do("GET", "/v1/maps/"+seedMapID+"/versions/2/bundle", player, ""); code != 404 {
		t.Errorf("unpublished version: %d", code)
	}

	// Retired: bundle 410.
	if code, _ := a.do("PATCH", "/v1/admin/maps/"+seedMapID+"/versions/1", ed, `{"status":"retired"}`); code != 200 {
		t.Fatalf("retire: %d", code)
	}
	if code, p := a.do("GET", path, player, ""); code != 410 || p["code"] != "version_retired" {
		t.Errorf("retired bundle: %d %v", code, p)
	}
}

func mustMarshal(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
