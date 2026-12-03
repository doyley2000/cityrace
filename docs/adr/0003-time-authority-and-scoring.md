# ADR-0003: Time authority and scoring

Status: Proposed (Phase 0) · Date: 2026-12-02

## Context
Asynchronous leaderboards compare elapsed times across racers who may finish offline. Device wall clocks can
be wrong or changed by the user.

## Decision
* `started_at` is stamped by the server on `POST /races/{id}/start` (start requires connectivity, which the
  bundle download already requires).
* Every event carries `monotonic_ms` since race start (iOS `ContinuousClock` / `mach_continuous_time`, Android
  `SystemClock.elapsedRealtime()`, both continue during sleep) plus `boot_id`.
* Server computes `finished_at = started_at + monotonic_ms(race_finished)`.
* Plausibility checks: monotonic delta vs wall-clock delta between consecutive syncs must agree within 2%
  + 60 s; a `boot_id` change mid-race falls back to device wall clock corrected by the skew measured at the
  last sync, and flags the race for review. Implausible events are rejected with `implausible_time`.
* `adjusted_elapsed = (finished_at - started_at) + Σ penalties − Σ bonuses`. Ties broken per
  `rules.scoring.leaderboard.tie_breaker`.
* For teams, the race finishes when the team satisfies the final stop (per team rule), timestamped by the
  earliest qualifying member event.

## Consequences
* A racer who reboots mid-race is still ranked but may be reviewed.
* Scoring logic lives in pure packages (`backend/internal/scoring`, `RaceEngine`, `:core:race-engine`) with a
  shared scenario file `contracts/examples/scoring-scenarios.json`.
