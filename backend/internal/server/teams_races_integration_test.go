package server

import (
	"fmt"
	"testing"
	"time"
)

const (
	atStart  = `{"location":{"lat":40.75235,"lng":-73.97745,"accuracy_m":10,"captured_at":"2026-12-08T17:00:00Z"}}`
	farAway  = `{"location":{"lat":40.70000,"lng":-74.01000,"accuracy_m":10,"captured_at":"2026-12-08T17:00:00Z"}}`
	noonInNY = "2026-12-08T17:00:00Z"
)

func (a *authHarness) setClock(rfc3339 string) {
	a.t.Helper()
	at, err := time.Parse(time.RFC3339, rfc3339)
	if err != nil {
		a.t.Fatal(err)
	}
	a.races.SetClock(func() time.Time { return at })
	a.sync.SetClock(func() time.Time { return at })
	a.boards.SetClock(func() time.Time { return at })
	a.media.SetClock(func() time.Time { return at })
}

// me returns the caller's user id.
func (a *authHarness) me(token string) string {
	a.t.Helper()
	_, m := a.do("GET", "/v1/me", token, "")
	return str(m, "id")
}

func (a *authHarness) bundleSHA(token string) string {
	a.t.Helper()
	_, b := a.do("GET", "/v1/maps/"+seedMapID+"/versions/1/bundle", token, "")
	return str(b, "bundle_sha256")
}

func TestTeamLobby(t *testing.T) {
	a := newAuthHarness(t, true)
	a.publishSeed(a.signIn("editor@example.com", "editor"))
	cap, bob, eve := a.signIn("cap@example.com"), a.signIn("bob@example.com"), a.signIn("eve@example.com")

	if code, p := a.do("POST", "/v1/teams", cap, `{"map_id":"nope","name":"Ghosts"}`); code != 404 || p["code"] != "map_not_found" {
		t.Errorf("team on unknown map: %d %v", code, p)
	}
	if code, _ := a.do("POST", "/v1/teams", "", `{"map_id":"`+seedMapID+`","name":"Anon"}`); code != 401 {
		t.Errorf("anonymous create: %d", code)
	}
	key := map[string]string{"Idempotency-Key": "0193a1c2-1111-7000-8000-000000000001"}
	code, team, _ := a.doH("POST", "/v1/teams", cap, `{"map_id":"`+seedMapID+`","name":"Park Rangers"}`, key)
	if code != 201 || team["status"] != "lobby" || team["max_size"] != float64(6) || team["active_race_id"] != nil ||
		len(team["members"].([]any)) != 1 || team["invite_url"] != "https://cityrace.app/join/"+str(team, "invite_code") {
		t.Fatalf("create: %d %v", code, team)
	}
	if code, again, _ := a.doH("POST", "/v1/teams", cap, `{"map_id":"`+seedMapID+`","name":"Park Rangers"}`, key); code != 201 || again["id"] != team["id"] {
		t.Errorf("idempotent create: %d %v", code, again)
	}
	if code, p := a.do("POST", "/v1/teams", cap, `{"map_id":"`+seedMapID+`","name":"Second"}`); code != 409 || p["code"] != "already_in_team" {
		t.Errorf("second team: %d %v", code, p)
	}
	id, path := str(team, "id"), "/v1/teams/"+str(team, "id")

	// Join by code (case-insensitive), idempotent; outsiders cannot read.
	if code, p := a.do("POST", "/v1/teams/join", bob, `{"invite_code":"ZZZZZZ"}`); code != 404 {
		t.Errorf("bad code: %d %v", code, p)
	}
	lower := fmt.Sprintf(`{"invite_code":%q}`, lowerASCII(str(team, "invite_code")))
	if code, j := a.do("POST", "/v1/teams/join", bob, lower); code != 200 || len(j["members"].([]any)) != 2 {
		t.Fatalf("join: %d %v", code, j)
	}
	if code, j := a.do("POST", "/v1/teams/join", bob, lower); code != 200 || len(j["members"].([]any)) != 2 {
		t.Errorf("join twice: %d %v", code, j)
	}
	if code, p := a.do("GET", path, eve, ""); code != 403 || p["code"] != "not_a_member" {
		t.Errorf("outsider get: %d %v", code, p)
	}
	if code, _ := a.do("GET", "/v1/teams/0193a1c2-0000-7000-8000-000000000000", eve, ""); code != 404 {
		t.Errorf("unknown team: %d", code)
	}

	// Invite code: captain only; the old code stops working.
	if code, p := a.do("POST", path+"/invite-code", bob, ""); code != 403 || p["code"] != "captain_only" {
		t.Errorf("member rotates: %d %v", code, p)
	}
	code, rotated := a.do("POST", path+"/invite-code", cap, "")
	if code != 200 || rotated["invite_code"] == team["invite_code"] {
		t.Fatalf("rotate: %d %v", code, rotated)
	}
	if code, _ := a.do("POST", "/v1/teams/join", eve, lower); code != 404 {
		t.Errorf("old code still works: %d", code)
	}

	// Ready needs the right bundle hash.
	sha := a.bundleSHA(bob)
	other := sha[:63] + "0" // a different hash, whatever the real one ends in
	if sha[63] == '0' {
		other = sha[:63] + "1"
	}
	if code, p := a.do("PUT", path+"/ready", bob, `{"ready":true,"bundle_sha256":"`+other+`"}`); code != 409 || p["code"] != "bundle_mismatch" {
		t.Errorf("wrong bundle: %d %v", code, p)
	}
	if code, r := a.do("PUT", path+"/ready", bob, `{"ready":true,"bundle_sha256":"`+sha+`"}`); code != 200 || r["members"].([]any)[1].(map[string]any)["ready"] != true {
		t.Errorf("ready: %d %v", code, r)
	}
	if code, _ := a.do("PUT", path+"/ready", eve, `{"ready":true,"bundle_sha256":"`+sha+`"}`); code != 403 {
		t.Errorf("outsider ready: %d", code)
	}

	// Removal: members cannot remove others; captain leaving promotes; last one out disbands.
	capID, bobID := a.me(cap), a.me(bob)
	if code, _ := a.do("DELETE", path+"/members/"+capID, bob, ""); code != 403 {
		t.Errorf("member removes captain: %d", code)
	}
	if code, _ := a.do("DELETE", path+"/members/"+capID, cap, ""); code != 204 {
		t.Errorf("captain leaves: %d", code)
	}
	if code, g := a.do("GET", path, bob, ""); code != 200 || g["members"].([]any)[0].(map[string]any)["role"] != "captain" {
		t.Errorf("promotion: %d %v", code, g)
	}
	if code, _ := a.do("DELETE", path+"/members/"+bobID, bob, ""); code != 204 {
		t.Errorf("last member leaves: %d", code)
	}
	var status string
	if err := a.pool.QueryRow(t.Context(), `SELECT status FROM teams WHERE id = $1`, id).Scan(&status); err != nil || status != "disbanded" {
		t.Errorf("team status %q %v", status, err)
	}
	if code, _ := a.do("POST", "/v1/teams", cap, `{"map_id":"`+seedMapID+`","name":"Round Two"}`); code != 201 {
		t.Errorf("new team after leaving: %d", code)
	}
}

