// Package realtime is the WebSocket hub of contracts/realtime.json
// (subprotocol cityrace.v1): single-use tickets, live teammate pins, presence,
// and `team.*` notifications of facts that sync already committed.
//
// Realtime is best-effort and never the source of truth. Pins live in memory
// only (latest per racer). The hub is one process: running more than one API
// instance needs a shared bus first (see the B9 notes).
package realtime

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/doyley2000/cityrace/backend/internal/geo"
	"github.com/doyley2000/cityrace/backend/internal/platform/httpx"
	"github.com/doyley2000/cityrace/backend/internal/races"
)

const (
	Subprotocol = "cityrace.v1"
	TicketTTL   = 60 * time.Second
	replayFor   = 15 * time.Minute
	replayMax   = 500
	maxFrame    = 8 << 10
	sendBuffer  = 64
	seenEvery   = 10 * time.Second // how often a racer's pins are written through as presence

	closeProtocol   websocket.StatusCode = 4400
	closeForbidden  websocket.StatusCode = 4403
	closeSuperseded websocket.StatusCode = 4409
)

// Presence receives live pins so team proximity rules see them.
type Presence interface {
	Seen(ctx context.Context, raceID, user uuid.UUID, p geo.Point) error
}

type ticket struct {
	user, race uuid.UUID
	expires    time.Time
}

type conn struct {
	user     uuid.UUID
	send     chan []byte
	kick     func(websocket.StatusCode, string)
	lastPin  time.Time
	lastWarn time.Time
	lastSeen time.Time
}

type logged struct {
	seq   int64
	at    time.Time
	frame []byte
}

type room struct {
	seq    int64
	conns  map[uuid.UUID]*conn
	pins   map[uuid.UUID]Pin
	paused map[uuid.UUID]bool
	log    []logged
	active time.Time
}

type Hub struct {
	races     *races.Service
	presence  Presence
	now       func() time.Time
	Heartbeat time.Duration // client ping interval; idle sockets close after 3

	mu      sync.Mutex
	tickets map[string]ticket
	rooms   map[uuid.UUID]*room
}

// NewHub builds a hub. presence may be nil.
func NewHub(rs *races.Service, presence Presence) *Hub {
	return &Hub{races: rs, presence: presence, now: time.Now, Heartbeat: 25 * time.Second,
		tickets: map[string]ticket{}, rooms: map[uuid.UUID]*room{}}
}

// SetClock replaces the clock (tests).
func (h *Hub) SetClock(now func() time.Time) { h.now = now }

// Ticket mints a single-use ticket for a racer of a race that is in the lobby
// or in progress. Errors: 404 race_not_found, 403 not_a_participant, 409 race_not_active.
func (h *Hub) Ticket(ctx context.Context, user, raceID uuid.UUID) (string, time.Time, error) {
	r, err := h.races.Get(ctx, raceID, user)
	if err != nil {
		return "", time.Time{}, err
	}
	if r.Status != "lobby" && r.Status != "in_progress" {
		return "", time.Time{}, httpx.E(http.StatusConflict, "race_not_active", "this race is "+r.Status)
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", time.Time{}, err
	}
	tok, now := base64.RawURLEncoding.EncodeToString(raw), h.now()
	h.mu.Lock()
	defer h.mu.Unlock()
	for k, t := range h.tickets { // sweep while we are here
		if now.After(t.expires) {
			delete(h.tickets, k)
		}
	}
	for id, rm := range h.rooms {
		if len(rm.conns) == 0 && now.Sub(rm.active) > replayFor {
			delete(h.rooms, id)
		}
	}
	h.tickets[tok] = ticket{user: user, race: raceID, expires: now.Add(TicketTTL)}
	return tok, now.Add(TicketTTL), nil
}

func (h *Hub) redeem(tok string) (ticket, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	t, ok := h.tickets[tok]
	delete(h.tickets, tok)
	return t, ok && !h.now().After(t.expires)
}

