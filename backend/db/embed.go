// Package db embeds the goose SQL migrations so the API binary can migrate itself.
// Never edit a migration after it is merged; add a new one (see docs/milestones.md for numbering).
package db

import "embed"

// Migrations holds every file in migrations/.
//
//go:embed migrations/*.sql
var Migrations embed.FS
