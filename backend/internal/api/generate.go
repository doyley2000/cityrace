// Package api holds the server code generated from contracts/api.yaml by ogen.
//
// Regenerate after any contract change with `make codegen` (or `go generate ./internal/api`).
// Never edit files under gen/ by hand; CI fails if they are stale.
package api

//go:generate go run ../../tools/specprep ../../../contracts/api.yaml openapi.codegen.yaml
//go:generate go tool ogen --config ogen.yml --target gen --package gen --clean openapi.codegen.yaml