func (h *Hub) room(id uuid.UUID) *room {
	rm := h.rooms[id]
	if rm == nil {
		rm = &room{conns: map[uuid.UUID]*conn{}, pins: map[uuid.UUID]Pin{}, paused: map[uuid.UUID]bool{}}
		h.rooms[id] = rm
	}
	rm.active = h.now()
	return rm
}

// push queues a frame; a racer whose buffer is full is too slow and is dropped.
func (c *conn) push(b []byte) {
	select {
	case c.send <- b:
	default:
		c.kick(websocket.StatusPolicyViolation, "too slow")
	}
}

func (rm *room) fanout(b []byte, except uuid.UUID) {
	for u, c := range rm.conns {
		if u != except {
			c.push(b)
		}
	}
}

// Publish announces durable facts to everyone connected to the race and keeps
// them for replay. It never blocks and is safe to call with nobody connected.
func (h *Hub) Publish(raceID uuid.UUID, msgs ...Message) {
	if len(msgs) == 0 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	rm, now := h.room(raceID), h.now()
	for _, m := range msgs {
		rm.seq++
		seq := rm.seq
		b := frame(now, m.Type, "", &seq, m.Payload)
		rm.log = append(rm.log, logged{seq: seq, at: now, frame: b})
		rm.fanout(b, uuid.Nil)
	}
	for len(rm.log) > replayMax || (len(rm.log) > 0 && now.Sub(rm.log[0].at) > replayFor) {
		rm.log = rm.log[1:]
	}
}

// Changed publishes what a sync or a lifecycle call changed.
func (h *Hub) Changed(before races.Race, after races.Race) {
	rule := TeamRule{Rule: "all_active_members", QuorumFraction: 0.5}
	var doc struct {
		Rules struct {
			Team struct {
				Rule   string   `json:"checkin_rule"`
				Quorum *float64 `json:"quorum_fraction"`
			} `json:"team"`
		} `json:"rules"`
	}
	if json.Unmarshal(after.Document, &doc) == nil {
		if doc.Rules.Team.Rule != "" {
			rule.Rule = doc.Rules.Team.Rule
		}
		if doc.Rules.Team.Quorum != nil {
			rule.QuorumFraction = *doc.Rules.Team.Quorum
		}
	}
	msgs := Diff(before.Progress, before.Status, view(after), rule, h.now())
	known := map[uuid.UUID]bool{}
	for _, v := range before.Violations {
		known[v.ID] = true
	}
	for _, v := range after.Violations {
		if known[v.ID] {
			continue
		}
		at := h.now()
		if after.StartedAt != nil {
			at = after.StartedAt.Add(time.Duration(v.StartedMs) * time.Millisecond)
		}
		msgs = append(msgs, Message{TypeMovementNotice, map[string]any{
			"user_id": v.UserID, "activity": v.Activity, "action": v.Action, "penalty_seconds": v.PenaltySeconds, "occurred_at": stamp(at),
		}})
	}
	if before.Disqualified != after.Disqualified && before.Status == after.Status {
		msgs = append(msgs, stateMessage(view(after))) // eligibility changed
	}
	h.Publish(after.ID, msgs...)
}

func view(r races.Race) RaceView {
	return RaceView{RaceID: r.ID, Status: r.Status, Eligible: r.Eligible(),
		StartedAt: r.StartedAt, FinishedAt: r.FinishedAt, Progress: r.Progress}
}

// ServeHTTP upgrades GET /v1/realtime?ticket=... The ticket is the credential,
// so any origin may connect.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	t, ok := h.redeem(r.URL.Query().Get("ticket"))
	if !ok {
		httpx.WriteProblem(w, r, http.StatusUnauthorized, "unauthorized", "ticket invalid or expired")
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{Subprotocol}, OriginPatterns: []string{"*"}})
	if err != nil {
		return // Accept already answered
	}
	ws.SetReadLimit(maxFrame)
	if ws.Subprotocol() != Subprotocol {
		_ = ws.Close(closeProtocol, "subprotocol "+Subprotocol+" required")
		return
	}
	h.serve(r.Context(), ws, t)
}

