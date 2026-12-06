package server

import (
	"strings"
	"testing"
)

func TestCatalogue(t *testing.T) {
	a := newAuthHarness(t, true)
	ed := a.signIn("editor@example.com", "editor")
	player := a.signIn("player@example.com")

	if code, l := a.do("GET", "/v1/maps", player, ""); code != 200 || len(l["items"].([]any)) != 0 {
		t.Fatalf("empty catalogue: %d %v", code, l)
	}
	if code, _ := a.do("GET", "/v1/maps", "", ""); code != 401 {
		t.Errorf("anonymous catalogue: %d", code)
	}
	a.publishSeed(ed)

	// Catalogue: card fields, near sorting distance, city filter, paging.
	code, l := a.do("GET", "/v1/maps?near=40.7527,-73.9772", player, "") // Grand Central
	items := l["items"].([]any)
	if code != 200 || len(items) != 1 {
		t.Fatalf("catalogue: %d %v", code, l)
	}
	c := items[0].(map[string]any)
	if c["map_id"] != seedMapID || c["version"] != float64(1) || c["title"] != "Midtown to the Park" ||
		c["stop_count"].(float64) < 2 || c["bundle_bytes"].(float64) <= 0 || c["distance_m"].(float64) > 500 ||
		!strings.Contains(str(c, "cover_url"), "X-Amz-Signature") || c["best_time_seconds"] != nil {
		t.Errorf("card: %v", c)
	}
	if strings.Contains(mustMarshal(t, l), "accepted_answers") {
		t.Error("catalogue leaks answers")
	}
	if _, l := a.do("GET", "/v1/maps?city=Chicago", player, ""); len(l["items"].([]any)) != 0 {
		t.Errorf("city filter: %v", l)
	}
	if _, l := a.do("GET", "/v1/maps?city=new%20york%20city&limit=1", player, ""); len(l["items"].([]any)) != 1 || l["next_cursor"] != nil {
		t.Errorf("city filter (case-insensitive), last page: %v", l)
	}
	if code, l := a.do("GET", "/v1/maps?near=91,0", player, ""); code != 200 || l["items"].([]any)[0].(map[string]any)["distance_m"] != nil {
		t.Errorf("out-of-range near is ignored: %d %v", code, l)
	}
	if code, m := a.do("GET", "/v1/maps/"+seedMapID, player, ""); code != 200 || m["map_id"] != seedMapID || m["distance_m"] != nil {
		t.Errorf("get map: %d %v", code, m)
	}
	if code, _ := a.do("GET", "/v1/maps/nope", player, ""); code != 404 {
		t.Errorf("unknown map: %d", code)
	}

	// Retired: the map leaves the catalogue.
	if code, _ := a.do("PATCH", "/v1/admin/maps/"+seedMapID+"/versions/1", ed, `{"status":"retired"}`); code != 200 {
		t.Fatalf("retire: %d", code)
	}
	if _, l := a.do("GET", "/v1/maps", player, ""); len(l["items"].([]any)) != 0 {
		t.Errorf("retired map still listed: %v", l)
	}
	if code, _ := a.do("GET", "/v1/maps/"+seedMapID, player, ""); code != 404 {
		t.Errorf("retired map card: %d", code)
	}
}
