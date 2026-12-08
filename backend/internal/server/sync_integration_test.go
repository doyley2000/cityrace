package server

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/uuid"
)

const (
	stopClock, stopLions, stopAtlas, stopAngel = "grand-central-clock", "nypl-lions", "atlas-rockefeller", "bethesda-angel"
	halfPastNoon                               = "2026-12-08T17:30:00Z"
)

var stopFix = map[string][2]float64{
	stopClock: {40.75272, -73.97722}, stopLions: {40.7531, -73.9817}, stopAtlas: {40.75898, -73.97738}, stopAngel: {40.77396, -73.97085},
}

func newID() string { return uuid.Must(uuid.NewV7()).String() }

// ev builds a race event; kv are extra fields.
func ev(typ string, ms int, kv ...any) map[string]any {
	e := map[string]any{"event_id": newID(), "type": typ, "occurred_at": noonInNY, "monotonic_ms": ms}
	for i := 0; i < len(kv); i += 2 {
		e[kv[i].(string)] = kv[i+1]
	}
	return e
}

func fixAt(stop string) map[string]any {
	p := stopFix[stop]
	return map[string]any{"lat": p[0], "lng": p[1], "accuracy_m": 8, "captured_at": noonInNY}
}

func unlock(ms int, stop string) map[string]any {
	return ev("stop_unlocked", ms, "stop_id", stop, "method", "geofence", "location", fixAt(stop))
}

func answer(ms int, stop string, kv ...any) map[string]any {
	return ev("challenge_attempt", ms, append([]any{"stop_id", stop, "attempt", 1}, kv...)...)
}

func ids(events ...map[string]any) []any {
	out := make([]any, len(events))
	for i, e := range events {
		out[i] = e["event_id"]
	}
	return out
}

func (a *authHarness) syncBatch(token, race, device string, events []map[string]any, crumbs ...map[string]any) (int, map[string]any) {
	a.t.Helper()
	if events == nil {
		events = []map[string]any{}
	}
	req := map[string]any{"device_id": device, "batch_id": newID(), "events": events}
	if len(crumbs) > 0 {
		req["breadcrumbs"] = crumbs
	}
	body := mustMarshal(a.t, req)
	return a.do("POST", "/v1/races/"+race+"/sync", token, string(body))
}

// soloRace publishes the seed and starts a solo race at noon for a new user.
func (a *authHarness) soloRace(email string) (token, race string) {
	a.t.Helper()
	token = a.signIn(email)
	_, r := a.do("POST", "/v1/races", token, `{"map_id":"`+seedMapID+`","map_version":1}`)
	race = str(r, "id")
	if code, s := a.do("POST", "/v1/races/"+race+"/start", token, atStart); code != 200 {
		a.t.Fatalf("start: %d %v", code, s)
	}
	return token, race
}

func stopStates(race map[string]any) string {
	out := ""
	for _, s := range race["stops"].([]any) {
		out += s.(map[string]any)["state"].(string) + " "
	}
	return out
}