func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func TestRaceLifecycle(t *testing.T) {
	a := newAuthHarness(t, true)
	a.publishSeed(a.signIn("editor@example.com", "editor"))
	a.setClock(noonInNY)
	cap, bob, eve := a.signIn("cap@example.com"), a.signIn("bob@example.com"), a.signIn("eve@example.com")
	create := `{"map_id":"` + seedMapID + `","map_version":1}`

	// Solo: create, read, start checks, start, time-out.
	if code, p := a.do("POST", "/v1/races", eve, `{"map_id":"`+seedMapID+`","map_version":9}`); code != 404 {
		t.Errorf("unknown version: %d %v", code, p)
	}
	code, solo := a.do("POST", "/v1/races", eve, create)
	if code != 201 || solo["status"] != "lobby" || solo["team_id"] != nil || len(solo["participant_user_ids"].([]any)) != 1 ||
		solo["stops"].([]any)[0].(map[string]any)["state"] != "visible" || solo["stops"].([]any)[1].(map[string]any)["state"] != "locked" {
		t.Fatalf("solo create: %d %v", code, solo)
	}
	if code, p := a.do("POST", "/v1/races", eve, create); code != 409 || p["code"] != "race_exists" {
		t.Errorf("second open solo race: %d %v", code, p)
	}
	soloPath := "/v1/races/" + str(solo, "id")
	if code, _ := a.do("GET", soloPath, bob, ""); code != 403 {
		t.Errorf("stranger reads race: %d", code)
	}
	if code, _ := a.do("POST", soloPath+"/start", bob, atStart); code != 403 {
		t.Errorf("stranger starts race: %d", code)
	}
	if code, p := a.do("POST", soloPath+"/start", eve, farAway); code != 409 || p["code"] != "outside_start_area" {
		t.Errorf("start from far away: %d %v", code, p)
	}
	a.setClock("2026-12-08T04:00:00Z") // 11 PM in New York: outside 08:00-18:00
	if code, p := a.do("POST", soloPath+"/start", eve, atStart); code != 409 || p["code"] != "map_unavailable" {
		t.Errorf("start at night: %d %v", code, p)
	}
	a.setClock(noonInNY)
	key := map[string]string{"Idempotency-Key": "0193a1c2-2222-7000-8000-000000000002"}
	code, started, _ := a.doH("POST", soloPath+"/start", eve, atStart, key)
	if code != 200 || started["status"] != "in_progress" || started["started_at"] != noonInNY || started["time_limit_at"] != "2026-12-08T21:00:00Z" {
		t.Fatalf("start: %d %v", code, started)
	}
	if code, again, _ := a.doH("POST", soloPath+"/start", eve, atStart, key); code != 200 || again["started_at"] != noonInNY {
		t.Errorf("idempotent start: %d %v", code, again)
	}
	if code, p := a.do("POST", soloPath+"/start", eve, atStart); code != 409 || p["code"] != "already_started" {
		t.Errorf("start twice: %d %v", code, p)
	}
	a.setClock("2026-12-08T21:00:01Z")
	if code, late := a.do("GET", soloPath, eve, ""); code != 200 || late["status"] != "timed_out" || late["finished_at"] != "2026-12-08T21:00:00Z" ||
		late["leaderboard_eligible"] != false || late["ineligible_reason"] != "timed_out" {
		t.Errorf("time-out: %d %v", code, late)
	}
	if code, p := a.do("POST", soloPath+"/abandon", eve, ""); code != 409 || p["code"] != "race_closed" {
		t.Errorf("abandon after time-out: %d %v", code, p)
	}
	a.setClock(noonInNY)

	// Team: captain creates, everyone must be ready on the pinned bundle.
	_, team := a.do("POST", "/v1/teams", cap, `{"map_id":"`+seedMapID+`","name":"Park Rangers"}`)
	teamPath := "/v1/teams/" + str(team, "id")
	a.do("POST", "/v1/teams/join", bob, `{"invite_code":"`+str(team, "invite_code")+`"}`)
	teamRace := `{"map_id":"` + seedMapID + `","map_version":1,"team_id":"` + str(team, "id") + `"}`
	if code, p := a.do("POST", "/v1/races", bob, teamRace); code != 403 || p["code"] != "captain_only" {
		t.Errorf("member creates team race: %d %v", code, p)
	}
	code, race := a.do("POST", "/v1/races", cap, teamRace)
	if code != 201 || race["team_id"] != team["id"] || len(race["participant_user_ids"].([]any)) != 2 {
		t.Fatalf("team race: %d %v", code, race)
	}
	if code, p := a.do("POST", "/v1/races", cap, teamRace); code != 409 || p["code"] != "race_exists" {
		t.Errorf("second team race: %d %v", code, p)
	}
	racePath := "/v1/races/" + str(race, "id")
	if code, g := a.do("GET", teamPath, bob, ""); code != 200 || g["active_race_id"] != race["id"] {
		t.Errorf("team shows race: %d %v", code, g)
	}
	sha := a.bundleSHA(cap)
	ready := `{"ready":true,"bundle_sha256":"` + sha + `"}`
	a.do("PUT", teamPath+"/ready", cap, ready)
	if code, p := a.do("POST", racePath+"/start", cap, atStart); code != 409 || p["code"] != "members_not_ready" {
		t.Errorf("start before all ready: %d %v", code, p)
	}
	a.do("PUT", teamPath+"/ready", bob, ready)
	if code, p := a.do("POST", racePath+"/start", bob, atStart); code != 403 || p["code"] != "captain_only" {
		t.Errorf("member starts: %d %v", code, p)
	}
	if code, s := a.do("POST", racePath+"/start", cap, atStart); code != 200 || s["status"] != "in_progress" {
		t.Fatalf("team start: %d %v", code, s)
	}
	if code, g := a.do("GET", teamPath, bob, ""); code != 200 || g["status"] != "racing" {
		t.Errorf("team racing: %d %v", code, g)
	}
	if code, p := a.do("POST", "/v1/teams/join", eve, `{"invite_code":"`+str(team, "invite_code")+`"}`); code != 409 || p["code"] != "team_locked" {
		t.Errorf("join a racing team: %d %v", code, p)
	}
	if code, p := a.do("DELETE", teamPath+"/members/"+a.me(bob), bob, ""); code != 409 || p["code"] != "team_locked" {
		t.Errorf("leave mid-race: %d %v", code, p)
	}

	// Abandon: captain only; team returns to the lobby with ready cleared.
	if code, _ := a.do("POST", racePath+"/abandon", bob, ""); code != 403 {
		t.Errorf("member abandons: %d", code)
	}
	if code, ab := a.do("POST", racePath+"/abandon", cap, ""); code != 200 || ab["status"] != "abandoned" || ab["ineligible_reason"] != "abandoned" {
		t.Errorf("abandon: %d %v", code, ab)
	}
	if code, ab := a.do("POST", racePath+"/abandon", cap, ""); code != 200 || ab["status"] != "abandoned" {
		t.Errorf("abandon twice: %d %v", code, ab)
	}
	if code, g := a.do("GET", teamPath, bob, ""); code != 200 || g["status"] != "lobby" || g["active_race_id"] != nil ||
		g["members"].([]any)[0].(map[string]any)["ready"] != false {
		t.Errorf("team after abandon: %d %v", code, g)
	}
	if code, _ := a.do("GET", "/v1/races/0193a1c2-0000-7000-8000-000000000000", cap, ""); code != 404 {
		t.Errorf("unknown race: %d", code)
	}
}
