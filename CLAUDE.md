# CLAUDE.md: CityRace monorepo rules

These rules apply to every human and AI contributor. When a rule here conflicts with a habit, the rule wins.
If a rule blocks you, propose a change to this file in its own PR; do not work around it.

## 1. What we are building

CityRace is an AR-ready urban race + tour game, piloting in New York City. V1 ships:
configurable linear / non-linear maps, asynchronous racing with leaderboards, teams with live pins,
Apple/Google sign-in, hybrid stop verification (forgiving geofence + "I'm Here" fallback + skill gate),
offline-first execution, a Web Admin map editor, and movement telemetry with configurable violation policies.

Future iterations (AR characters, highlight reels, anti-cheat engine, advanced challenges) are **designed for**
via optional schema hooks (`ar_anchor`, `video_triggers`, `FutureChallenge`) but **not built**. Do not implement
them without an approved milestone.

## 2. Repository layout

```
contracts/          SINGLE SOURCE OF TRUTH. api.yaml (OpenAPI 3.1), map-schema.json, realtime.json
  examples/         Generated bundle example, realtime message examples, invalid/ negative fixtures
backend/            Go 1.26+ API (chi, pgx, sqlc, PostGIS, WebSockets, S3)
web-admin/          React + TypeScript + Vite + MapLibre GL JS map authoring tool
ios/                Swift / SwiftUI app (CoreLocation, CoreMotion, MapKit, GRDB)
android/            Kotlin / Jetpack Compose app (FusedLocation, ActivityRecognition, Room, WorkManager)
docs/
  adr/              Architecture Decision Records (NNNN-title.md)
  architecture/     Blueprint and diagrams
  seed-maps/        Canonical seed maps (validated in CI)
  milestones.md     V1 PR plan and directory ownership
infra/local/        docker compose init scripts
scripts/            Repo tooling (contract validation, codegen)
archive/            Frozen legacy code. Never edit, never import.
```

Full target tree with every planned package: `docs/architecture/repo-blueprint.md`.

## 3. Contract-first rules (the most important section)

1. **Contracts change first, in their own PR.** Any new endpoint, field, enum value, WebSocket message or map
   option lands in `contracts/` *before* (or in a PR that contains only) the implementing code. Implementation
   PRs must not edit `contracts/` except to regenerate examples.
2. **Generated code is never hand-edited.** The Go server (router, typed models, validators) is generated
   from `api.yaml` by ogen into `backend/internal/api/gen/`; run `make codegen` after every contract change
   and commit the result (backend CI fails on stale code; ADR-0006). Handler tests also pass responses
   through `contracttest.AssertResponse`. Web-admin types are generated with `openapi-typescript`; mobile DTOs
   via `openapi-generator` (Swift / Kotlin) or hand-written with a contract test that round-trips
   `contracts/examples/*`.
3. **Versioning.**
   * `map-schema.json` carries `schema_version` (semver). Minor = additive optional fields/enum values only.
     Clients MUST ignore unknown properties in `extensions` and MUST play `fallback_challenge` for unknown
     challenge types. Major bumps need an ADR plus a migration for stored drafts and published versions.
   * REST is `/v1`. Additive changes only within v1: no removing or renaming fields, no tightening validation
     on requests, no new required request fields.
   * Realtime is subprotocol `cityrace.v1`. Unknown message `type`s are ignored by both sides.
4. **Every contract PR runs `make contracts`** (Redocly lint + JSON Schema validation of seeds, examples and
   negative fixtures). Add a negative fixture in `contracts/examples/invalid/` for every new constraint.
5. **Breaking change?** Write an ADR, get both developers' approval (CODEOWNERS enforces), then change.
6. Field naming: `snake_case` in all JSON. IDs: UUIDv7 for runtime entities; kebab-case slugs for map, stop
   and asset ids. Timestamps: RFC 3339 UTC. Distances in meters (`_m`), durations in seconds (`_seconds`),
   monotonic offsets in milliseconds (`_ms`).

## 4. Domain invariants (do not break these)