func TestSyncSoloRace(t *testing.T) {
	a := newAuthHarness(t, true)
	a.publishSeed(a.signIn("editor@example.com", "editor"))
	a.setClock(noonInNY)
	eve, race := a.soloRace("eve@example.com")
	device := newID()
	a.setClock(halfPastNoon)

	// First batch: arrive, take a hint, one wrong answer, then the right one.
	early := unlock(50_000, stopLions) // out of order on a linear route
	u1, hint := unlock(60_000, stopClock), ev("hint_used", 70_000, "stop_id", stopClock, "hint_index", 0)
	wrong, right := answer(80_000, stopClock, "answer_text", "5"), answer(90_000, stopClock, "answer_text", " Four ")
	future := unlock(3*3600_000, stopLions) // the race is 30 minutes old
	// Deliberately shuffled: the server orders by monotonic_ms.
	code, res := a.syncBatch(eve, race, device, []map[string]any{right, future, u1, wrong, early, hint})
	if code != 200 || fmt.Sprint(res["accepted_event_ids"]) != fmt.Sprint(ids(u1, hint, wrong, right)) || len(res["duplicate_event_ids"].([]any)) != 0 {
		t.Fatalf("first batch: %d %v", code, res)
	}
	rej := res["rejected"].([]any)
	if len(rej) != 2 || rej[0].(map[string]any)["code"] != "out_of_order" || rej[1].(map[string]any)["code"] != "implausible_time" {
		t.Errorf("rejected: %v", rej)
	}
	r := res["race"].(map[string]any)
	first := r["stops"].([]any)[0].(map[string]any)
	if r["status"] != "in_progress" || r["penalty_seconds"] != float64(90) || stopStates(r) != "completed visible locked locked " ||
		first["unlock_method"] != "geofence" || first["unlocked_at"] != "2026-12-08T17:01:00Z" || first["completed_at"] != "2026-12-08T17:01:30Z" ||
		first["attempts"] != float64(2) || first["hints_used"] != float64(1) || len(r["penalties"].([]any)) != 2 || res["sync_cursor"] == "" {
		t.Errorf("race after first batch: %v", r)
	}

	// Re-sending is safe.
	if code, again := a.syncBatch(eve, race, device, []map[string]any{u1, right}); code != 200 ||
		len(again["duplicate_event_ids"].([]any)) != 2 || len(again["accepted_event_ids"].([]any)) != 0 ||
		again["race"].(map[string]any)["penalty_seconds"] != float64(90) {
		t.Errorf("resend: %d %v", code, again)
	}

	// The rest of the route, gzipped: multiple choice, photo, polygon geofence, finish.
	rest := []map[string]any{
		unlock(400_000, stopLions), answer(410_000, stopLions, "choice_id", "patience-fortitude"),
		unlock(800_000, stopAtlas), answer(810_000, stopAtlas, "media_id", newID(), "client_verdict", "pending"),
		unlock(1_400_000, stopAngel), answer(1_410_000, stopAngel, "answer_text", "The Croton Aqueduct"),
		ev("race_finished", 1_500_999, "final_stop_id", stopAngel), ev("movement_warning_ack", 1_600_000, "activity", "automotive"),
	}
	var zipped bytes.Buffer
	zw := gzip.NewWriter(&zipped)
	_ = json.NewEncoder(zw).Encode(map[string]any{"device_id": device, "batch_id": newID(), "events": rest})
	_ = zw.Close()
	code, res, _ = a.doH("POST", "/v1/races/"+race+"/sync", eve, zipped.String(), map[string]string{"Content-Encoding": "gzip"})
	r, _ = res["race"].(map[string]any)
	if code != 200 || len(res["accepted_event_ids"].([]any)) != 7 || res["rejected"].([]any)[0].(map[string]any)["code"] != "after_finish" ||
		r["status"] != "finished" || r["finished_at"] != "2026-12-08T17:25:00Z" || r["raw_elapsed_seconds"] != float64(1500) ||
		r["adjusted_elapsed_seconds"] != float64(1590) || r["leaderboard_eligible"] != true || stopStates(r) != "completed completed completed completed " {
		t.Fatalf("finish: %d %v", code, res)
	}
	if code, g := a.do("GET", "/v1/races/"+race, eve, ""); code != 200 || g["status"] != "finished" || g["adjusted_elapsed_seconds"] != float64(1590) {
		t.Errorf("get after finish: %d %v", code, g)
	}

	// Late uploads are taken for 24 hours, then the race is closed.
	a.setClock("2026-12-09T17:20:00Z")
	if code, late := a.syncBatch(eve, race, device, nil); code != 200 || late["race"].(map[string]any)["status"] != "finished" {
		t.Errorf("sync inside the window: %d %v", code, late)
	}
	a.setClock("2026-12-09T17:30:00Z")
	if code, p := a.syncBatch(eve, race, device, nil); code != 409 || p["code"] != "race_closed" {
		t.Errorf("sync after the window: %d %v", code, p)
	}
}

