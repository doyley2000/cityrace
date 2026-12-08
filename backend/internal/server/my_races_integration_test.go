package server

import (
	"fmt"
	"testing"
)

func raceLines(page map[string]any) string {
	out := ""
	for _, it := range page["items"].([]any) {
		m := it.(map[string]any)
		out += fmt.Sprintf("%v:%v ", m["status"], m["adjusted_elapsed_seconds"])
	}
	return out
}

func TestListMyRaces(t *testing.T) {
	a := newAuthHarness(t, true)
	a.publishSeed(a.signIn("editor@example.com", "editor"))
	create := `{"map_id":"` + seedMapID + `","map_version":1}`
	open := func(token string, start bool) string {
		t.Helper()
		code, r := a.do("POST", "/v1/races", token, create)
		if code != 201 {
			t.Fatalf("create: %d %v", code, r)
		}
		if start {
			if code, s := a.do("POST", "/v1/races/"+str(r, "id")+"/start", token, atStart); code != 200 {
				t.Fatalf("start: %d %v", code, s)
			}
		}
		return str(r, "id")
	}

	// ann: a finished race, an abandoned one, one that ran out of time, and one still in the lobby.
	ann, finished := a.finishSolo("ann@example.com", 1_500_000, 0)
	a.setClock(noonInNY)
	abandoned := open(ann, true)
	if code, r := a.do("POST", "/v1/races/"+abandoned+"/abandon", ann, ""); code != 200 {
		t.Fatalf("abandon: %d %v", code, r)
	}
	late := open(ann, true)
	a.setClock("2026-12-08T22:30:00Z") // the four hour limit passed at 21:00Z; nobody has asked for the race since
	if code, p := a.do("GET", "/v1/me/races?status=in_progress", ann, ""); code != 200 || raceLines(p) != "" {
		t.Errorf("a race past its limit is not in progress: %d %v", code, p)
	}
	lobby := open(ann, false)
	bob := a.signIn("bob@example.com")

	code, all := a.do("GET", "/v1/me/races", ann, "")
	if code != 200 || raceLines(all) != "lobby:<nil> timed_out:<nil> abandoned:<nil> finished:1500 " || all["next_cursor"] != nil {
		t.Fatalf("history: %d %v", code, all)
	}
	items := all["items"].([]any)
	for i, want := range []string{lobby, late, abandoned, finished} {
		if got := str(items[i].(map[string]any), "id"); got != want {
			t.Errorf("item %d: got %s want %s", i, got, want)
		}
	}
	done := items[3].(map[string]any)
	if done["map_id"] != seedMapID || done["map_version"] != float64(1) || done["map_title"] == "" || done["team_id"] != nil ||
		done["started_at"] != noonInNY || done["finished_at"] == nil {
		t.Errorf("finished race: %v", done)
	}
	if timedOut := items[1].(map[string]any); timedOut["finished_at"] != "2026-12-08T21:00:00Z" {
		t.Errorf("timed out race ends at its limit: %v", timedOut)
	}
	if _, has := items[0].(map[string]any)["started_at"]; has {
		t.Errorf("a lobby race has not started: %v", items[0])
	}

	// Pages: three, then the rest.
	code, first := a.do("GET", "/v1/me/races?limit=3", ann, "")
	if code != 200 || raceLines(first) != "lobby:<nil> timed_out:<nil> abandoned:<nil> " || first["next_cursor"] != abandoned {
		t.Fatalf("first page: %d %v", code, first)
	}
	code, rest := a.do("GET", "/v1/me/races?limit=3&cursor="+abandoned, ann, "")
	if code != 200 || raceLines(rest) != "finished:1500 " || rest["next_cursor"] != nil {
		t.Errorf("second page: %d %v", code, rest)
	}
	if code, none := a.do("GET", "/v1/me/races?cursor=not-a-cursor", ann, ""); code != 200 || raceLines(none) != "" {
		t.Errorf("unknown cursor: %d %v", code, none)
	}

	// By status.
	for status, want := range map[string]string{
		"finished": "finished:1500 ", "timed_out": "timed_out:<nil> ", "in_progress": "", "lobby": "lobby:<nil> ",
	} {
		if code, p := a.do("GET", "/v1/me/races?status="+status, ann, ""); code != 200 || raceLines(p) != want {
			t.Errorf("status %s: %d %v", status, code, p)
		}
	}

	// Somebody else's history is their own.
	if code, p := a.do("GET", "/v1/me/races", bob, ""); code != 200 || raceLines(p) != "" || p["next_cursor"] != nil {
		t.Errorf("bob's history: %d %v", code, p)
	}
	if code, p := a.do("GET", "/v1/me/races", "", ""); code != 401 {
		t.Errorf("signed out: %d %v", code, p)
	}
}

// A race that ran out of time while nobody looked must not stand in the way of the next one.
func TestCreateAfterOverdueRace(t *testing.T) {
	a := newAuthHarness(t, true)
	a.publishSeed(a.signIn("editor@example.com", "editor"))
	a.setClock(noonInNY)
	ann, old := a.soloRace("ann@example.com")
	a.setClock("2026-12-09T17:00:00Z") // the next day at noon; the four hour limit is long gone

	code, next := a.do("POST", "/v1/races", ann, `{"map_id":"`+seedMapID+`","map_version":1}`)
	if code != 201 || next["status"] != "lobby" {
		t.Fatalf("create after an overdue race: %d %v", code, next)
	}
	if code, r := a.do("GET", "/v1/races/"+old, ann, ""); code != 200 || r["status"] != "timed_out" || r["finished_at"] != "2026-12-08T21:00:00Z" {
		t.Errorf("the overdue race: %d %v", code, r)
	}
	// A race that is still running does stand in the way.
	if code, s := a.do("POST", "/v1/races/"+str(next, "id")+"/start", ann, atStart); code != 200 {
		t.Fatalf("start: %d %v", code, s)
	}
	if code, p := a.do("POST", "/v1/races", ann, `{"map_id":"`+seedMapID+`","map_version":1}`); code != 409 || p["code"] != "race_exists" {
		t.Errorf("second open race: %d %v", code, p)
	}
}
