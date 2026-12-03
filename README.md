# CityRace

Part city race, part interactive tour guide. Racers (solo or teams on their own phones) navigate a city
completing stops that mix route strategy, observation and lightweight storytelling. Pilot: New York City.

**Status:** Phase 0, architecture and contracts. No application code yet.

| Start here | |
|---|---|
| Repo rules | [CLAUDE.md](CLAUDE.md) |
| Contracts | [contracts/](contracts/README.md): `api.yaml`, `map-schema.json`, `realtime.json` |
| Seed map | [docs/seed-maps/nyc-midtown-to-the-park.json](docs/seed-maps/nyc-midtown-to-the-park.json) |
| Architecture | [docs/architecture/repo-blueprint.md](docs/architecture/repo-blueprint.md), [ADRs](docs/adr/) |
| V1 plan | [docs/milestones.md](docs/milestones.md) |

## Local setup

```bash
cp .env.example .env
make up            # Postgres 16 + PostGIS on :5432, MinIO S3 on :9000 (console :9001)
make contracts     # requires node 22, python3, `pip install "jsonschema[format]"`
```

The 2016 Android prototype lives frozen in `archive/2016-android-prototype/`.
