package migrations

import "embed"

//go:embed 001_init.sql 002_add_user_role.sql 003_seed_users.sql
var FS embed.FS
