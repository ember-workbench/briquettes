package migrations

import "embed"

//go:embed sql/*.sql
var sources embed.FS
