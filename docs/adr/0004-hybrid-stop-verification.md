# ADR-0004: Hybrid stop verification (unlock + skill gate)

Status: Proposed (Phase 0) · Date: 2026-12-02

## Context
Midtown GPS error commonly reaches 30 to 80 m between tall buildings, and indoors (Grand Central) is worse.
Strict geofences frustrate players; loose ones invite cheating.

## Decision
Two separate steps per stop:

1. **Unlock** (proves presence, forgiving):
   * Geofence: effective radius = `radius_m` + min(`horizontal_accuracy` × `accuracy_slack_factor`,
     `max_accuracy_slack_m`), held for `dwell_seconds`. Polygon geofences for large plazas/parks.
   * Manual "I'm Here": offered only if the best fix in the last `lookback_seconds` is within
     `max_distance_m`; optional evidence photo; optional `manual_checkin_penalty_seconds`. Logged with the
     fix for audit.
   * Team rule (`all_active_members` / `any_member` / `quorum`) evaluated server-side from synced unlock
     events plus live-pin proximity.
2. **Complete** (proves engagement, the fun part): `question` (multiple choice / free text / numeric),
   `photo`, or `clue_deduction`. Wrong answers cost `wrong_answer_penalty_seconds`; hints cost
   `hint_penalty_seconds`; skipping costs `skip_penalty_seconds` (max `max_skips`).

Observation questions are written so they need the location to answer (e.g. count the clock faces),
which makes the skill gate double as soft presence verification.

## Consequences
* The NYC pilot map defaults to 60 to 75 m radii.
* Future challenge types plug in via the `FutureChallenge` envelope with a mandatory V1 `fallback_challenge`.
