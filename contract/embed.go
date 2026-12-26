// Package contract carries the fixed files that the programs need: the database migrations, and the
// OpenAPI document that `make openapi` joins from contract/openapi/*.yaml.
package contract

import "embed"

//go:embed clickhouse/*.sql
var ClickHouse embed.FS

//go:embed postgres/*.sql
var Postgres embed.FS

//go:embed openapi.json
var OpenAPI []byte
