# ADR-0006: Generating the Go server from the OpenAPI 3.1 contract

Status: Proposed (B1) · Date: 2026-12-03

## Context
ADR-0001 called for Go server code generated from `contracts/api.yaml`. In B1 we tested the candidates
against our real contract (OpenAPI 3.1, with `MapDefinition` referencing the external JSON Schema 2020-12
`map-schema.json`):

| Generator | Result |
|---|---|
| oapi-codegen v2.4 | Fails: OpenAPI 3.0 only (`exclusiveMaximum` as a number, `type: [x, "null"]`). |
| oapi-codegen v2.9 | Parses 3.1, but fails on `$defs` refs inside the external map schema. |
| ogen v1.27 (bundled spec, map schema inlined) | Generates, but skips the 5 map-carrying operations (sum types with duplicate names, complex defaults). |
| **ogen v1.27, map document opaque** | **All 41 operations generated, none skipped.** |

## Decision
* **ogen v1.27.0**, pinned as a Go `tool` dependency in `backend/go.mod` (requires Go 1.26, so the backend
  module targets Go 1.26).
* `backend/tools/specprep` copies `api.yaml` to `backend/internal/api/openapi.codegen.yaml`, replacing
  `components.schemas.MapDefinition` with an opaque JSON object. That is the only change, and specprep fails
  if any other external `$ref` remains.
* ogen generates `backend/internal/api/gen/` (router, typed request/response structs, validators, a
  `Handler` interface, `UnimplementedHandler`). Strict mode: `ogen.yml` does not ignore unsupported
  features, so a contract change ogen cannot model fails generation instead of silently dropping an endpoint.
* Map documents are validated against `contracts/map-schema.json` by `internal/mapdef` (B3), the same
  JSON Schema the Web Admin and CI use.
* `internal/contracttest.AssertResponse` (libopenapi-validator, reads the full 3.1 contract including the
  map schema) stays as a second check in handler tests, since ogen does not verify every response keyword.
* Regenerate with `make codegen`. CI (`backend.yml`) regenerates and fails if the result differs from what
  is committed. Generated files are committed so reviews show API changes and builds need no generator.
* Errors from the generated layer (decode, validation, security) are rendered as RFC 9457 problems by
  `server.errorHandler`. Unbuilt operations return 501 `not_implemented`.

## Consequences
* A contract change PR must include the regenerated code, or backend CI fails.
* Handlers get compile-time types for every endpoint; the map document is `map[string]jx.Raw` in Go and
  is decoded by `mapdef`.
* If ogen later supports the full map schema, drop specprep's replacement and regenerate; no contract change.