type hello struct {
	RaceID  uuid.UUID `json:"race_id"`
	LastSeq *int64    `json:"last_seq"`
}

func (h *Hub) read(ctx context.Context, ws *websocket.Conn, wait time.Duration) (envelope, error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	var e envelope
	_, data, err := ws.Read(ctx)
	if err != nil {
		return e, err
	}
	if json.Unmarshal(data, &e) != nil || e.Type == "" {
		return envelope{}, nil // not a frame of ours: answered with bad_message
	}
	return e, nil
}

func (h *Hub) serve(ctx context.Context, ws *websocket.Conn, t ticket) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	first, err := h.read(ctx, ws, 10*time.Second)
	var hi hello
	if err != nil || first.Type != typeHello || json.Unmarshal(first.Payload, &hi) != nil {
		_ = ws.Close(closeProtocol, "session.hello expected first")
		return
	}
	if hi.RaceID != t.race {
		_ = ws.Close(closeForbidden, "ticket is for another race")
		return
	}
	race, err := h.races.Get(ctx, t.race, t.user)
	if err != nil {
		_ = ws.Close(closeForbidden, "not in this race")
		return
	}

	var once sync.Once
	c := &conn{user: t.user, send: make(chan []byte, sendBuffer)}
	c.kick = func(code websocket.StatusCode, reason string) {
		once.Do(func() {
			go func() { // close frame first: cancelling the read would drop the socket without one
				_ = ws.Close(code, reason)
				cancel()
			}()
		})
	}
	h.join(c, race, first.ID, hi.LastSeq)
	defer h.leave(c, t.race)

	go func() { // writer
		for {
			select {
			case <-ctx.Done():
				return
			case b := <-c.send:
				wctx, done := context.WithTimeout(ctx, 10*time.Second)
				err := ws.Write(wctx, websocket.MessageText, b)
				done()
				if err != nil {
					c.kick(websocket.StatusGoingAway, "write failed")
					return
				}
			}
		}
	}()

	interval := time.Duration(pinInterval(race.Document)) * time.Second
	for {
		e, err := h.read(ctx, ws, 3*h.Heartbeat)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				c.kick(websocket.StatusPolicyViolation, "no heartbeat")
			}
			c.kick(websocket.StatusNormalClosure, "")
			return
		}
		h.handle(ctx, c, t.race, e, interval)
	}
}

// pinInterval is team.live_pins.min_interval_seconds of the map (default 5).
func pinInterval(doc []byte) int {
	var d struct {
		Rules struct {
			Team struct {
				LivePins struct {
					Min *int `json:"min_interval_seconds"`
				} `json:"live_pins"`
			} `json:"team"`
		} `json:"rules"`
	}
	if json.Unmarshal(doc, &d) == nil && d.Rules.Team.LivePins.Min != nil {
		return *d.Rules.Team.LivePins.Min
	}
	return 5
}

func (rm *room) presence(u uuid.UUID) string {
	switch {
	case rm.paused[u]:
		return "paused"
	case rm.conns[u] != nil:
		return "online"
	}
	return "offline"
}

// join registers the connection, replacing an older one from the same racer,
// and sends welcome, any replay and the pin snapshot.
func (h *Hub) join(c *conn, race races.Race, helloID string, lastSeq *int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	rm, now := h.room(race.ID), h.now()
	if old := rm.conns[c.user]; old != nil {
		old.kick(closeSuperseded, "superseded by a newer connection")
	}
	rm.conns[c.user] = c

	replay, from := "none", len(rm.log)
	if lastSeq != nil && *lastSeq < rm.seq {
		replay = "full_resync"
		for i, l := range rm.log {
			if l.seq == *lastSeq+1 {
				replay, from = "events", i
				break
			}
		}
	}
	welcome := map[string]any{
		"race_id": race.ID, "team_id": race.TeamID, "user_id": c.user, "server_time": stamp(now),
		"heartbeat_interval_seconds": int(h.Heartbeat / time.Second), "pin_min_interval_seconds": pinInterval(race.Document),
		"seq": rm.seq, "replay": replay,
	}
	c.push(frame(now, typeWelcome, helloID, nil, welcome))
	switch replay {
	case "events":
		for _, l := range rm.log[from:] {
			c.push(l.frame)
		}
	case "full_resync":
		seq := rm.seq
		m := stateMessage(view(race))
		c.push(frame(now, m.Type, "", &seq, m.Payload))
	}
	members := make([]map[string]any, 0, len(race.Participants))
	for _, u := range race.Participants {
		m := map[string]any{"user_id": u, "presence": rm.presence(u), "pin": nil}
		if p, ok := rm.pins[u]; ok && u != c.user {
			m["pin"] = p
		}
		members = append(members, m)
	}
	c.push(frame(now, typeSnapshot, "", nil, map[string]any{"members": members}))
	rm.fanout(frame(now, typePresence, "", nil, map[string]any{"user_id": c.user, "presence": rm.presence(c.user)}), c.user)
}

