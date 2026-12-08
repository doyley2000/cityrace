// Package teams owns team lobbies: creation, invite codes, membership and
// readiness. A team belongs to one map; its captain creates and starts races
// (internal/races), which lock the lobby.
package teams

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/doyley2000/cityrace/backend/internal/platform/httpx"
	"github.com/doyley2000/cityrace/backend/internal/teams/store"
)

var (
	errNotFound  = httpx.E(http.StatusNotFound, "team_not_found", "")
	errNotMember = httpx.E(http.StatusForbidden, "not_a_member", "you are not in this team")
	errCaptain   = httpx.E(http.StatusForbidden, "captain_only", "only the team captain can do this")
	errLocked    = httpx.E(http.StatusConflict, "team_locked", "the team is not in the lobby")
)

// Team is a team with its members and open race.
type Team struct {
	store.Team
	Members      []store.ListMembersRow
	ActiveRaceID *uuid.UUID
}

// Captain returns the captain's user id.
func (t Team) Captain() uuid.UUID {
	for _, m := range t.Members {
		if m.Role == "captain" {
			return m.UserID
		}
	}
	return uuid.Nil
}

// Has reports whether user is a member.
func (t Team) Has(user uuid.UUID) bool {
	for _, m := range t.Members {
		if m.UserID == user {
			return true
		}
	}
	return false
}

type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// codeAlphabet is Crockford base32 without I, L, O, U (InviteCode in the contract).
const codeAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

func newCode() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = codeAlphabet[int(b[i])%len(codeAlphabet)] // 256 % 32 == 0: unbiased
	}
	return string(b)
}

// NormalizeCode upper-cases an invite code (codes are case-insensitive).
func NormalizeCode(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

// Load reads a team with members and open race using q (a pool or a tx).
func Load(ctx context.Context, db store.DBTX, t store.Team) (Team, error) {
	q := store.New(db)
	members, err := q.ListMembers(ctx, t.ID)
	if err != nil {
		return Team{}, fmt.Errorf("list members: %w", err)
	}
	out := Team{Team: t, Members: members}
	if r, err := q.OpenRaceForTeam(ctx, &t.ID); err == nil {
		out.ActiveRaceID = &r.ID
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Team{}, err
	}
	return out, nil
}

// Idempotent returns the resource a previous call with this key produced.
func Idempotent(ctx context.Context, db store.DBTX, user uuid.UUID, key *uuid.UUID, op string) (uuid.UUID, bool) {
	if key == nil {
		return uuid.Nil, false
	}
	id, err := store.New(db).GetIdempotent(ctx, store.GetIdempotentParams{UserID: user, Key: *key, Operation: op})
	return id, err == nil
}

// Remember records the resource produced under an Idempotency-Key.
func Remember(ctx context.Context, db store.DBTX, user uuid.UUID, key *uuid.UUID, op string, resource uuid.UUID) error {
	if key == nil {
		return nil
	}
	return store.New(db).PutIdempotent(ctx, store.PutIdempotentParams{UserID: user, Key: *key, Operation: op, ResourceID: resource})
}

// Create makes a lobby for the map's current version with user as captain.
func (s *Service) Create(ctx context.Context, user uuid.UUID, mapID, name string, key *uuid.UUID) (Team, error) {
	if id, ok := Idempotent(ctx, s.pool, user, key, "createTeam"); ok {
		return s.Get(ctx, id, user)
	}
	name = strings.TrimSpace(name)
	if len([]rune(name)) < 2 {
		return Team{}, httpx.E(http.StatusUnprocessableEntity, "invalid_name", "team name needs at least 2 characters")
	}
	var out Team
	for attempt := 0; ; attempt++ {
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			q := store.New(tx)
			cur, err := q.CurrentVersionRules(ctx, mapID)
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.E(http.StatusNotFound, "map_not_found", "no published map with that id")
			} else if err != nil {
				return err
			}
			if _, err := q.ActiveTeamForUser(ctx, store.ActiveTeamForUserParams{UserID: user, MapID: mapID}); err == nil {
				return httpx.E(http.StatusConflict, "already_in_team", "you are already in a team for this map")
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			t, err := q.CreateTeam(ctx, store.CreateTeamParams{
				ID: uuid.Must(uuid.NewV7()), MapID: mapID, Name: name, InviteCode: newCode(), MaxSize: maxSize(cur.TeamRules),
			})
			if err != nil {
				return err
			}
			if err := q.AddMember(ctx, store.AddMemberParams{TeamID: t.ID, UserID: user, Role: "captain"}); err != nil {
				return err
			}
			if err := Remember(ctx, tx, user, key, "createTeam", t.ID); err != nil {
				return err
			}
			out, err = Load(ctx, tx, t)
			return err
		})
		if isUnique(err) && attempt < 5 { // invite code collision: draw again
			continue
		}
		return out, err
	}
}

// maxSize reads rules.team.max_size (schema default 6).
func maxSize(teamRules []byte) int32 {
	var r struct {
		MaxSize *int32 `json:"max_size"`
	}
	if json.Unmarshal(teamRules, &r) == nil && r.MaxSize != nil {
		return *r.MaxSize
	}
	return 6
}

