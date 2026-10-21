// Package db provides the immutable migration sources shipped with the executable.
package db

import "embed"

//go:embed migrations/*.sql
var Migrations embed.FS
