# V1 milestone plan: two developers, parallel PRs

Two developers: **Dev A (backend + web)** and **Dev B (mobile)**. Each lane owns directories, so PRs
in different lanes cannot conflict. The only shared directory is `contracts/`, which changes through
small, reviewed contract PRs (prefix **C**) that merge before the code that depends on them.

Rules:
* A PR may only touch the directories in its **Owns** column (plus `Makefile` target block and its own CI
  workflow file). Anything else means a separate PR.
* Every PR is < ~600 changed lines excluding generated code, and lands behind tests.
* "Needs" = must be merged first. Everything with the same wave number can run in parallel.
* Mobile lanes develop against the seed map and `contracts/examples/*` before the backend endpoint exists,
  using a local stub server (`I1`/`A1` include a Prism mock: `npx @stoplight/prism-cli mock contracts/api.yaml`).

Lane split is a suggestion: one developer can own iOS and Android, or each developer can own one
platform end-to-end. The ownership table still prevents conflicts.

## Wave 0: Phase 0 (this PR)
| ID | Title | Owns |
|---|---|---|
| P0 | Contracts, CLAUDE.md, ADRs, compose, milestone plan | everything at root, `contracts/`, `docs/`, `infra/local/`, `scripts/` |

## Wave 1: skeletons (fully parallel, no cross-lane deps)
| ID | Lane | Title | Owns | Needs |
|---|---|---|---|---|
| B1 | A | Go skeleton: `cmd/api`, config, slog, chi, healthz, ogen codegen + drift check, contract-test harness, goose, golangci, CI (sqlc lands with first queries in B2) | `backend/` (new), `.github/workflows/backend.yml` | P0 |
| W1 | A | Vite+React+TS skeleton, generated API types, Ajv map validator, router, CI | `web-admin/` (new), `.github/workflows/web-admin.yml` | P0 |
| I1 | B | Xcode project, SPM packages (`RaceEngine`, `OfflineStore`, `LocationKit`, `CityRaceAPI`), CI on macOS | `ios/` (new), `.github/workflows/ios.yml` | P0 |
| A1 | B | Gradle multi-module skeleton, version catalog, Hilt, Compose shell, CI | `android/` (new), `.github/workflows/android.yml` | P0 |
| C1 | A | Shared test vectors: answer normalisation, geofence edge cases | `contracts/examples/` | P0 |

## Wave 2: core domain
| ID | Lane | Title | Owns | Needs |
|---|---|---|---|---|
| B2 | A | Auth: Apple + Google ID token verification, Ed25519 JWT, refresh rotation, `/v1/auth/dev`, `/v1/me`, delete account | `backend/internal/auth/`, migration `0002_users` | B1 |
| B3 | A | Maps: `mapdef` validation (schema + semantic, mirrors `validate_contracts.py`), admin CRUD/drafts/ETag, publish/versions, asset uploads, bundle builder, seed loader | `backend/internal/{mapdef,maps,assets,bundles}/`, `backend/cmd/seed/`, migration `0003_maps` | B1, C1 |
| I2 | B | `RaceEngine` (Swift): linear/nonlinear progress, geofence w/ accuracy slack + dwell, answer hashing, scoring; passes C1 vectors | `ios/Packages/RaceEngine/` | I1, C1 |
| A2 | B | `:core:race-engine` (Kotlin): same as I2, same vectors | `android/core/race-engine/` | A1, C1 |
| W2 | A | Admin auth (Google sign-in to JWT), map list, create/archive | `web-admin/src/{auth,features/maps}/` | W1 (+B2 for live; mock until then) |

