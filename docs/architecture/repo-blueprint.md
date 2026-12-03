# Repository blueprint (target state at end of V1)

Directories marked *(Phase 0)* exist now. Everything else is created by the milestone PR in brackets
(see `docs/milestones.md`).

```
cityrace/
├── CLAUDE.md                          (Phase 0) repo rules for humans + AI
├── README.md                          (Phase 0)
├── Makefile                           (Phase 0) task runner; component targets filled by their PRs
├── docker-compose.yml                 (Phase 0) Postgres 16 + PostGIS 3.6, MinIO, bucket init
├── .env.example                       (Phase 0)
├── redocly.yaml, .redocly.lint-ignore.yaml   (Phase 0) OpenAPI lint config
├── .github/
│   ├── CODEOWNERS                     (Phase 0)
│   ├── pull_request_template.md       (Phase 0)
│   └── workflows/
│       ├── contracts.yml              (Phase 0) lint + validate contracts
│       ├── backend.yml                [B1]
│       ├── web-admin.yml              [W1]
│       ├── ios.yml                    [I1] macOS runner
│       └── android.yml                [A1]
│
├── contracts/                         (Phase 0) SINGLE SOURCE OF TRUTH
│   ├── README.md
│   ├── api.yaml                       OpenAPI 3.1
│   ├── map-schema.json                JSON Schema 2020-12, schema_version 1.0.0
│   ├── realtime.json                  WebSocket protocol cityrace.v1
│   └── examples/
│       ├── nyc-midtown-to-the-park.bundle.json   generated bundle form (hashed answers)
│       ├── realtime/*.json            valid socket frames
│       ├── invalid/*.json             negative fixtures (must fail)
│       ├── answer-normalization-vectors.json      [B3]
│       ├── geofence-vectors.json                  [B3]
│       └── scoring-scenarios.json                 [B5]
│
├── backend/                           [B1..B9]
│   ├── go.mod
│   ├── .golangci.yml
│   ├── sqlc.yaml
│   ├── cmd/
│   │   ├── api/main.go                HTTP + WS server
│   │   └── seed/main.go               loads docs/seed-maps into DB [B3]
│   ├── db/migrations/                 goose SQL migrations
│   └── internal/
│       ├── contracttest/              validates responses + routes against api.yaml [B1]
│       ├── server/                    router assembly [B1]
│       ├── platform/{config,db,s3,httpx,logging,clock}
│       ├── auth/                      Apple/Google verify, JWT, refresh rotation [B2]
│       ├── mapdef/                    schema + semantic validation, answer hashing [B3]
│       ├── maps/                      admin CRUD, drafts, publish, versions [B3]
│       ├── assets/                    presigned uploads [B3]
│       ├── bundles/                   bundle build + cache [B3]
│       ├── teams/                     lobby, invite codes [B4]
│       ├── races/                     lifecycle [B4]
│       ├── engine/                    PURE: progress, team rule, geofence, grading [B5]
│       ├── scoring/                   PURE: penalties, adjusted elapsed [B5]
│       ├── movement/                  PURE: rule evaluation over telemetry [B6]
│       ├── sync/                      batch ingest, idempotency, reconciliation [B5]
│       ├── media/                     race photo uploads [B6]
│       ├── leaderboard/               [B7]
│       └── realtime/                  WS hub, tickets, presence, fan-out [B8]
│
├── web-admin/                         [W1..W5]
│   ├── package.json, vite.config.ts, tsconfig.json
│   └── src/
│       ├── api/generated/             GENERATED
│       ├── api/client.ts
│       ├── auth/
│       ├── features/maps/             list, editor, publish, versions
│       ├── features/editor/           map canvas (MapLibre), stop panel, rules panel
│       ├── features/assets/           upload widget
│       └── lib/schema.ts              Ajv validator over contracts/map-schema.json
│
├── ios/                               [I1..I6]
│   ├── CityRace.xcodeproj
│   ├── CityRace/                      app target (SwiftUI screens)
│   └── Packages/
│       ├── CityRaceAPI/               generated client
│       ├── RaceEngine/                pure Swift, shared vectors
│       ├── OfflineStore/              GRDB bundle cache + outbox
│       └── LocationKit/               CoreLocation + CoreMotion adapters
│
├── android/                           [A1..A6]
│   ├── settings.gradle.kts, gradle/libs.versions.toml
│   ├── app/
│   └── core/{api,race-engine,offline,location}/
│
├── docs/
│   ├── adr/                           (Phase 0) 0001..0005
│   ├── architecture/repo-blueprint.md (Phase 0) this file
│   ├── milestones.md                  (Phase 0)
│   └── seed-maps/nyc-midtown-to-the-park.json   (Phase 0)
│
├── infra/
│   ├── local/                         (Phase 0) compose init scripts
│   └── deploy/                        [B9] fly.toml (region ewr) or Cloud Run service yaml
│
├── scripts/
│   └── validate_contracts.py          (Phase 0)
│
└── archive/2016-android-prototype/    (Phase 0) old Java prototype, frozen
```

## Runtime view

```
 iOS / Android app                         Web Admin (React)
 ┌──────────────────────────┐              ┌─────────────────────┐
 │ RaceEngine (pure)        │              │ Map editor (MapLibre)│
 │ OfflineStore: bundle +   │              └──────────┬──────────┘
 │   outbox (SQLite)        │                         │ REST /v1/admin/*
 │ LocationKit: GPS, motion │                         │
 └──────┬─────────┬─────────┘                         │
        │ REST    │ WSS cityrace.v1                   │
        ▼         ▼                                   ▼
 ┌─────────────────────────────────────────────────────────┐
 │ Go API (chi)  auth · maps · bundles · teams · races ·   │
 │               sync · scoring · movement · leaderboard · │
 │               realtime hub (in-memory pins)             │
 └──────┬───────────────────────────────┬──────────────────┘
        ▼                               ▼
  PostgreSQL 16 + PostGIS         S3 / R2 (MinIO locally)
  users, maps, versions, races,   assets/, media/, clips/
  events, penalties, breadcrumbs
```

V1 runs a single API instance (pins in memory). Scaling to N instances adds Postgres `LISTEN/NOTIFY`
fan-out (or Redis) behind the `realtime.Hub` interface; no contract change.