func TestSyncRefusals(t *testing.T) {
	a := newAuthHarness(t, true)
	a.publishSeed(a.signIn("editor@example.com", "editor"))
	a.setClock(noonInNY)
	eve, race := a.soloRace("eve@example.com")
	bob, device := a.signIn("bob@example.com"), newID()

	if code, p := a.syncBatch(eve, "0193a1c2-0000-7000-8000-000000000000", device, nil); code != 404 || p["code"] != "race_not_found" {
		t.Errorf("unknown race: %d %v", code, p)
	}
	if code, p := a.syncBatch(bob, race, device, nil); code != 403 || p["code"] != "not_a_participant" {
		t.Errorf("stranger: %d %v", code, p)
	}
	if code, _ := a.syncBatch("", race, device, nil); code != 401 {
		t.Errorf("anonymous: %d", code)
	}
	if code, _ := a.syncBatch(eve, race, device, nil); code != 200 {
		t.Errorf("first device: %d", code)
	}
	if code, p := a.syncBatch(eve, race, newID(), nil); code != 409 || p["code"] != "device_mismatch" {
		t.Errorf("second device: %d %v", code, p)
	}
	_, lobby := a.do("POST", "/v1/races", bob, `{"map_id":"`+seedMapID+`","map_version":1}`)
	if code, p := a.syncBatch(bob, str(lobby, "id"), device, nil); code != 409 || p["code"] != "race_not_started" {
		t.Errorf("sync in the lobby: %d %v", code, p)
	}
}

// A finish recorded before the limit but uploaded after the race was timed out still counts.
func TestSyncLateFinish(t *testing.T) {
	a := newAuthHarness(t, true)
	a.publishSeed(a.signIn("editor@example.com", "editor"))
	a.setClock(noonInNY)
	eve, race := a.soloRace("eve@example.com")
	device := newID()
	a.setClock(halfPastNoon)
	route := []map[string]any{
		unlock(60_000, stopClock), answer(90_000, stopClock, "answer_text", "4"),
		unlock(400_000, stopLions), answer(410_000, stopLions, "choice_id", "patience-fortitude"),
		unlock(800_000, stopAtlas), answer(810_000, stopAtlas, "media_id", newID()),
		unlock(1_400_000, stopAngel), answer(1_410_000, stopAngel, "answer_text", "croton"),
	}
	if code, res := a.syncBatch(eve, race, device, route); code != 200 || len(res["accepted_event_ids"].([]any)) != 8 {
		t.Fatalf("route: %d %v", code, res)
	}
	a.setClock("2026-12-08T21:10:00Z") // limit was 21:00
	if code, g := a.do("GET", "/v1/races/"+race, eve, ""); code != 200 || g["status"] != "timed_out" {
		t.Fatalf("time-out: %d %v", code, g)
	}
	code, res := a.syncBatch(eve, race, device, []map[string]any{ev("race_finished", 1_420_000)})
	if r := res["race"].(map[string]any); code != 200 || r["status"] != "finished" || r["finished_at"] != "2026-12-08T17:23:40Z" || r["ineligible_reason"] != nil {
		t.Errorf("late finish: %d %v", code, res)
	}

	// Without a finish the race times out at sync, at the limit.
	a.setClock(noonInNY)
	bob, slow := a.soloRace("bob@example.com")
	a.setClock("2026-12-08T21:00:00Z")
	code, res = a.syncBatch(bob, slow, device, []map[string]any{unlock(60_000, stopClock)})
	if r := res["race"].(map[string]any); code != 200 || r["status"] != "timed_out" || r["finished_at"] != "2026-12-08T21:00:00Z" || stopStates(r) != "unlocked locked locked locked " {
		t.Errorf("time-out at sync: %d %v", code, res)
	}
}

