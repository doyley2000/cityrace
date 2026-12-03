# ADR-0002: Offline-first race bundle and sync outbox

Status: Proposed (Phase 0) · Date: 2026-12-02

## Context
NYC subways, tunnels and urban canyons mean racers routinely lose connectivity for 5 to 20 minutes.
A race must be fully playable offline once started.

## Decision
* **Bundle:** `GET /v1/maps/{id}/versions/{v}/bundle` returns the bundle-form map document (answers
  salted+hashed, asset URIs presigned 24 h) and an asset manifest with sha256. Clients download and verify
  every `required_offline` asset before the team can mark ready (`PUT /teams/{id}/ready` carries
  `bundle_sha256`, so all teammates provably have the same content).
* **Local store:** iOS uses GRDB (SQLite, WAL); Android uses Room. Both store the bundle, assets on disk,
  and an **outbox** table of `RaceEvent`s, breadcrumbs and motion segments.
* **Outbox semantics:** append-only; each event has a client UUIDv7 `event_id`; a background worker
  (iOS `BGTaskScheduler` + foreground loop on connectivity change; Android WorkManager with network
  constraint) posts batches oldest-first to `POST /races/{id}/sync`. Accepted and duplicate ids are deleted;
  rejected ids are deleted and surfaced if user-visible.
* **Optimistic engine:** the on-device `RaceEngine` grades hashed answers, applies geofence and team rules
  using the last known teammate state, and computes provisional time. The server re-derives everything and
  returns `SyncResponse.race`; the client replaces its provisional state with it.
* **Photos:** client generates `media_id` at capture, references it in the `challenge_attempt` event, and
  uploads bytes separately (presigned PUT) when bandwidth allows. Photo challenges are not blocked on upload.

## Consequences
* Team check-in with `all_active_members` cannot be confirmed by a device that is offline and has not heard
  from teammates; the client shows "waiting for teammates" unless the members are within proximity on the
  last snapshot. A teammate offline beyond `active_member_timeout_seconds` drops out of the requirement.
* Hashed answers are brute-forceable for short/multiple-choice answers. Accepted for V1: the server re-grades
  `answer_text` on sync, and leaderboard integrity is a server concern (Iteration 3 hardens it).
