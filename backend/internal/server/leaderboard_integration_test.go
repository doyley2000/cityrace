package server

import (
	"fmt"
	"testing"
)

// finishSolo runs the whole seed route for a new racer, finishing at finishMs
// with the given number of wrong answers (30 s each) on the way.
func (a *authHarness) finishSolo(email string, finishMs, wrong int) (token, race string) {
	a.t.Helper()
	a.setClock(noonInNY)
	token, race = a.soloRace(email)
	a.setClock(halfPastNoon)
	events := []map[string]any{unlock(60_000, stopClock)}
	for i := range wrong {
		events = append(events, answer(61_000+i, stopClock, "answer_text", "99"))
	}
	events = append(events,
		answer(90_000, stopClock, "answer_text", "4"),
		unlock(400_000, stopLions), answer(410_000, stopLions, "choice_id", "patience-fortitude"),
		unlock(800_000, stopAtlas), answer(810_000, stopAtlas, "media_id", newID()),
		unlock(1_200_000, stopAngel), answer(1_210_000, stopAngel, "answer_text", "croton"),
		ev("race_finished", finishMs),
	)
	if code, res := a.syncBatch(token, race, newID(), events); code != 200 || res["race"].(map[string]any)["status"] != "finished" {
		a.t.Fatalf("finish %s: %d %v", email, code, res)
	}
	return token, race
}

func ranks(board map[string]any) string {
	out := ""
	for _, e := range board["entries"].([]any) {
		m := e.(map[string]any)
		out += fmt.Sprintf("%v:%v ", m["rank"], m["adjusted_elapsed_seconds"])
	}
	return out
}

func TestLeaderboard(t *testing.T) {
	a := newAuthHarness(t, true)
	a.publishSeed(a.signIn("editor@example.com", "editor"))
	// ann and bob tie on adjusted time; bob has the penalty, so ann ranks first (fewest_penalties).
	ann, annRace := a.finishSolo("ann@example.com", 1_500_000, 0)
	bob, _ := a.finishSolo("bob@example.com", 1_470_000, 1)
	cat, catRace := a.finishSolo("cat@example.com", 1_400_000, 0)
	board := "/v1/maps/" + seedMapID + "/leaderboard"

	code, b := a.do("GET", board+"?division=solo", bob, "")
	if code != 200 || ranks(b) != "1:1400 2:1500 3:1500 " || b["total_entries"] != float64(3) || b["version"] != float64(1) ||
		b["division"] != "solo" || b["period"] != "all_time" || b["next_cursor"] != nil ||
		b["entries"].([]any)[1].(map[string]any)["race_id"] != annRace || b["entries"].([]any)[2].(map[string]any)["penalty_seconds"] != float64(30) {
		t.Fatalf("solo board: %d %v", code, b)
	}
	if me := b["me"].(map[string]any); me["rank"] != float64(3) || me["raw_elapsed_seconds"] != float64(1470) || me["member_count"] != float64(1) || me["name"] == "" {
		t.Errorf("me: %v", me)
	}
	// The default division is team: nobody there yet.
	if code, b := a.do("GET", board, bob, ""); code != 200 || len(b["entries"].([]any)) != 0 || b["me"] != nil || b["division"] != "team" {
		t.Errorf("team board: %d %v", code, b)
	}

	// Pages, and the window around the caller.
	code, b = a.do("GET", board+"?division=solo&limit=2", ann, "")
	next, _ := b["next_cursor"].(string)
	if code != 200 || ranks(b) != "1:1400 2:1500 " || next == "" {
		t.Fatalf("page 1: %d %v", code, b)
	}
	if code, b := a.do("GET", board+"?division=solo&limit=2&cursor="+next, ann, ""); code != 200 || ranks(b) != "3:1500 " || b["next_cursor"] != nil {
		t.Errorf("page 2: %d %v", code, b)
	}
	if code, b := a.do("GET", board+"?division=solo&limit=1&around_me=true", bob, ""); code != 200 || ranks(b) != "3:1500 " {
		t.Errorf("around me: %d %v", code, b)
	}
	if code, b := a.do("GET", board+"?division=solo&around_me=true&cursor=garbage", a.signIn("new@example.com"), ""); code != 200 || ranks(b) != "1:1400 2:1500 3:1500 " || b["me"] != nil {
		t.Errorf("around me without an entry: %d %v", code, b)
	}

	// Periods are rolling windows from now.
	a.setClock("2026-12-10T17:00:00Z")
	if code, b := a.do("GET", board+"?division=solo&period=day", ann, ""); code != 200 || len(b["entries"].([]any)) != 0 || b["me"] != nil {
		t.Errorf("day board two days later: %d %v", code, b)
	}
	if code, b := a.do("GET", board+"?division=solo&period=week&version=1", ann, ""); code != 200 || len(b["entries"].([]any)) != 3 {
		t.Errorf("week board: %d %v", code, b)
	}

	if code, p := a.do("GET", board+"?version=9", ann, ""); code != 404 || p["code"] != "map_not_found" {
		t.Errorf("unknown version: %d %v", code, p)
	}
	if code, _ := a.do("GET", "/v1/maps/nope/leaderboard", ann, ""); code != 404 {
		t.Errorf("unknown map: %d", code)
	}
	if code, _ := a.do("GET", board, "", ""); code != 401 {
		t.Errorf("anonymous: %d", code)
	}

	// Result: rank, division and splits.
	code, res := a.do("GET", "/v1/races/"+catRace+"/result", cat, "")
	splits, _ := res["splits"].([]any)
	if code != 200 || res["rank"] != float64(1) || res["division"] != "solo" || len(splits) != 4 || res["highlight_reel"] != nil ||
		fmt.Sprint(splits[1]) != fmt.Sprint(map[string]any{"stop_id": stopLions, "elapsed_seconds": 410, "split_seconds": 320}) ||
		res["race"].(map[string]any)["adjusted_elapsed_seconds"] != float64(1400) {
		t.Errorf("result: %d %v", code, res)
	}
	if code, _ := a.do("GET", "/v1/races/"+catRace+"/result", ann, ""); code != 403 {
		t.Errorf("someone else's result: %d", code)
	}
	if code, _ := a.do("GET", "/v1/races/0193a1c2-0000-7000-8000-000000000000/result", ann, ""); code != 404 {
		t.Errorf("unknown race result: %d", code)
	}
	a.setClock(noonInNY)
	dan, running := a.soloRace("dan@example.com")
	if code, p := a.do("GET", "/v1/races/"+running+"/result", dan, ""); code != 409 || p["code"] != "race_not_finished" {
		t.Errorf("result of a running race: %d %v", code, p)
	}
	if code, ab := a.do("POST", "/v1/races/"+running+"/abandon", dan, ""); code != 200 || ab["status"] != "abandoned" {
		t.Fatalf("abandon: %d %v", code, ab)
	}
	if code, res := a.do("GET", "/v1/races/"+running+"/result", dan, ""); code != 200 || res["rank"] != nil || len(res["splits"].([]any)) != 0 {
		t.Errorf("result of an abandoned race: %d %v", code, res)
	}

	// Deleting an account keeps the row and hides the name.
	if code, _ := a.do("DELETE", "/v1/me", cat, ""); code != 202 {
		t.Fatalf("delete account: %d", code)
	}
	if code, b := a.do("GET", board+"?division=solo", ann, ""); code != 200 || b["entries"].([]any)[0].(map[string]any)["name"] != "Deleted racer" || len(b["entries"].([]any)) != 3 {
		t.Errorf("board after deletion: %d %v", code, b)
	}
}