* **The server is authoritative** for scoring, team check-in rules, penalties and leaderboard eligibility.
  Clients compute the same things optimistically for offline UX and reconcile from `SyncResponse.race`.
* **Offline-first:** every player action is written to the local outbox first, then synced. The UI never
  blocks on the network after the race starts. Sync is idempotent by `event_id`.
* **Time:** `started_at` is server-stamped. Elapsed time comes from the device monotonic clock (`monotonic_ms`),
  not wall-clock. See ADR-0003.
* **Answers never ship in plaintext** to clients; bundles carry salted SHA-256 hashes. The normalisation
  function is defined once in `map-schema.json#/$defs/AnswerSpec` and has a reference implementation in
  `scripts/reference_impl.py`. Go, Swift, Kotlin and TS implementations must pass the shared vectors in
  `contracts/examples/answer-normalization-vectors.json`.
* **Published map versions are immutable.** Races pin `(map_id, map_version)`. Leaderboards are per version.
* **Realtime is best-effort.** Never put a durable fact only on the WebSocket.
* **Privacy:** live pins are shared only with teammates during an active race; breadcrumbs are retained per
  `rules.telemetry.retain_days`; account deletion anonymises leaderboard rows.

## 5. Language conventions

### Go (`/backend`)
* Go 1.26+, modules at `backend/go.mod` (module `github.com/doyley2000/cityrace/backend`).
* Layout: `cmd/api` (main), `internal/<domain>` (auth, maps, bundles, teams, races, sync, scoring,
  leaderboard, realtime, media, movement), `internal/platform/<infra>` (db, s3, config, httpx, logging).
  No `pkg/` unless something is genuinely imported by another module.
* HTTP: chi middleware in front of the ogen-generated router. Implement operations as methods on
  `server.Handler` (it embeds `gen.UnimplementedHandler`); domain logic lives in `internal/<domain>` and
  handlers stay thin. Contract tests (§3.2) are mandatory for every endpoint, including one error response.
* DB: `pgx/v5` + `sqlc`. SQL lives in `internal/<domain>/queries.sql`; migrations in `backend/db/migrations`
  using `goose` (sequential, never edit a merged migration). Geography columns use `geography(Point,4326)`.
* Errors: wrap with `fmt.Errorf("...: %w", err)`; map to RFC 9457 problems in one place (`httpx`). Never leak
  internal errors to clients.
* Context first argument everywhere; no goroutines without a cancel path; `log/slog` JSON logs with
  `request_id`, `user_id`, `race_id`.
* Lint: `gofmt`, `go vet`, `golangci-lint` (config in `backend/.golangci.yml`).
* Tests: table-driven; integration tests against the real `cityrace_test` Postgres from docker compose
  (no DB mocks for queries). Pure logic (scoring, geofence math, team rules, normalisation) must be
  100% unit-tested without I/O.

### TypeScript / React (`/web-admin`)
* Vite + React 18 + TypeScript `strict`. TanStack Query for server state; no global store unless needed.
* API types generated from `api.yaml` into `src/api/generated/` (never edited).
* Map editing with MapLibre GL JS; geofence circles rendered as GeoJSON polygons (turf.js `circle`).
* Map documents are validated client-side with Ajv against `contracts/map-schema.json` (imported directly).
* ESLint + Prettier; Vitest + Testing Library; Playwright for one happy-path authoring E2E.

### Swift (`/ios`)
* Swift 6 language mode, SwiftUI, iOS 17+ minimum. Swift Concurrency (`async/await`, actors); no Combine
  in new code. Observation (`@Observable`) for view models.
* Persistence: **GRDB** (SQLite) for bundle cache and outbox (chosen over SwiftData for explicit
  migrations, WAL and background-safe writes; ADR-0002).
* Modules via Swift Package in `ios/Packages/`: `CityRaceAPI` (generated client), `RaceEngine` (pure
  Swift, no UIKit: scoring, geofence, team rule, normalisation; shared test vectors), `OfflineStore`,
  `LocationKit` (CoreLocation + CoreMotion wrappers behind protocols for testing).
* SwiftLint + swift-format. XCTest / Swift Testing for `RaceEngine` and `OfflineStore`; UI tests only
  for sign-in stub and start-race flow.

