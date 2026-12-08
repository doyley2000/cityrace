package realtime

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/doyley2000/cityrace/backend/internal/races"
)

func drain(c *conn) []envelope {
	var out []envelope
	for {
		select {
		case b := <-c.send:
			var e envelope
			_ = json.Unmarshal(b, &e)
			out = append(out, e)
		default:
			return out
		}
	}
}

func TestReplayAndTickets(t *testing.T) {
	now := time.Date(2026, 12, 8, 17, 0, 0, 0, time.UTC)
	h := NewHub(nil, nil)
	h.SetClock(func() time.Time { return now })
	var race races.Race
	race.ID, race.Status = uuid.Must(uuid.NewV7()), "in_progress"
	user := uuid.Must(uuid.NewV7())
	race.Participants = []uuid.UUID{user}
	note := Message{Type: TypeStopUnlocked, Payload: map[string]any{"stop_id": "a"}}

	h.Publish(race.ID)             // nothing to say: no room is made
	h.Publish(race.ID, note, note) // seq 1, 2
	now = now.Add(20 * time.Minute)
	h.Publish(race.ID, note) // seq 3; the first two are now too old to replay

	join := func(last *int64) (string, []envelope) {
		c := &conn{user: user, send: make(chan []byte, sendBuffer), kick: func(websocket.StatusCode, string) {}}
		h.join(c, race, "hello-id", last)
		frames := drain(c)
		var w struct {
			Replay string `json:"replay"`
		}
		_ = json.Unmarshal(frames[0].Payload, &w)
		return w.Replay, frames
	}
	seq := func(v int64) *int64 { return &v }
	if replay, frames := join(seq(0)); replay != "full_resync" || len(frames) != 3 || frames[1].Type != TypeRaceState || *frames[1].Seq != 3 {
		t.Errorf("gap too old: %s %d frames", replay, len(frames))
	}
	if replay, frames := join(seq(2)); replay != "events" || len(frames) != 3 || *frames[1].Seq != 3 {
		t.Errorf("gap in the log: %s %d frames", replay, len(frames))
	}
	if replay, frames := join(seq(3)); replay != "none" || len(frames) != 2 || frames[1].Type != typeSnapshot {
		t.Errorf("up to date: %s %d frames", replay, len(frames))
	}
	if replay, _ := join(nil); replay != "none" {
		t.Errorf("first connection: %s", replay)
	}

	// Tickets are single use and expire.
	h.tickets["fresh"] = ticket{user: user, race: race.ID, expires: now.Add(TicketTTL)}
	h.tickets["stale"] = ticket{user: user, race: race.ID, expires: now.Add(-time.Second)}
	if _, ok := h.redeem("fresh"); !ok {
		t.Error("fresh ticket refused")
	}
	if _, ok := h.redeem("fresh"); ok {
		t.Error("ticket redeemed twice")
	}
	if _, ok := h.redeem("stale"); ok {
		t.Error("expired ticket accepted")
	}

	// A slow racer is dropped rather than blocking the room.
	kicked := false
	slow := &conn{send: make(chan []byte, 1), kick: func(websocket.StatusCode, string) { kicked = true }}
	slow.push([]byte("1"))
	slow.push([]byte("2"))
	if !kicked {
		t.Error("full buffer did not drop the racer")
	}
}

func TestPinInterval(t *testing.T) {
	cases := map[string]int{
		`{"rules":{"team":{"live_pins":{"min_interval_seconds":12}}}}`: 12,
		`{"rules":{"team":{}}}`: 5,
		`not json`:              5,
	}
	for doc, want := range cases {
		if got := pinInterval([]byte(doc)); got != want {
			t.Errorf("%s: got %d", doc, got)
		}
	}
}
