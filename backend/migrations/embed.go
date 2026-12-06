// Package migrations embeds versioned SQL migrations for the compliance schema.
package migrations

import "embed"

// FS holds all *.sql migration files in backend/migrations/.
//
//go:embed *.sql
var FS embed.FS
