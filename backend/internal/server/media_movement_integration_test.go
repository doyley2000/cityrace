package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"testing"

	racesync "github.com/doyley2000/cityrace/backend/internal/sync"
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

// Telemetry is deleted once rules.telemetry.retain_days (90 in the seed) have
// passed since the race ended; the race result and its penalties stay.
func TestTelemetryPurge(t *testing.T) {
	a := newAuthHarness(t, true)
	a.publishSeed(a.signIn("editor@example.com", "editor"))
	a.setClock(noonInNY)
	eve, race := a.soloRace("eve@example.com")
	device := newID()
	a.setClock(halfPastNoon)
	route := []map[string]any{
		unlock(60_000, stopClock), answer(90_000, stopClock, "answer_text", "4"),
		unlock(800_000, stopLions), answer(810_000, stopLions, "choice_id", "patience-fortitude"),
		unlock(1_000_000, stopAtlas), answer(1_010_000, stopAtlas, "media_id", newID()),
		unlock(1_200_000, stopAngel), answer(1_210_000, stopAngel, "answer_text", "croton"),
		ev("race_finished", 1_300_000),
	}
	res := a.syncTelemetry(eve, race, device, route, crumbs(100, 160, 3.5), []map[string]any{motion(100, 160, "running", "high")})
	if r := res["race"].(map[string]any); r["status"] != "finished" || r["penalty_seconds"] != float64(120) {
		t.Fatalf("finish: %v", res)
	}
	// A second race that is still running keeps its telemetry however old the first one gets.
	bob, running := a.soloRace("bob@example.com")
	a.syncTelemetry(bob, running, newID(), nil, crumbs(10, 40, 1), nil)

	count := func(table, raceID string) (n int) {
		t.Helper()
		if err := a.pool.QueryRow(t.Context(), "SELECT count(*) FROM "+table+" WHERE race_id = $1", raceID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	located := func(raceID string) (n int) {
		t.Helper()
		if err := a.pool.QueryRow(t.Context(), "SELECT count(*) FROM race_participants WHERE race_id = $1 AND last_location IS NOT NULL", raceID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count("race_breadcrumbs", race) != 7 || count("race_motion", race) != 1 || located(race) != 1 {
		t.Fatalf("before purge: %d breadcrumbs, %d motion, %d located", count("race_breadcrumbs", race), count("race_motion", race), located(race))
	}

	// 89 days after the finish nothing is due.
	a.setClock("2027-03-07T17:00:00Z")
	if n, err := a.sync.Purge(t.Context()); err != nil || n.Breadcrumbs != 0 || n.Motion != 0 || n.Locations != 0 {
		t.Fatalf("purge at 89 days: %+v %v", n, err)
	}
	// 90 days and a little after the finish: that race's telemetry goes. The other
	// race is as old, but was never finished, so its 90 days run from its time
	// limit, four hours after its start.
	a.setClock("2027-03-08T18:00:00Z")
	n, err := a.sync.Purge(t.Context())
	if err != nil || n.Breadcrumbs != 7 || n.Motion != 1 || n.Locations != 1 {
		t.Fatalf("purge past 90 days: %+v %v", n, err)
	}
	if count("race_breadcrumbs", race) != 0 || count("race_motion", race) != 0 || located(race) != 0 {
		t.Error("telemetry of the finished race survived the purge")
	}
	if count("race_breadcrumbs", running) == 0 {
		t.Error("purge deleted telemetry of a race inside its retention")
	}
	if count("race_violations", race) != 1 {
		t.Error("violations must outlive the telemetry they came from")
	}
	// The result is unchanged, and a second pass finds nothing.
	if code, b := a.do("GET", "/v1/races/"+race, eve, ""); code != 200 || b["penalty_seconds"] != float64(120) || b["status"] != "finished" {
		t.Errorf("race after purge: %d %v", code, b)
	}
	if n, err := a.sync.Purge(t.Context()); err != nil || n != (racesync.Purged{}) {
		t.Errorf("second purge: %+v %v", n, err)
	}
}

// uploadPhoto asks for a slot for a new race photo and uploads it; it returns the object's key.
func (a *authHarness) uploadPhoto(token, race string) string {
	a.t.Helper()
	photo := bytes.Repeat([]byte("jpeg"), 64)
	sum := sha256.Sum256(photo)
	code, slot := a.do("POST", "/v1/races/"+race+"/media", token, mustMarshal(a.t, map[string]any{
		"media_id": newID(), "kind": "challenge_photo", "mime_type": "image/jpeg", "bytes": len(photo),
		"sha256": hex.EncodeToString(sum[:]), "stop_id": stopAtlas, "captured_at": noonInNY,
	}))
	if code != 201 {
		a.t.Fatalf("slot: %d %v", code, slot)
	}
	req, err := http.NewRequestWithContext(a.t.Context(), http.MethodPut, str(slot, "url"), bytes.NewReader(photo))
	if err != nil {
		a.t.Fatal(err)
	}
	for k, v := range slot["headers"].(map[string]any) {
		req.Header.Set(k, v.(string))
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 200 {
		a.t.Fatalf("upload: %d", res.StatusCode)
	}
	return str(slot, "storage_key")
}

// Deleting an account takes its telemetry and its race photos with it at the
// next purge (the contract promises 30 days); everybody else's stay.
func TestDeletedAccountPurge(t *testing.T) {
	a := newAuthHarness(t, true)
	a.publishSeed(a.signIn("editor@example.com", "editor"))
	a.setClock(noonInNY)
	eve, eveRace := a.soloRace("eve@example.com")
	bob, bobRace := a.soloRace("bob@example.com")
	a.setClock(halfPastNoon)
	a.syncTelemetry(eve, eveRace, newID(), nil, crumbs(10, 60, 1.2), []map[string]any{motion(10, 60, "walking", "high")})
	a.syncTelemetry(bob, bobRace, newID(), nil, crumbs(10, 40, 1.2), []map[string]any{motion(10, 40, "walking", "high")})
	eveKey, bobKey := a.uploadPhoto(eve, eveRace), a.uploadPhoto(bob, bobRace)
	bucket := a.assets.Bucket()

	count := func(table, raceID string) (n int) {
		t.Helper()
		if err := a.pool.QueryRow(t.Context(), "SELECT count(*) FROM "+table+" WHERE race_id = $1", raceID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count("race_breadcrumbs", eveRace) != 6 || count("race_motion", eveRace) != 1 || count("race_media", eveRace) != 1 {
		t.Fatalf("before: %d breadcrumbs, %d motion, %d media", count("race_breadcrumbs", eveRace), count("race_motion", eveRace), count("race_media", eveRace))
	}
	// Nobody is deleted yet: nothing goes.
	if n, err := a.sync.Purge(t.Context()); err != nil || n != (racesync.Purged{}) {
		t.Fatalf("purge with no deleted account: %+v %v", n, err)
	}
	if n, err := a.media.PurgeDeleted(t.Context()); err != nil || n != 0 {
		t.Fatalf("media purge with no deleted account: %d %v", n, err)
	}

	if code, _ := a.do("DELETE", "/v1/me", eve, ""); code != 202 {
		t.Fatalf("delete account: %d", code)
	}
	n, err := a.sync.Purge(t.Context())
	if err != nil || n.Breadcrumbs != 6 || n.Motion != 1 || n.Locations != 1 {
		t.Fatalf("purge after deletion: %+v %v", n, err)
	}
	if photos, err := a.media.PurgeDeleted(t.Context()); err != nil || photos != 1 {
		t.Fatalf("media purge after deletion: %d %v", photos, err)
	}
	if count("race_breadcrumbs", eveRace) != 0 || count("race_motion", eveRace) != 0 || count("race_media", eveRace) != 0 {
		t.Error("the deleted account's telemetry or photo rows survived")
	}
	if _, err := bucket.Size(t.Context(), eveKey); err == nil {
		t.Error("the deleted account's photo is still in the bucket")
	}
	// The race itself stays (leaderboards keep an anonymised row), and so does everything of bob's.
	var races int
	if err := a.pool.QueryRow(t.Context(), "SELECT count(*) FROM races WHERE id = $1", eveRace).Scan(&races); err != nil || races != 1 {
		t.Errorf("the deleted account's race: %d %v", races, err)
	}
	if count("race_breadcrumbs", bobRace) != 4 || count("race_motion", bobRace) != 1 || count("race_media", bobRace) != 1 {
		t.Error("another racer's data was purged")
	}
	if _, err := bucket.Size(t.Context(), bobKey); err != nil {
		t.Errorf("another racer's photo: %v", err)
	}
	// A second pass finds nothing more.
	if n, err := a.sync.Purge(t.Context()); err != nil || n != (racesync.Purged{}) {
		t.Errorf("second purge: %+v %v", n, err)
	}
	if photos, err := a.media.PurgeDeleted(t.Context()); err != nil || photos != 0 {
		t.Errorf("second media purge: %d %v", photos, err)
	}
}
