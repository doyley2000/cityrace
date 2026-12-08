// Package races owns the race lifecycle: create (solo or for a team in the
// lobby), start (server-stamped clock, ADR-0003), abandon and time-out. Progress
// inside a running race comes from sync (internal/sync).
package races

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/doyley2000/cityrace/backend/internal/engine"
	"github.com/doyley2000/cityrace/backend/internal/geo"
	"github.com/doyley2000/cityrace/backend/internal/maps"
	"github.com/doyley2000/cityrace/backend/internal/platform/httpx"
	"github.com/doyley2000/cityrace/backend/internal/races/store"
	"github.com/doyley2000/cityrace/backend/internal/teams"
	teamstore "github.com/doyley2000/cityrace/backend/internal/teams/store"
)

var (
	errNotFound = httpx.E(http.StatusNotFound, "race_not_found", "")
	errNotYours = httpx.E(http.StatusForbidden, "not_a_participant", "you are not in this race")
	errLeader   = httpx.E(http.StatusForbidden, "captain_only", "only the team captain (or the solo racer) can do this")
)

// Race is a race row with what its API form needs.
type Race struct {
	store.Race
	MapTitle     string
	Participants []uuid.UUID
	Document     []byte // the pinned version, authoring form (server-side only)
	// Progress is the engine state: as folded by sync once started, and a
	// fresh race over the map while still in the lobby.
	Progress engine.State
	// Violations are the movement rules that fired (from synced telemetry).
	Violations []store.ListViolationsRow
}

// Eligible reports whether the race can (still) be ranked.
func (r Race) Eligible() bool {
	return !r.Disqualified && (r.Status == "lobby" || r.Status == "in_progress" || r.Status == "finished")
}

type Service struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool, now: time.Now} }

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// rules is the part of a version document the lifecycle reads.
type rules struct {
	Start *struct {
		Location geo.Point `json:"location"`
		RadiusM  *float64  `json:"radius_m"`
	} `json:"start"`
	Rules struct {
		AllowRemoteStart bool `json:"allow_remote_start"`
		Scoring          struct {
			TimeLimitSeconds int `json:"time_limit_seconds"`
		} `json:"scoring"`
		Verification struct {
			Factor   *float64 `json:"accuracy_slack_factor"`
			MaxSlack *float64 `json:"max_accuracy_slack_m"`
		} `json:"verification"`
		Team struct {
			AllowSolo *bool `json:"allow_solo"`
			MinSize   *int  `json:"min_size"`
		} `json:"team"`
	} `json:"rules"`
}

func or[T any](p *T, def T) T {
	if p != nil {
		return *p
	}
	return def
}

// version loads the pinned version, refusing retired versions and archived maps.
func version(ctx context.Context, q *store.Queries, mapID string, v int32) (store.GetVersionForRaceRow, rules, error) {
	row, err := q.GetVersionForRace(ctx, store.GetVersionForRaceParams{MapID: mapID, Version: v})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, rules{}, httpx.E(http.StatusNotFound, "version_not_found", "no published version with that number")
	} else if err != nil {
		return row, rules{}, err
	}
	var r rules
	if err := json.Unmarshal(row.Document, &r); err != nil {
		return row, r, fmt.Errorf("decode version: %w", err)
	}
	return row, r, nil
}

func unavailable(row store.GetVersionForRaceRow) error {
	if row.Status == "retired" || row.ArchivedAt != nil || row.BundleSha256 == nil {
		return httpx.E(http.StatusConflict, "map_unavailable", "this map version is no longer offered")
	}
	return nil
}