### Kotlin (`/android`)
* Kotlin 2.x, Jetpack Compose, minSdk 26, Gradle Kotlin DSL with version catalog
  (`gradle/libs.versions.toml`). Coroutines + Flow; Hilt for DI.
* Persistence: Room (bundle cache + outbox), WorkManager for sync with network constraint + backoff.
* Modules: `:app`, `:core:api` (generated client), `:core:race-engine` (pure Kotlin/JVM, mirrors iOS
  `RaceEngine`, same test vectors), `:core:offline`, `:core:location` (FusedLocationProvider +
  ActivityRecognition behind interfaces).
* ktlint + Android Lint. JUnit5 for JVM modules; Robolectric only where Android APIs are unavoidable.

## 6. Testing rules

| Area | Must have | Command |
|---|---|---|
| Contracts | Lint + schema validation + negative fixtures | `make contracts` |
| Backend | Unit tests for pure logic, integration tests per endpoint (happy + 1 failure) | `make up && make backend-test` |
| Web Admin | Typecheck, unit tests for editor reducers, 1 E2E | `make web-test` |
| iOS | `RaceEngine` + `OfflineStore` tests, shared vectors | `make ios-test` |
| Android | `race-engine` + `offline` tests, shared vectors | `make android-test` |

* **Shared vectors** in `contracts/examples/` (answer normalisation, geofence edge cases, scoring scenarios)
  are the cross-platform truth. A behaviour change means updating the vector file first (a contract PR).
* Bug fix = failing test first.
* Re-run only failing tests while iterating; run the full component suite before requesting review.
* No test may depend on real Apple/Google/S3: use `AUTH_DEV_LOGIN_ENABLED` and MinIO.

## 7. Two-person PR workflow

* Trunk: `master` (protected). Branches: `<initials>/<milestone-id>-<slug>`, e.g. `cd/B4-race-lifecycle`.
* **Each milestone PR owns a set of directories** (see `docs/milestones.md`). Do not edit files owned by an
  open PR of the other developer; coordinate in the PR instead.
* PRs stay small: target < 600 changed lines excluding generated code. Squash-merge.
* Every PR: description with milestone id, contract impact, test evidence (template enforces).
* One reviewer required; two for `contracts/`, `docs/adr/`, `CLAUDE.md`.
* Migrations: one developer owns `backend/db/migrations` numbering per day; rebase and renumber before merge
  if a conflict appears. Never merge two migrations with the same number.
* Feature flags over long-lived branches.

## 8. Commands

```bash
make help                 # list everything
cp .env.example .env
make up                   # Postgres/PostGIS :5432, MinIO :9000 (console :9001), buckets created
make contracts            # lint + validate contracts (needs node 22 + python3 + jsonschema)
python3 scripts/gen_vectors.py   # regenerate shared test vectors after changing reference_impl.py
make backend-test         # after B1
make codegen              # regenerate Go server code after editing contracts/api.yaml
make backend-run          # API on :8080 (after B1)
make web-test             # after W1
make down / make reset    # stop / stop and delete volumes
```

## 9. Security & secrets

* Never commit secrets, signing keys, `google-services.json`, `GoogleService-Info.plist`, or API keys.
  Map SDK keys are restricted by bundle id / package + SHA-1 and injected at build time.
* JWT: EdDSA (Ed25519), 15 min access tokens, rotating refresh tokens with reuse detection.
* Validate Apple/Google ID tokens against provider JWKS (cache with TTL), check `aud`, `iss`, `exp`, `nonce`.
* Presigned URLs: PUT limited by content-length and checksum; GET expiry <= 24 h.
* Rate-limit auth, sync and ticket endpoints per user and IP.

## 10. Guidance for AI assistants

* Read the relevant contract before writing code that touches an API, a map field or a socket message.
* If a task needs a contract change, stop and propose the contract diff first.
* Stay inside the directories owned by the milestone you were asked to implement.
* Do not add dependencies without saying why in the PR description.
* Prefer boring, well-known libraries. Do not build future-iteration features.