## Wave 3: race loop
| ID | Lane | Title | Owns | Needs |
|---|---|---|---|---|
| B4 | A | Teams (invite codes, ready w/ bundle hash) + race lifecycle (create/start/abandon/get) | `backend/internal/{teams,races}/`, migration `0004_teams_races` | B2, B3 |
| B5 | A | Sync ingest: idempotent events, `engine` + `scoring` re-derivation, team check-in rules, reconcile response; C2 scoring scenarios | `backend/internal/{sync,engine,scoring}/`, migration `0005_events` | B4, C2 |
| C2 | A | Shared scoring/team-rule scenarios file | `contracts/examples/scoring-scenarios.json` | C1 |
| I3 | B | `OfflineStore` (GRDB): bundle download + sha256 verify, asset cache, outbox, sync worker | `ios/Packages/OfflineStore/` | I2 |
| A3 | B | `:core:offline` (Room + WorkManager): same as I3 | `android/core/offline/` | A2 |
| W3 | A | Map editor canvas: MapLibre, pin drop/drag, geofence circle + polygon draw, linear/nonlinear toggle, route ordering | `web-admin/src/features/editor/canvas/` | W2 |

## Wave 4: player experience
| ID | Lane | Title | Owns | Needs |
|---|---|---|---|---|
| I4 | B | iOS sign-in (Apple/Google), catalogue, team lobby (create/join/QR/universal link), download + ready, start | `ios/CityRace/Features/{Auth,Catalogue,Lobby}/` | I3 (+B2/B4 live) |
| A4 | B | Android equivalent of I4 | `android/app/src/.../feature/{auth,catalogue,lobby}/` | A3 |
| I5 | B | iOS race screen: map (MapKit), stop cards, audio player, challenges (question/photo/clue), I'm Here, hints/skip, `LocationKit` breadcrumbs + CoreMotion | `ios/CityRace/Features/Race/`, `ios/Packages/LocationKit/` | I4 |
| A5 | B | Android equivalent of I5 (Maps SDK or MapLibre, FusedLocation, ActivityRecognition) | `android/app/src/.../feature/race/`, `android/core/location/` | A4 |
| W4 | A | Stop content editor (cards, audio upload, challenge editor incl. answers + hints), rules panel (team, movement, scoring) | `web-admin/src/features/editor/{stop,rules}/`, `web-admin/src/features/assets/` | W3, B3 |
| B6 | A | Media uploads + movement policy evaluation (warn/penalty/disqualify) from telemetry | `backend/internal/{media,movement}/`, migration `0006_telemetry` | B5 |

## Wave 5: social + ship
| ID | Lane | Title | Owns | Needs |
|---|---|---|---|---|
| B7 | A | Leaderboards (per version, solo/team, periods, around_me), race result + splits | `backend/internal/leaderboard/`, migration `0007_leaderboard` | B5 |
| B8 | A | Realtime hub: tickets, WS `cityrace.v1`, presence, pin fan-out, `team.*` notifications from sync | `backend/internal/realtime/` | B5 |
| W5 | A | Validate + publish flow, version history, retire/make current | `web-admin/src/features/maps/publish/` | W4 |
| I6 | B | iOS live teammate pins (WS client), leaderboard + results screens, movement warnings | `ios/CityRace/Features/{Team,Leaderboard}/` | I5, B7, B8 |
| A6 | B | Android equivalent of I6 | `android/app/src/.../feature/{team,leaderboard}/` | A5, B7, B8 |
| B9 | A | Deploy: Fly.io `ewr` (or Cloud Run), R2 bucket, secrets, migrations on release, staging env | `infra/deploy/`, `.github/workflows/deploy.yml` | B7, B8 |

## Pilot readiness (after Wave 5)
* NYC field test of the seed map on both platforms (GPS drift log review, subway offline test on the
  4/5/6 between Grand Central and 59 St).
* Tune default geofence radii and dwell from field data (a map content change, no code).

## Critical path
`P0 → B1 → B3 → B4 → B5 → B8 → I6/A6`. Mobile lanes are never blocked on the backend before Wave 4
because they build against contracts, the seed map and the Prism mock.

## Migration numbering
Backend migrations are numbered in the table above to avoid collisions. If an unplanned migration is
needed, take the next free number and announce it in the PR title (`[migration 0008]`).