// Create opens a race in the lobby: solo when teamID is nil, else for the
// caller's team (captain only, one open race per team).
func (s *Service) Create(ctx context.Context, user uuid.UUID, mapID string, mapVersion int, teamID, key *uuid.UUID) (Race, error) {
	if id, ok := teams.Idempotent(ctx, s.pool, user, key, "createRace"); ok {
		return s.Get(ctx, id, user)
	}
	// A race that ran out of time unseen is over: it must not count as the open one.
	if err := s.timeOutOverdue(ctx, user); err != nil {
		return Race{}, err
	}
	var id uuid.UUID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		row, r, err := version(ctx, q, mapID, int32(mapVersion))
		if err != nil {
			return err
		}
		if err := unavailable(row); err != nil {
			return err
		}
		if teamID == nil {
			if !or(r.Rules.Team.AllowSolo, true) {
				return httpx.E(http.StatusUnprocessableEntity, "solo_not_allowed", "this map is for teams only")
			}
			if _, err := q.OpenSoloRace(ctx, store.OpenSoloRaceParams{CreatedBy: user, MapID: mapID}); err == nil {
				return httpx.E(http.StatusConflict, "race_exists", "you already have an open solo race on this map")
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		} else {
			t, err := lockTeam(ctx, tx, *teamID)
			if err != nil {
				return err
			}
			switch {
			case !t.Has(user):
				return httpx.E(http.StatusForbidden, "not_a_member", "you are not in this team")
			case t.Captain() != user:
				return errLeader
			case t.MapID != mapID:
				return httpx.E(http.StatusUnprocessableEntity, "team_map_mismatch", "this team was created for another map")
			case t.Status != "lobby" || t.ActiveRaceID != nil:
				return httpx.E(http.StatusConflict, "race_exists", "this team already has an open race")
			}
			// Readiness was for whatever bundle members had; the race pins the version now.
			if err := teamstore.New(tx).ResetReady(ctx, t.ID); err != nil {
				return err
			}
		}
		id = uuid.Must(uuid.NewV7())
		if _, err := q.CreateRace(ctx, store.CreateRaceParams{ID: id, MapID: mapID, MapVersion: int32(mapVersion), TeamID: teamID, CreatedBy: user}); err != nil {
			return fmt.Errorf("create race: %w", err)
		}
		if teamID == nil {
			if err := q.AddParticipant(ctx, store.AddParticipantParams{RaceID: id, UserID: user}); err != nil {
				return err
			}
		}
		return teams.Remember(ctx, tx, user, key, "createRace", id)
	})
	if err != nil {
		return Race{}, err
	}
	return s.Get(ctx, id, user)
}

func lockTeam(ctx context.Context, tx pgx.Tx, id uuid.UUID) (teams.Team, error) {
	row, err := teamstore.New(tx).GetTeamForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return teams.Team{}, httpx.E(http.StatusNotFound, "team_not_found", "")
	} else if err != nil {
		return teams.Team{}, err
	}
	return teams.Load(ctx, tx, row)
}

// load builds a Race from its row; participants of a team race still in the
// lobby are the team's current members.
func load(ctx context.Context, db store.DBTX, r store.Race) (Race, error) {
	q := store.New(db)
	out := Race{Race: r}
	v, err := q.GetVersionForRace(ctx, store.GetVersionForRaceParams{MapID: r.MapID, Version: r.MapVersion})
	if err != nil {
		return out, fmt.Errorf("load version: %w", err)
	}
	out.MapTitle, out.Document = v.Title, v.Document
	if out.Participants, err = q.ListParticipants(ctx, r.ID); err != nil {
		return out, err
	}
	if r.TeamID != nil && r.Status == "lobby" {
		members, err := teamstore.New(db).ListMembers(ctx, *r.TeamID)
		if err != nil {
			return out, err
		}
		out.Participants = out.Participants[:0]
		for _, m := range members {
			out.Participants = append(out.Participants, m.UserID)
		}
	}
	var eng *engine.Race
	if r.State != nil {
		eng, err = engine.Load(v.Document, r.State)
	} else {
		eng, err = engine.New(v.Document, nil)
	}
	if err != nil {
		return out, err
	}
	out.Progress = eng.State
	if out.Violations, err = q.ListViolations(ctx, r.ID); err != nil {
		return out, err
	}
	return out, nil
}

func (r Race) has(user uuid.UUID) bool {
	if r.CreatedBy == user {
		return true
	}
	for _, p := range r.Participants {
		if p == user {
			return true
		}
	}
	return false
}

// Get returns the race for a participant, timing it out first if its limit passed.
func (s *Service) Get(ctx context.Context, id, user uuid.UUID) (Race, error) {
	row, err := store.New(s.pool).GetRace(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Race{}, errNotFound
	} else if err != nil {
		return Race{}, err
	}
	if row.Status == "in_progress" && row.TimeLimitAt != nil && !s.now().Before(*row.TimeLimitAt) {
		if row, err = s.timeOut(ctx, id); err != nil {
			return Race{}, err
		}
	}
	out, err := load(ctx, s.pool, row)
	if err != nil {
		return Race{}, err
	}
	if !out.has(user) {
		return Race{}, errNotYours
	}
	return out, nil
}

