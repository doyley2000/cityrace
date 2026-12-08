package realtime

import (
	"encoding/json"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/doyley2000/cityrace/backend/internal/engine"
)

// Message types of contracts/realtime.json.
const (
	typeHello      = "session.hello"
	typeWelcome    = "session.welcome"
	typePinUpdate  = "pin.update"
	typePinPause   = "pin.pause"
	typePing       = "ping"
	typePong       = "pong"
	typeSnapshot   = "pin.snapshot"
	typePinUpdated = "pin.updated"
	typePresence   = "member.presence"
	typeError      = "error"

	TypeCheckinProgress = "team.checkin_progress"
	TypeStopUnlocked    = "team.stop_unlocked"
	TypeStopCompleted   = "team.stop_completed"
	TypeRaceState       = "race.state"
	TypeMovementNotice  = "movement.notice"
)

// envelope is the frame every message travels in.
type envelope struct {
	V       int             `json:"v"`
	Type    string          `json:"type"`
	ID      string          `json:"id"`
	TS      string          `json:"ts"`
	Ref     string          `json:"ref,omitempty"`
	Seq     *int64          `json:"seq,omitempty"`
	Payload json.RawMessage `json:"payload"`
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func frame(now time.Time, typ, ref string, seq *int64, payload any) []byte {
	p, err := json.Marshal(payload)
	if err != nil {
		p = []byte(`{}`)
	}
	b, _ := json.Marshal(envelope{V: 1, Type: typ, ID: uuid.Must(uuid.NewV7()).String(), TS: stamp(now), Ref: ref, Seq: seq, Payload: p})
	return b
}

// Pin is a racer's live position (realtime.json #/$defs/Pin).
type Pin struct {
	Lat        float64  `json:"lat"`
	Lng        float64  `json:"lng"`
	AccuracyM  float64  `json:"accuracy_m"`
	HeadingDeg *float64 `json:"heading_deg,omitempty"`
	SpeedMps   *float64 `json:"speed_mps,omitempty"`
	Activity   string   `json:"activity,omitempty"`
	BatteryPct *int     `json:"battery_pct,omitempty"`
	CapturedAt string   `json:"captured_at"`
}

func (p Pin) valid() bool {
	return p.Lat >= -90 && p.Lat <= 90 && p.Lng >= -180 && p.Lng <= 180 && p.AccuracyM >= 0 && p.AccuracyM <= 10000 && p.CapturedAt != ""
}

// Message is a durable notification: a fact already committed by sync or the
// race lifecycle, announced to the team with a sequence number.
type Message struct {
	Type    string
	Payload any
}

// TeamRule is the check-in rule of a map, for progress notifications.
type TeamRule struct {
	Rule           string
	QuorumFraction float64
}

// Required is how many racers the rule needs out of n.
func (t TeamRule) Required(n int) int {
	switch t.Rule {
	case "any_member":
		return 1
	case "quorum":
		return max(1, int(math.Ceil(t.QuorumFraction*float64(n)-1e-9)))
	}
	return max(1, n)
}

// RaceView is the race as notifications describe it.
type RaceView struct {
	RaceID     uuid.UUID
	Status     string
	Eligible   bool
	StartedAt  *time.Time
	FinishedAt *time.Time
	Progress   engine.State
}

func stateMessage(r RaceView) Message {
	p := map[string]any{
		"race_id": r.RaceID, "status": r.Status, "leaderboard_eligible": r.Eligible,
		"unlocked_stop_ids": []string{}, "completed_stop_ids": []string{},
		"penalty_seconds": r.Progress.PenaltySeconds(), "bonus_seconds": r.Progress.BonusSeconds,
	}
	if r.StartedAt != nil {
		p["started_at"] = stamp(*r.StartedAt)
	}
	if r.FinishedAt != nil {
		p["finished_at"] = stamp(*r.FinishedAt)
	}
	var unlocked, completed []string
	for _, s := range r.Progress.Stops {
		switch s.State {
		case engine.Unlocked:
			unlocked = append(unlocked, s.StopID)
		case engine.Completed:
			completed = append(completed, s.StopID)
		}
	}
	if unlocked != nil {
		p["unlocked_stop_ids"] = unlocked
	}
	if completed != nil {
		p["completed_stop_ids"] = completed
	}
	return Message{Type: TypeRaceState, Payload: p}
}

// Diff lists the notifications that take a team from the race as it was
// (before, statusBefore) to the race as it is now. Times are derived from the
// race clock; a skip, which has no completion time, is stamped now.
func Diff(before engine.State, statusBefore string, after RaceView, rule TeamRule, now time.Time) []Message {
	var out []Message
	at := func(ms *int64) string {
		if ms == nil || after.StartedAt == nil {
			return stamp(now)
		}
		return stamp(after.StartedAt.Add(time.Duration(*ms) * time.Millisecond))
	}
	next := any(nil)
	for _, s := range after.Progress.Stops {
		if s.State == engine.Visible || s.State == engine.Unlocked {
			next = s.StopID
			break
		}
	}
	users := after.Progress.Users
	for i, s := range after.Progress.Stops {
		var old engine.Stop
		if i < len(before.Stops) {
			old = before.Stops[i]
		}
		opened := s.State == engine.Unlocked || s.State == engine.Completed
		wasOpen := old.State == engine.Unlocked || old.State == engine.Completed || old.State == engine.Skipped
		if len(s.CheckedIn) != len(old.CheckedIn) && s.State == engine.Visible {
			waiting := []string{}
			for _, u := range users {
				if !contains(s.CheckedIn, u) {
					waiting = append(waiting, u)
				}
			}
			out = append(out, Message{TypeCheckinProgress, map[string]any{
				"stop_id": s.StopID, "rule": rule.Rule, "satisfied_user_ids": s.CheckedIn, "waiting_on_user_ids": waiting,
				"required_count": rule.Required(len(users)),
			}})
		}
		if opened && !wasOpen && s.UnlockMethod != "" {
			out = append(out, Message{TypeStopUnlocked, map[string]any{"stop_id": s.StopID, "unlocked_at": at(s.UnlockedMs), "method": s.UnlockMethod}})
		}
		if (s.State == engine.Completed || s.State == engine.Skipped) && old.State != s.State {
			outcome := "passed"
			if s.State == engine.Skipped {
				outcome = "skipped"
			}
			out = append(out, Message{TypeStopCompleted, map[string]any{
				"stop_id": s.StopID, "completed_at": at(s.CompletedMs), "outcome": outcome, "penalty_seconds": s.PenaltySeconds, "next_stop_id": next,
			}})
		}
	}
	if after.Status != statusBefore {
		out = append(out, stateMessage(after))
	}
	return out
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
