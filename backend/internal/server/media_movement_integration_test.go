package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"testing"
)

func TestMediaUpload(t *testing.T) {
	a := newAuthHarness(t, true)
	a.publishSeed(a.signIn("editor@example.com", "editor"))
	a.setClock(noonInNY)
	eve, race := a.soloRace("eve@example.com")
	bob := a.signIn("bob@example.com")
	photo := bytes.Repeat([]byte("jpeg"), 256)
	sum := sha256.Sum256(photo)
	mediaID, path := newID(), "/v1/races/"+race+"/media"
	body := func(id, kind, mime string, size int) string {
		return mustMarshal(t, map[string]any{"media_id": id, "kind": kind, "mime_type": mime, "bytes": size, "sha256": hex.EncodeToString(sum[:]),
			"stop_id": stopAtlas, "captured_at": noonInNY, "location": fixAt(stopAtlas)})
	}

	code, slot := a.do("POST", path, eve, body(mediaID, "challenge_photo", "image/jpeg", len(photo)))
	if code != 201 || slot["upload_id"] != mediaID || slot["method"] != "PUT" ||
		slot["storage_key"] != fmt.Sprintf("races/%s/%s/%s.jpg", race, a.me(eve), mediaID) {
		t.Fatalf("slot: %d %v", code, slot)
	}
	put := func(slot map[string]any, data []byte) int {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, str(slot, "url"), bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range slot["headers"].(map[string]any) {
			req.Header.Set(k, v.(string))
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	if status := put(slot, []byte("something else entirely")); status < 400 {
		t.Errorf("upload of other bytes accepted: %d", status)
	}
	if status := put(slot, photo); status != 200 {
		t.Fatalf("upload: %d", status)
	}
	// Asking again is safe, and notices that the photo has landed.
	if code, again := a.do("POST", path, eve, body(mediaID, "challenge_photo", "image/jpeg", len(photo))); code != 201 || again["storage_key"] != slot["storage_key"] {
		t.Errorf("same media again: %d %v", code, again)
	}
	var status string
	if err := a.pool.QueryRow(t.Context(), `SELECT status FROM race_media WHERE media_id = $1`, mediaID).Scan(&status); err != nil || status != "uploaded" {
		t.Errorf("media status %q %v", status, err)
	}

	refusals := []struct {
		name, token, path, body string
		code                    int
		problem                 string
	}{
		{"anonymous", "", path, body(newID(), "challenge_photo", "image/jpeg", 10), 401, "unauthorized"},
		{"stranger", bob, path, body(newID(), "challenge_photo", "image/jpeg", 10), 403, "not_a_participant"},
		{"unknown race", eve, "/v1/races/0193a1c2-0000-7000-8000-000000000000/media", body(newID(), "challenge_photo", "image/jpeg", 10), 404, "race_not_found"},
		{"video as a photo", eve, path, body(newID(), "checkin_evidence", "video/mp4", 10), 415, "unsupported_media_type"},
		{"highlight clip", eve, path, body(newID(), "highlight_clip", "video/mp4", 10), 415, "unsupported_media_type"},
		{"too large", eve, path, body(newID(), "challenge_photo", "image/heic", 16<<20), 413, "payload_too_large"},
	}
	for _, c := range refusals {
		if code, p := a.do("POST", c.path, c.token, c.body); code != c.code || p["code"] != c.problem {
			t.Errorf("%s: %d %v", c.name, code, p)
		}
	}
	// Someone else's media_id, a race still in the lobby, and a race closed for more than a day.
	_, lobby := a.do("POST", "/v1/races", bob, `{"map_id":"`+seedMapID+`","map_version":1}`)
	if code, p := a.do("POST", "/v1/races/"+str(lobby, "id")+"/media", bob, body(newID(), "challenge_photo", "image/jpeg", 10)); code != 409 || p["code"] != "race_not_started" {
		t.Errorf("lobby: %d %v", code, p)
	}
	a.do("POST", "/v1/races/"+str(lobby, "id")+"/start", bob, atStart)
	if code, p := a.do("POST", "/v1/races/"+str(lobby, "id")+"/media", bob, body(mediaID, "challenge_photo", "image/jpeg", len(photo))); code != 409 || p["code"] != "media_id_taken" {
		t.Errorf("someone else's media_id: %d %v", code, p)
	}
	a.do("POST", "/v1/races/"+race+"/abandon", eve, "")
	a.setClock("2026-12-09T17:00:01Z")
	if code, p := a.do("POST", path, eve, body(newID(), "challenge_photo", "image/jpeg", 10)); code != 409 || p["code"] != "race_closed" {
		t.Errorf("closed race: %d %v", code, p)
	}
}

// crumbs lays breadcrumbs every 10 s from startS to endS, moving north at mps.
func crumbs(startS, endS int, mps float64) []map[string]any {
	var out []map[string]any
	for s := startS; s <= endS; s += 10 {
		out = append(out, map[string]any{"t": s * 1000, "lat": 40.7528 + float64(s-startS)*mps/111_195, "lng": -73.9772, "acc": 8, "spd": mps})
	}
	return out
}

func motion(startS, endS int, activity, confidence string) map[string]any {
	return map[string]any{"t_start": startS * 1000, "t_end": endS * 1000, "activity": activity, "confidence": confidence, "steps": 120}
}

func (a *authHarness) syncTelemetry(token, race, device string, events, crumbs, motion []map[string]any) map[string]any {
	a.t.Helper()
	if events == nil {
		events = []map[string]any{}
	}
	req := map[string]any{"device_id": device, "batch_id": newID(), "events": events}
	if crumbs != nil {
		req["breadcrumbs"] = crumbs
	}
	if motion != nil {
		req["motion"] = motion
	}
	code, res := a.do("POST", "/v1/races/"+race+"/sync", token, mustMarshal(a.t, req))
	if code != 200 {
		a.t.Fatalf("sync: %d %v", code, res)
	}
	return res
}

func TestMovementPolicy(t *testing.T) {
	a := newAuthHarness(t, true)
	a.publishSeed(a.signIn("editor@example.com", "editor"))
	a.setClock(noonInNY)
	eve, race := a.soloRace("eve@example.com")
	device := newID()
	a.setClock(halfPastNoon)

	// Seed policy: running >= 45 s at >= 2.8 m/s costs 120 s; automotive >= 120 s warns; cycling >= 120 s disqualifies.
	res := a.syncTelemetry(eve, race, device, nil, crumbs(100, 160, 3.5),
		[]map[string]any{motion(100, 160, "running", "high"), motion(300, 500, "automotive", "high"), motion(600, 700, "walking", "high")})
	r := res["race"].(map[string]any)
	vs, _ := r["violations"].([]any)
	if res["breadcrumbs_accepted"] != float64(7) || res["motion_accepted"] != float64(3) || len(vs) != 2 || r["penalty_seconds"] != float64(120) || r["leaderboard_eligible"] != true {
		t.Fatalf("first telemetry: %v", res)
	}
	run, car := vs[0].(map[string]any), vs[1].(map[string]any)
	pen := r["penalties"].([]any)[0].(map[string]any)
	if run["activity"] != "running" || run["action"] != "time_penalty" || run["started_at"] != "2026-12-08T17:01:40Z" || run["duration_seconds"] != float64(60) ||
		run["penalty_id"] != pen["id"] || pen["reason"] != "movement_violation" || pen["seconds"] != float64(120) || pen["stop_id"] != nil ||
		car["action"] != "warn" || car["penalty_id"] != nil {
		t.Errorf("violations: %v %v penalty %v", run, car, pen)
	}

	// Re-sending the same telemetry changes nothing.
	res = a.syncTelemetry(eve, race, device, nil, crumbs(100, 160, 3.5), []map[string]any{motion(100, 160, "running", "high")})
	if r := res["race"].(map[string]any); res["breadcrumbs_accepted"] != float64(0) || res["motion_accepted"] != float64(0) ||
		len(r["violations"].([]any)) != 2 || r["penalty_seconds"] != float64(120) {
		t.Errorf("resend: %v", res)
	}

	// The race finishes with the penalty in its time, and is ranked.
	route := []map[string]any{
		unlock(60_000, stopClock), answer(90_000, stopClock, "answer_text", "4"),
		unlock(800_000, stopLions), answer(810_000, stopLions, "choice_id", "patience-fortitude"),
		unlock(1_000_000, stopAtlas), answer(1_010_000, stopAtlas, "media_id", newID()),
		unlock(1_200_000, stopAngel), answer(1_210_000, stopAngel, "answer_text", "croton"),
		ev("race_finished", 1_300_000),
	}
	res = a.syncTelemetry(eve, race, device, route, nil, nil)
	if r := res["race"].(map[string]any); r["status"] != "finished" || r["adjusted_elapsed_seconds"] != float64(1420) {
		t.Fatalf("finish: %v", res)
	}
	board := "/v1/maps/" + seedMapID + "/leaderboard?division=solo"
	if code, b := a.do("GET", board, eve, ""); code != 200 || ranks(b) != "1:1420 " {
		t.Errorf("board: %d %v", code, b)
	}

	// Telemetry uploaded late can still cost time: a second run before the finish.
	res = a.syncTelemetry(eve, race, device, nil, crumbs(900, 960, 4), []map[string]any{motion(900, 960, "running", "medium")})
	if r := res["race"].(map[string]any); r["penalty_seconds"] != float64(240) || r["adjusted_elapsed_seconds"] != float64(1540) {
		t.Errorf("late telemetry: %v", res)
	}
	if code, b := a.do("GET", board, eve, ""); code != 200 || ranks(b) != "1:1540 " {
		t.Errorf("board after late telemetry: %d %v", code, b)
	}
	// Anything after the finish does not count.
	res = a.syncTelemetry(eve, race, device, nil, nil, []map[string]any{motion(1400, 1700, "cycling", "high")})
	if r := res["race"].(map[string]any); r["leaderboard_eligible"] != true || len(r["violations"].([]any)) != 3 {
		t.Errorf("cycling after the finish: %v", res)
	}

	// Cycling during the race disqualifies it and takes it off the board.
	res = a.syncTelemetry(eve, race, device, nil, nil, []map[string]any{motion(1050, 1190, "cycling", "high")})
	if r := res["race"].(map[string]any); r["leaderboard_eligible"] != false || r["ineligible_reason"] != "movement_disqualified" || r["status"] != "finished" {
		t.Errorf("cycling: %v", res)
	}
	if code, b := a.do("GET", board, eve, ""); code != 200 || len(b["entries"].([]any)) != 0 {
		t.Errorf("board after disqualification: %d %v", code, b)
	}
	if code, res := a.do("GET", "/v1/races/"+race+"/result", eve, ""); code != 200 || res["rank"] != nil {
		t.Errorf("result after disqualification: %d %v", code, res)
	}
}