// List returns up to limit of the user's races, newest first, and the cursor of
// the next page ("" on the last). status "" means every status. Races whose
// time limit has passed are timed out first, so the statuses are the truth.
func (s *Service) List(ctx context.Context, user uuid.UUID, status, cursor string, limit int) ([]Race, string, error) {
	if err := s.timeOutOverdue(ctx, user); err != nil {
		return nil, "", err
	}
	q := store.New(s.pool)
	arg := store.ListRacesOfUserParams{UserID: user, Lim: int32(limit + 1)}
	if status != "" {
		arg.Status = &status
	}
	if cursor != "" {
		after, err := uuid.Parse(cursor)
		if err != nil {
			return nil, "", nil // a cursor this server never gave: nothing follows it
		}
		arg.After = &after
	}
	rows, err := q.ListRacesOfUser(ctx, arg)
	if err != nil {
		return nil, "", fmt.Errorf("list races: %w", err)
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		next = rows[limit-1].ID.String()
	}
	out := make([]Race, len(rows))
	for i, r := range rows {
		if out[i], err = load(ctx, s.pool, r); err != nil {
			return nil, "", err
		}
	}
	return out, next, nil
}

// timeOutOverdue closes the user's races whose time limit passed while nobody
// asked for them. Time-outs are otherwise applied when a race is read.
func (s *Service) timeOutOverdue(ctx context.Context, user uuid.UUID) error {
	now := s.now()
	overdue, err := store.New(s.pool).ListOverdueRaces(ctx, store.ListOverdueRacesParams{Now: &now, UserID: user})
	if err != nil {
		return fmt.Errorf("list overdue races: %w", err)
	}
	for _, id := range overdue {
		if _, err := s.timeOut(ctx, id); err != nil {
			return fmt.Errorf("time out race: %w", err)
		}
	}
	return nil
}

// timeOut closes a race whose time limit has passed (finished_at = the limit).
func (s *Service) timeOut(ctx context.Context, id uuid.UUID) (store.Race, error) {
	var out store.Race
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		r, err := q.GetRaceForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if out = r; r.Status != "in_progress" {
			return nil
		}
		if out, err = q.CloseRace(ctx, store.CloseRaceParams{ID: id, Status: "timed_out", FinishedAt: r.TimeLimitAt}); err != nil {
			return err
		}
		return releaseTeam(ctx, tx, r.TeamID, "finished")
	})
	return out, err
}

func releaseTeam(ctx context.Context, tx pgx.Tx, teamID *uuid.UUID, status string) error {
	if teamID == nil {
		return nil
	}
	q := teamstore.New(tx)
	if err := q.SetTeamStatus(ctx, teamstore.SetTeamStatusParams{ID: *teamID, Status: status}); err != nil {
		return err
	}
	return q.ResetReady(ctx, *teamID)
}

// leader locks the race and checks user may start or abandon it.
func leader(ctx context.Context, tx pgx.Tx, id, user uuid.UUID) (store.Race, *teams.Team, error) {
	r, err := store.New(tx).GetRaceForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, nil, errNotFound
	} else if err != nil {
		return r, nil, err
	}
	if r.TeamID == nil {
		if r.CreatedBy != user {
			return r, nil, errNotYours
		}
		return r, nil, nil
	}
	t, err := lockTeam(ctx, tx, *r.TeamID)
	if err != nil {
		return r, nil, err
	}
	switch {
	case !t.Has(user):
		return r, nil, errNotYours
	case t.Captain() != user:
		return r, nil, errLeader
	}
	return r, &t, nil
}

// Fix is the caller's position at start.
type Fix struct {
	geo.Point
	AccuracyM float64
}

