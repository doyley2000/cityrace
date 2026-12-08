package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/doyley2000/cityrace/backend/internal/realtime"
)

type wsClient struct {
	t      *testing.T
	ws     *websocket.Conn
	schema *jsonschema.Schema
}

func realtimeSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	sch, err := jsonschema.NewCompiler().Compile("../../../contracts/realtime.json")
	if err != nil {
		t.Fatal(err)
	}
	return sch
}

// ticket mints a realtime ticket through the API (contract-checked).
func (a *authHarness) ticket(token, race string) string {
	a.t.Helper()
	code, res := a.do("POST", "/v1/realtime/tickets", token, `{"race_id":"`+race+`"}`)
	if code != 201 || !strings.HasPrefix(str(res, "url"), "wss://api.test/v1/realtime?ticket=") {
		a.t.Fatalf("ticket: %d %v", code, res)
	}
	return str(res, "ticket")
}

// dialRaw opens the socket and returns the HTTP status of the handshake.
func dialRaw(t *testing.T, srv *httptest.Server, ticket string) (*websocket.Conn, int, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ws, res, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/v1/realtime?ticket="+ticket,
		&websocket.DialOptions{Subprotocols: []string{realtime.Subprotocol}})
	status := 0
	if res != nil {
		status = res.StatusCode
		if res.Body != nil {
			_ = res.Body.Close()
		}
	}
	return ws, status, err
}

// connect opens a socket, says hello and returns the client plus the welcome payload.
func (a *authHarness) connect(srv *httptest.Server, sch *jsonschema.Schema, token, race string, lastSeq int) (*wsClient, map[string]any) {
	a.t.Helper()
	ws, _, err := dialRaw(a.t, srv, a.ticket(token, race))
	if err != nil {
		a.t.Fatalf("dial: %v", err)
	}
	a.t.Cleanup(func() { _ = ws.CloseNow() })
	c := &wsClient{t: a.t, ws: ws, schema: sch}
	hello := map[string]any{"race_id": race, "client": map[string]any{"platform": "ios", "app_version": "1.0", "device_id": newID()}}
	if lastSeq >= 0 {
		hello["last_seq"] = lastSeq
	}
	id := c.send("session.hello", hello)
	w := c.next()
	if w["type"] != "session.welcome" || w["ref"] != id {
		a.t.Fatalf("welcome: %v", w)
	}
	return c, w["payload"].(map[string]any)
}

func (c *wsClient) sendRaw(text string) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), 3*time.Second)
	defer cancel()
	if err := c.ws.Write(ctx, websocket.MessageText, []byte(text)); err != nil {
		c.t.Fatalf("write: %v", err)
	}
}

// send writes a frame after checking that the contract allows it.
func (c *wsClient) send(typ string, payload any) string {
	c.t.Helper()
	id, b := c.build(typ, payload)
	var doc any
	_ = json.Unmarshal([]byte(b), &doc)
	if err := c.schema.Validate(doc); err != nil {
		c.t.Fatalf("test sent a frame the contract rejects: %v", err)
	}
	c.sendRaw(b)
	return id
}

// sendLoose writes a frame the contract does not allow.
func (c *wsClient) sendLoose(typ string, payload any) {
	c.t.Helper()
	_, b := c.build(typ, payload)
	c.sendRaw(b)
}

func (c *wsClient) build(typ string, payload any) (id, frame string) {
	c.t.Helper()
	id = newID()
	return id, string(mustMarshal(c.t, map[string]any{"v": 1, "type": typ, "id": id, "ts": time.Now().UTC().Format(time.RFC3339), "payload": payload}))
}

// next reads one server frame and checks it against contracts/realtime.json.
func (c *wsClient) next() map[string]any {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), 3*time.Second)
	defer cancel()
	_, data, err := c.ws.Read(ctx)
	if err != nil {
		c.t.Fatalf("read: %v", err)
	}
	var doc any
	if err := json.Unmarshal(data, &doc); err != nil {
		c.t.Fatalf("frame is not JSON: %s", data)
	}
	if err := c.schema.Validate(doc); err != nil {
		c.t.Fatalf("frame violates realtime.json: %v\n%s", err, data)
	}
	return doc.(map[string]any)
}

// expect reads the next frame and requires its type; it returns the payload.
func (c *wsClient) expect(typ string) map[string]any {
	c.t.Helper()
	f := c.next()
	if f["type"] != typ {
		c.t.Fatalf("got %v, want %s: %v", f["type"], typ, f)
	}
	p := f["payload"].(map[string]any)
	if seq, ok := f["seq"]; ok {
		p["_seq"] = seq
	}
	p["_ref"] = f["ref"]
	return p
}

func (c *wsClient) closedWith(code websocket.StatusCode) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), 3*time.Second)
	defer cancel()
	for {
		if _, _, err := c.ws.Read(ctx); err != nil {
			if got := websocket.CloseStatus(err); got != code {
				c.t.Errorf("closed with %d (%v), want %d", got, err, code)
			}
			return
		}
	}
}

