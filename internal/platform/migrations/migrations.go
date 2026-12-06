package migrations

import "embed"

// FS contains versioned PostgreSQL schema migrations.
//
//go:embed *.sql
var FS embed.FS