func (h *Hub) leave(c *conn, raceID uuid.UUID) {
	h.mu.Lock()
	defer h.mu.Unlock()
	rm := h.rooms[raceID]
	if rm == nil || rm.conns[c.user] != c {
		return // superseded: the newer connection owns the slot
	}
	delete(rm.conns, c.user)
	now := h.now()
	rm.active = now
	rm.fanout(frame(now, typePresence, "", nil, map[string]any{"user_id": c.user, "presence": rm.presence(c.user), "last_seen_at": stamp(now)}), c.user)
}

func (h *Hub) handle(ctx context.Context, c *conn, raceID uuid.UUID, e envelope, interval time.Duration) {
	now := h.now()
	fail := func(code, msg string) {
		c.push(frame(now, typeError, e.ID, nil, map[string]any{"code": code, "message": msg, "retryable": false}))
	}
	switch e.Type {
	case "":
		fail("bad_message", "not a cityrace.v1 frame")
	case typePing:
		c.push(frame(now, typePong, e.ID, nil, map[string]any{"server_time": stamp(now)}))
	case typePinPause:
		var p struct {
			Paused *bool `json:"paused"`
		}
		if json.Unmarshal(e.Payload, &p) != nil || p.Paused == nil {
			fail("bad_message", "pin.pause needs paused")
			return
		}
		h.mu.Lock()
		rm := h.room(raceID)
		rm.paused[c.user] = *p.Paused
		if *p.Paused {
			delete(rm.pins, c.user) // stop sharing means the last pin goes too
		}
		rm.fanout(frame(now, typePresence, "", nil, map[string]any{"user_id": c.user, "presence": rm.presence(c.user)}), c.user)
		h.mu.Unlock()
	case typePinUpdate:
		var p Pin
		if json.Unmarshal(e.Payload, &p) != nil || !p.valid() {
			fail("bad_message", "pin.update needs lat, lng, accuracy_m and captured_at in range")
			return
		}
		h.mu.Lock()
		rm := h.room(raceID)
		if rm.paused[c.user] {
			h.mu.Unlock()
			return
		}
		// A little early is fine: timers on phones are not exact.
		if !c.lastPin.IsZero() && now.Sub(c.lastPin) < interval*9/10 {
			warn := now.Sub(c.lastWarn) >= time.Minute
			if warn {
				c.lastWarn = now
			}
			h.mu.Unlock()
			if warn {
				c.push(frame(now, typeError, e.ID, nil, map[string]any{"code": "rate_limited", "message": "pins are arriving too fast and are being dropped", "retryable": true}))
			}
			return
		}
		c.lastPin = now
		rm.pins[c.user] = p
		rm.fanout(frame(now, typePinUpdated, "", nil, map[string]any{"user_id": c.user, "pin": p}), c.user)
		write := h.presence != nil && now.Sub(c.lastSeen) >= seenEvery
		if write {
			c.lastSeen = now
		}
		h.mu.Unlock()
		if write {
			_ = h.presence.Seen(ctx, raceID, c.user, geo.Point{Lat: p.Lat, Lng: p.Lng})
		}
	}
	// Unknown types are ignored (forward compatibility).
}