func TestRealtime(t *testing.T) {
	a := newAuthHarness(t, true)
	a.publishSeed(a.signIn("editor@example.com", "editor"))
	a.setClock(noonInNY)
	srv := httptest.NewServer(a.h)
	defer srv.Close()
	sch := realtimeSchema(t)
	var hubClock atomic.Int64 // unix nanos; the hub's rate limits run on this
	hubClock.Store(time.Date(2026, 12, 8, 17, 0, 0, 0, time.UTC).UnixNano())
	a.hub.SetClock(func() time.Time { return time.Unix(0, hubClock.Load()).UTC() })

	cap, bob, eve := a.signIn("cap@example.com"), a.signIn("bob@example.com"), a.signIn("eve@example.com")
	_, team := a.do("POST", "/v1/teams", cap, `{"map_id":"`+seedMapID+`","name":"Park Rangers"}`)
	a.do("POST", "/v1/teams/join", bob, `{"invite_code":"`+str(team, "invite_code")+`"}`)
	_, r := a.do("POST", "/v1/races", cap, `{"map_id":"`+seedMapID+`","map_version":1,"team_id":"`+str(team, "id")+`"}`)
	race, ready := str(r, "id"), `{"ready":true,"bundle_sha256":"`+a.bundleSHA(cap)+`"}`
	a.do("PUT", "/v1/teams/"+str(team, "id")+"/ready", cap, ready)
	a.do("PUT", "/v1/teams/"+str(team, "id")+"/ready", bob, ready)
	capID, bobID := a.me(cap), a.me(bob)

	// Tickets: racers of an open race only; single use.
	if code, p := a.do("POST", "/v1/realtime/tickets", eve, `{"race_id":"`+race+`"}`); code != 403 || p["code"] != "not_a_participant" {
		t.Errorf("stranger's ticket: %d %v", code, p)
	}
	if code, _ := a.do("POST", "/v1/realtime/tickets", cap, `{"race_id":"0193a1c2-0000-7000-8000-000000000000"}`); code != 404 {
		t.Errorf("ticket for an unknown race: %d", code)
	}
	if code, _ := a.do("POST", "/v1/realtime/tickets", "", `{"race_id":"`+race+`"}`); code != 401 {
		t.Errorf("anonymous ticket: %d", code)
	}
	if _, status, err := dialRaw(t, srv, "made-up"); err == nil || status != 401 {
		t.Errorf("made-up ticket: %d %v", status, err)
	}
	used := a.ticket(cap, race)
	first, _, err := dialRaw(t, srv, used)
	if err != nil {
		t.Fatal(err)
	}
	if _, status, err := dialRaw(t, srv, used); err == nil || status != 401 {
		t.Errorf("reused ticket: %v", err)
	}
	// The first frame must be session.hello.
	rude := &wsClient{t: t, ws: first, schema: sch}
	rude.send("ping", map[string]any{})
	rude.closedWith(4400)

	// The captain connects in the lobby, then starts: the start is announced.
	capWS, w := a.connect(srv, sch, cap, race, -1)
	if w["seq"] != float64(0) || w["replay"] != "none" || w["team_id"] != team["id"] || w["user_id"] != capID ||
		w["pin_min_interval_seconds"] != float64(5) || w["heartbeat_interval_seconds"] != float64(25) {
		t.Errorf("welcome: %v", w)
	}
	if snap := capWS.expect("pin.snapshot"); len(snap["members"].([]any)) != 2 {
		t.Errorf("snapshot: %v", snap)
	}
	if code, s := a.do("POST", "/v1/races/"+race+"/start", cap, atStart); code != 200 {
		t.Fatalf("start: %d %v", code, s)
	}
	if st := capWS.expect("race.state"); st["status"] != "in_progress" || st["_seq"] != float64(1) || st["started_at"] != noonInNY {
		t.Errorf("race.state after start: %v", st)
	}

	// Bob joins: he gets the snapshot, the captain hears he is online.
	bobWS, w := a.connect(srv, sch, bob, race, -1)
	if w["seq"] != float64(1) {
		t.Errorf("bob's welcome: %v", w)
	}
	snap := bobWS.expect("pin.snapshot")
	for _, m := range snap["members"].([]any) {
		mm := m.(map[string]any)
		if (mm["user_id"] == capID || mm["user_id"] == bobID) && (mm["presence"] != "online" || mm["pin"] != nil) {
			t.Errorf("snapshot member: %v", mm)
		}
	}
	if p := capWS.expect("member.presence"); p["user_id"] != bobID || p["presence"] != "online" {
		t.Errorf("presence: %v", p)
	}

	// Pins fan out to teammates only, are rate limited, and reach a later snapshot.
	lions := stopFix[stopLions]
	pin := map[string]any{"lat": lions[0], "lng": lions[1], "accuracy_m": 9, "activity": "walking", "captured_at": noonInNY}
	capWS.send("pin.update", pin)
	if p := bobWS.expect("pin.updated"); p["user_id"] != capID || p["pin"].(map[string]any)["lat"] != lions[0] {
		t.Errorf("pin.updated: %v", p)
	}
	tooSoon := capWS.send("pin.update", pin)
	if e := capWS.expect("error"); e["code"] != "rate_limited" || e["_ref"] != tooSoon || e["retryable"] != true {
		t.Errorf("rate limit: %v", e)
	}
	capWS.send("pin.update", pin) // dropped quietly: one warning a minute
	ping := capWS.send("ping", map[string]any{})
	if p := capWS.expect("pong"); p["_ref"] != ping {
		t.Errorf("pong: %v", p)
	}
	capWS.sendRaw("this is not json")
	if e := capWS.expect("error"); e["code"] != "bad_message" {
		t.Errorf("bad frame: %v", e)
	}
	capWS.sendLoose("future.thing", map[string]any{"x": 1}) // unknown types are ignored
	capWS.sendLoose("pin.update", map[string]any{"lat": 123, "lng": 0, "accuracy_m": 1, "captured_at": noonInNY})
	if e := capWS.expect("error"); e["code"] != "bad_message" {
		t.Errorf("bad pin: %v", e)
	}

	// Sync is announced to the team: check-in progress, unlock, completion.
	a.setClock("2026-12-08T17:02:00Z")
	capDev, bobDev := newID(), newID()
	a.syncBatch(cap, race, capDev, []map[string]any{unlock(60_000, stopClock)})
	for _, c := range []*wsClient{capWS, bobWS} {
		p := c.expect("team.checkin_progress")
		if p["stop_id"] != stopClock || p["_seq"] != float64(2) || p["required_count"] != float64(2) || p["waiting_on_user_ids"].([]any)[0] != bobID {
			t.Errorf("checkin progress: %v", p)
		}
	}
	a.syncBatch(bob, race, bobDev, []map[string]any{unlock(70_000, stopClock), answer(80_000, stopClock, "answer_text", "4")})
	if p := capWS.expect("team.stop_unlocked"); p["stop_id"] != stopClock || p["method"] != "geofence" || p["_seq"] != float64(3) {
		t.Errorf("stop unlocked: %v", p)
	}
	if p := capWS.expect("team.stop_completed"); p["outcome"] != "passed" || p["next_stop_id"] != stopLions || p["completed_at"] != "2026-12-08T17:01:20Z" {
		t.Errorf("stop completed: %v", p)
	}

	// The captain's next live pin is at the lions, so bob's check-in there unlocks by proximity.
	hubClock.Add(int64(30 * time.Second))
	capWS.send("pin.update", pin)
	capWS.send("ping", map[string]any{})
	capWS.expect("pong") // frames are handled in order, so the pin is stored by now
	bobWS.expect("team.stop_unlocked")
	bobWS.expect("team.stop_completed")
	bobWS.expect("pin.updated")
	_, res := a.syncBatch(bob, race, bobDev, []map[string]any{unlock(100_000, stopLions)})
	if s := res["race"].(map[string]any)["stops"].([]any)[1].(map[string]any); s["state"] != "unlocked" || s["unlock_method"] != "proximity" {
		t.Errorf("proximity from a live pin: %v", s)
	}
	if p := capWS.expect("team.stop_unlocked"); p["method"] != "proximity" || p["_seq"] != float64(5) {
		t.Errorf("proximity unlock: %v", p)
	}

	// Pausing hides the racer's pin; the captain's pin is in a fresh snapshot.
	bobWS.send("pin.pause", map[string]any{"paused": true})
	if p := capWS.expect("member.presence"); p["user_id"] != bobID || p["presence"] != "paused" {
		t.Errorf("paused: %v", p)
	}

	// Reconnecting replaces the old socket (4409) and replays what was missed.
	again, w := a.connect(srv, sch, bob, race, 3)
	if w["replay"] != "events" || w["seq"] != float64(5) {
		t.Errorf("welcome on reconnect: %v", w)
	}
	if p := again.expect("team.stop_completed"); p["_seq"] != float64(4) {
		t.Errorf("replayed: %v", p)
	}
	if p := again.expect("team.stop_unlocked"); p["_seq"] != float64(5) {
		t.Errorf("replayed: %v", p)
	}
	snap = again.expect("pin.snapshot")
	for _, m := range snap["members"].([]any) {
		if mm := m.(map[string]any); mm["user_id"] == capID && (mm["pin"] == nil || mm["pin"].(map[string]any)["activity"] != "walking") {
			t.Errorf("captain's pin missing from the snapshot: %v", mm)
		}
	}
	bobWS.closedWith(4409)

	// Abandoning is announced; the room then refuses new tickets.
	if code, _ := a.do("POST", "/v1/races/"+race+"/abandon", cap, ""); code != 200 {
		t.Fatalf("abandon: %d", code)
	}
	if st := again.expect("race.state"); st["status"] != "abandoned" || st["leaderboard_eligible"] != false {
		t.Errorf("race.state after abandon: %v", st)
	}
	if code, p := a.do("POST", "/v1/realtime/tickets", cap, `{"race_id":"`+race+`"}`); code != 409 || p["code"] != "race_not_active" {
		t.Errorf("ticket for a closed race: %d %v", code, p)
	}
}