// Join adds user to the team with this invite code. Joining again is a no-op.
func (s *Service) Join(ctx context.Context, user uuid.UUID, code string) (Team, error) {
	var out Team
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		t, err := q.GetTeamByCodeForUpdate(ctx, NormalizeCode(code))
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && t.Status == "disbanded") {
			return httpx.E(http.StatusNotFound, "invite_not_found", "no team has that invite code")
		} else if err != nil {
			return err
		}
		cur, err := Load(ctx, tx, t)
		if err != nil {
			return err
		}
		if cur.Has(user) {
			out = cur
			return nil
		}
		switch {
		case t.Status != "lobby":
			return httpx.E(http.StatusConflict, "team_locked", "this team has already started racing")
		case len(cur.Members) >= int(t.MaxSize):
			return httpx.E(http.StatusConflict, "team_full", "this team is full")
		}
		if _, err := q.ActiveTeamForUser(ctx, store.ActiveTeamForUserParams{UserID: user, MapID: t.MapID}); err == nil {
			return httpx.E(http.StatusConflict, "already_in_team", "you are already in another team for this map")
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := q.AddMember(ctx, store.AddMemberParams{TeamID: t.ID, UserID: user, Role: "member"}); err != nil {
			return err
		}
		out, err = Load(ctx, tx, t)
		return err
	})
	return out, err
}

// Get returns the team if user is a member.
func (s *Service) Get(ctx context.Context, id, user uuid.UUID) (Team, error) {
	t, err := store.New(s.pool).GetTeam(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Team{}, errNotFound
	} else if err != nil {
		return Team{}, err
	}
	out, err := Load(ctx, s.pool, t)
	if err != nil {
		return Team{}, err
	}
	if !out.Has(user) {
		return Team{}, errNotMember
	}
	return out, nil
}

// update runs fn on the locked team (caller must be a member) and reloads it.
func (s *Service) update(ctx context.Context, id, user uuid.UUID, fn func(q *store.Queries, t Team) error) (Team, error) {
	var out Team
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.GetTeamForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		} else if err != nil {
			return err
		}
		t, err := Load(ctx, tx, row)
		if err != nil {
			return err
		}
		if !t.Has(user) {
			return errNotMember
		}
		if err := fn(q, t); err != nil {
			return err
		}
		if row, err = q.GetTeam(ctx, id); err != nil {
			return err
		}
		out, err = Load(ctx, tx, row)
		return err
	})
	return out, err
}

// RotateCode gives the team a new invite code (captain, lobby only).
func (s *Service) RotateCode(ctx context.Context, id, user uuid.UUID) (Team, error) {
	for attempt := 0; ; attempt++ {
		t, err := s.update(ctx, id, user, func(q *store.Queries, t Team) error {
			switch {
			case t.Captain() != user:
				return errCaptain
			case t.Status != "lobby":
				return errLocked
			}
			return q.SetInviteCode(ctx, store.SetInviteCodeParams{ID: id, InviteCode: newCode()})
		})
		if isUnique(err) && attempt < 5 {
			continue
		}
		return t, err
	}
}

// Remove takes target out of the team: anyone may leave, the captain may remove
// others. Lobby only. When the captain leaves, the longest-standing member
// becomes captain; the last member leaving disbands the team.
func (s *Service) Remove(ctx context.Context, id, user, target uuid.UUID) error {
	_, err := s.update(ctx, id, user, func(q *store.Queries, t Team) error {
		switch {
		case target != user && t.Captain() != user:
			return errCaptain
		case t.Status != "lobby":
			return errLocked
		}
		n, err := q.RemoveMember(ctx, store.RemoveMemberParams{TeamID: id, UserID: target})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.E(http.StatusNotFound, "member_not_found", "that user is not in this team")
		}
		var rest []store.ListMembersRow
		for _, m := range t.Members {
			if m.UserID != target {
				rest = append(rest, m)
			}
		}
		switch {
		case len(rest) == 0:
			return q.SetTeamStatus(ctx, store.SetTeamStatusParams{ID: id, Status: "disbanded"})
		case t.Captain() == target:
			return q.SetMemberRole(ctx, store.SetMemberRoleParams{TeamID: id, UserID: rest[0].UserID, Role: "captain"})
		}
		return nil
	})
	return err
}

// SetReady records that user has downloaded and verified the bundle. Marking
// ready needs the bundle_sha256 of the version the team will race: the open
// race's pinned version, or the map's current version before a race exists.
func (s *Service) SetReady(ctx context.Context, id, user uuid.UUID, ready bool, bundleSHA string) (Team, error) {
	return s.update(ctx, id, user, func(q *store.Queries, t Team) error {
		if t.Status != "lobby" {
			return errLocked
		}
		var sum *string
		if ready {
			want, err := expectedBundle(ctx, q, t)
			if err != nil {
				return err
			}
			if want != bundleSHA {
				return httpx.E(http.StatusConflict, "bundle_mismatch", "that is not the bundle this team will race; download it again")
			}
			sum = &bundleSHA
		}
		return q.SetMemberReady(ctx, store.SetMemberReadyParams{TeamID: id, UserID: user, Ready: ready, ReadyBundleSha256: sum})
	})
}

func expectedBundle(ctx context.Context, q *store.Queries, t Team) (string, error) {
	var sum *string
	if r, err := q.OpenRaceForTeam(ctx, &t.ID); err == nil {
		if sum, err = q.VersionBundleSHA(ctx, store.VersionBundleSHAParams{MapID: t.MapID, Version: r.MapVersion}); err != nil {
			return "", err
		}
	} else if errors.Is(err, pgx.ErrNoRows) {
		cur, err := q.CurrentVersionRules(ctx, t.MapID)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", httpx.E(http.StatusConflict, "map_unavailable", "this map has no current version")
		} else if err != nil {
			return "", err
		}
		sum = cur.BundleSha256
	} else {
		return "", err
	}
	if sum == nil {
		return "", httpx.E(http.StatusConflict, "map_unavailable", "this map version has no bundle")
	}
	return *sum, nil
}
