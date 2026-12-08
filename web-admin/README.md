# CityRace Web Admin

Map authoring tool: Vite + React 18 + TypeScript (strict), TanStack Query, React Router.

```bash
make up && make backend-run   # API on :8080
make web-dev                  # http://localhost:5173 (proxies /v1 and /healthz to the API)
make web-test                 # typecheck, lint, unit tests
make web-e2e                  # the authoring happy path in a real browser (Playwright)
```

- `src/api/generated/` is generated from `contracts/api.yaml` (`npm run gen:api`, also run by
  `make codegen`). Never edit it; CI fails when it is stale.
- `src/api/client.ts` is the typed client (openapi-fetch).
- `src/lib/schema.ts` validates map documents with Ajv against `contracts/map-schema.json`, imported
  directly. Its tests use the same seed maps and negative fixtures as `make contracts`.
- `e2e/authoring.spec.ts` is the one end-to-end test: sign in, create a map, add a stop, set the rules,
  save, publish. By default the API is faked in the browser (`e2e/fake-api.ts`), so it needs no
  backend. `E2E_API=real npm run e2e` runs the same test against the API on :8080; each such run
  leaves one `e2e-…` map behind. `E2E_CHROMIUM=/path/to/chrome` uses a browser that is already
  installed.
- Set `VITE_API_BASE_URL` to point a build at a deployed API.
- The map editor uses OpenFreeMap's free vector style by default (no key). Set `VITE_MAP_STYLE_URL` to
  any MapLibre style URL to change it.