func TestSyncTeamRules(t *testing.T) {
	a := newAuthHarness(t, true)
	a.publishSeed(a.signIn("editor@example.com", "editor"))
	a.setClock(noonInNY)
	cap, bob := a.signIn("cap@example.com"), a.signIn("bob@example.com")
	_, team := a.do("POST", "/v1/teams", cap, `{"map_id":"`+seedMapID+`","name":"Park Rangers"}`)
	a.do("POST", "/v1/teams/join", bob, `{"invite_code":"`+str(team, "invite_code")+`"}`)
	_, r := a.do("POST", "/v1/races", cap, `{"map_id":"`+seedMapID+`","map_version":1,"team_id":"`+str(team, "id")+`"}`)
	race, ready := str(r, "id"), `{"ready":true,"bundle_sha256":"`+a.bundleSHA(cap)+`"}`
	a.do("PUT", "/v1/teams/"+str(team, "id")+"/ready", cap, ready)
	a.do("PUT", "/v1/teams/"+str(team, "id")+"/ready", bob, ready)
	if code, s := a.do("POST", "/v1/races/"+race+"/start", cap, atStart); code != 200 {
		t.Fatalf("start: %d %v", code, s)
	}
	capDev, bobDev := newID(), newID()
	stop := func(res map[string]any, i int) map[string]any {
		return res["race"].(map[string]any)["stops"].([]any)[i].(map[string]any)
	}

	// all_active_members: one check-in is not enough while the other racer is active.
	a.setClock("2026-12-08T17:02:00Z")
	a.syncBatch(bob, race, bobDev, nil) // bob is heard from, but is not at the stop
	_, res := a.syncBatch(cap, race, capDev, []map[string]any{unlock(60_000, stopClock), answer(61_000, stopClock, "answer_text", "4")})
	if s := stop(res, 0); s["state"] != "visible" || len(s["checkin_satisfied_user_ids"].([]any)) != 1 || res["rejected"].([]any)[0].(map[string]any)["code"] != "stop_locked" {
		t.Fatalf("one of two checked in: %v", res)
	}
	_, res = a.syncBatch(bob, race, bobDev, []map[string]any{unlock(90_000, stopClock), answer(100_000, stopClock, "answer_text", "four")})
	if s := stop(res, 0); s["state"] != "completed" || s["unlock_method"] != "geofence" {
		t.Fatalf("both checked in: %v", res)
	}

	// Proximity: bob's breadcrumb puts him at the lions, so the captain's check-in unlocks for both.
	a.setClock("2026-12-08T17:08:00Z")
	lions := stopFix[stopLions]
	a.syncBatch(bob, race, bobDev, nil, map[string]any{"t": 470_000, "lat": lions[0], "lng": lions[1], "acc": 10})
	_, res = a.syncBatch(cap, race, capDev, []map[string]any{unlock(475_000, stopLions), answer(480_000, stopLions, "choice_id", "patience-fortitude")})
	if s := stop(res, 1); s["state"] != "completed" || s["unlock_method"] != "proximity" {
		t.Fatalf("proximity: %v", res)
	}

	// Inactive: bob goes quiet for more than active_member_timeout_seconds (600).
	a.setClock("2026-12-08T17:15:00Z")
	_, res = a.syncBatch(cap, race, capDev, []map[string]any{unlock(890_000, stopAtlas)})
	if s := stop(res, 2); s["state"] != "visible" {
		t.Fatalf("bob still active: %v", res)
	}
	a.setClock("2026-12-08T17:19:00Z")
	_, res = a.syncBatch(cap, race, capDev, nil) // nothing new, but bob has timed out
	if s := stop(res, 2); s["state"] != "unlocked" || s["unlock_method"] != "team_rule" || s["unlocked_at"] != "2026-12-08T17:19:00Z" {
		t.Fatalf("bob inactive: %v", res)
	}

	// Either racer may finish for the team; the team is then done.
	a.setClock("2026-12-08T17:40:00Z")
	a.syncBatch(bob, race, bobDev, nil)
	_, res = a.syncBatch(cap, race, capDev, []map[string]any{
		answer(1_200_000, stopAtlas, "media_id", newID()), ev("stop_skipped", 1_300_000, "stop_id", stopAngel), ev("race_finished", 1_301_000),
	})
	if r := res["race"].(map[string]any); r["status"] != "finished" || r["penalty_seconds"] != float64(600) || r["adjusted_elapsed_seconds"] != float64(1901) {
		t.Fatalf("team finish: %v", res)
	}
	if code, g := a.do("GET", "/v1/teams/"+str(team, "id"), bob, ""); code != 200 || g["status"] != "finished" || g["active_race_id"] != nil {
		t.Errorf("team after finish: %d %v", code, g)
	}
	// The team is on the team board under its name; bob sees it as his entry.
	code, b := a.do("GET", "/v1/maps/"+seedMapID+"/leaderboard", bob, "")
	if e, _ := b["me"].(map[string]any); code != 200 || len(b["entries"].([]any)) != 1 || e["name"] != "Park Rangers" || e["member_count"] != float64(2) || e["rank"] != float64(1) {
		t.Errorf("team board: %d %v", code, b)
	}
	if code, res := a.do("GET", "/v1/races/"+race+"/result", bob, ""); code != 200 || res["rank"] != float64(1) || res["division"] != "team" {
		t.Errorf("team result: %d %v", code, res)
	}
}