// Start stamps started_at and puts the race in progress. It fails with 409
// already_started, members_not_ready, map_unavailable or outside_start_area.
func (s *Service) Start(ctx context.Context, id, user uuid.UUID, fix Fix, key *uuid.UUID) (Race, error) {
	if rid, ok := teams.Idempotent(ctx, s.pool, user, key, "startRace"); ok && rid == id {
		return s.Get(ctx, id, user)
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		r, team, err := leader(ctx, tx, id, user)
		if err != nil {
			return err
		}
		if r.Status != "lobby" {
			return httpx.E(http.StatusConflict, "already_started", "this race is "+r.Status)
		}
		row, rl, err := version(ctx, q, r.MapID, r.MapVersion)
		if err != nil {
			return err
		}
		now := s.now().UTC()
		if err := unavailable(row); err != nil {
			return err
		}
		if !maps.OpenNow(row.Document, now) {
			return httpx.E(http.StatusConflict, "map_unavailable", "this map is outside its opening hours")
		}
		if st := rl.Start; st != nil && !rl.Rules.AllowRemoteStart {
			c := geo.Circle(st.Location, or(st.RadiusM, 75), fix.Point, fix.AccuracyM,
				or(rl.Rules.Verification.Factor, 0.5), or(rl.Rules.Verification.MaxSlack, 40))
			if !c.Inside {
				return httpx.E(http.StatusConflict, "outside_start_area",
					fmt.Sprintf("you are %.0f m from the start; get within %.0f m", c.DistanceM, c.EffectiveRadiusM))
			}
		}
		if team != nil {
			if len(team.Members) < or(rl.Rules.Team.MinSize, 1) {
				return httpx.E(http.StatusConflict, "members_not_ready", fmt.Sprintf("this map needs at least %d team members", or(rl.Rules.Team.MinSize, 1)))
			}
			for _, m := range team.Members {
				if !m.Ready || m.ReadyBundleSha256 == nil || *m.ReadyBundleSha256 != *row.BundleSha256 {
					return httpx.E(http.StatusConflict, "members_not_ready", m.DisplayName+" has not downloaded this version yet")
				}
				if err := q.AddParticipant(ctx, store.AddParticipantParams{RaceID: id, UserID: m.UserID}); err != nil {
					return err
				}
			}
			if err := teamstore.New(tx).SetTeamStatus(ctx, teamstore.SetTeamStatusParams{ID: team.ID, Status: "racing"}); err != nil {
				return err
			}
		}
		limit := now.Add(time.Duration(rl.Rules.Scoring.TimeLimitSeconds) * time.Second)
		if _, err := q.StartRace(ctx, store.StartRaceParams{ID: id, StartedAt: &now, TimeLimitAt: &limit}); err != nil {
			return err
		}
		if err := q.MarkAllSeen(ctx, store.MarkAllSeenParams{RaceID: id, LastSeenAt: &now}); err != nil {
			return err
		}
		// The racers are fixed from here on; sync folds their events into this state.
		racers, err := q.ListParticipants(ctx, id)
		if err != nil {
			return err
		}
		users := make([]string, len(racers))
		for i, u := range racers {
			users[i] = u.String()
		}
		eng, err := engine.New(row.Document, users)
		if err != nil {
			return err
		}
		state, err := json.Marshal(eng.State)
		if err != nil {
			return err
		}
		if err := q.SetState(ctx, store.SetStateParams{ID: id, State: state}); err != nil {
			return err
		}
		return teams.Remember(ctx, tx, user, key, "startRace", id)
	})
	if err != nil {
		return Race{}, err
	}
	return s.Get(ctx, id, user)
}

// Abandon gives up a race in the lobby or in progress; the team returns to the
// lobby. Abandoning twice is a no-op; a finished race cannot be abandoned.
func (s *Service) Abandon(ctx context.Context, id, user uuid.UUID) (Race, error) {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		r, _, err := leader(ctx, tx, id, user)
		if err != nil {
			return err
		}
		switch r.Status {
		case "abandoned":
			return nil
		case "finished", "timed_out":
			return httpx.E(http.StatusConflict, "race_closed", "this race is already "+r.Status)
		}
		now := s.now().UTC()
		if _, err := store.New(tx).CloseRace(ctx, store.CloseRaceParams{ID: id, Status: "abandoned", FinishedAt: &now}); err != nil {
			return err
		}
		return releaseTeam(ctx, tx, r.TeamID, "lobby")
	})
	if err != nil {
		return Race{}, err
	}
	return s.Get(ctx, id, user)
}
