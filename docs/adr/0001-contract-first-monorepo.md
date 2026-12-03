# ADR-0001: Contract-first monorepo

Status: Proposed (Phase 0) · Date: 2026-12-02

## Context
Four clients (Go API, Web Admin, iOS, Android) are built by two developers in parallel. Drift between them
(field names, enum values, socket messages) is the main integration risk.

## Decision
* One GitHub monorepo. `contracts/` holds `api.yaml` (OpenAPI 3.1), `map-schema.json` (JSON Schema 2020-12)
  and `realtime.json` (JSON Schema per socket frame). They are the only source of truth.
* Contract changes merge first, in their own PR, reviewed by both developers.
* Code generation where tooling is mature (Go server stubs, TS types); hand-written mobile DTOs are allowed
  only with contract tests that decode `contracts/examples/*`.
* CI validates contracts on every PR touching them, including negative fixtures.
* The map document is one schema used in two forms (authoring and bundle) rather than two schemas, so
  the editor, server and clients cannot disagree about structure.

## Consequences
* Slightly slower to add a field (two PRs), much faster integration.
* `api.yaml` references `map-schema.json` via `$ref`; bundlers (Redocly) resolve it. Codegen for the map
  document uses the JSON Schema directly (quicktype / go-jsonschema) rather than the OpenAPI copy.
