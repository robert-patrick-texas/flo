// Package contract carries the fixed files that the programs need: the database migrations, the built-in
// dashboards, and the OpenAPI document that `make openapi` joins from contract/openapi/*.yaml.
package contract

import (
	"bytes"
	"embed"
	"fmt"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

//go:embed clickhouse/*.sql
var ClickHouse embed.FS

//go:embed postgres/*.sql
var Postgres embed.FS

//go:embed openapi.json
var OpenAPI []byte

//go:embed dashboards.json
var dashboards []byte

// Boards are the dashboards that flo ships. flo-api writes BuiltIn to the table dashboard at each start, by its key.
// Templates have no row: GET /dashboard-templates gives them.
type Boards struct {
	BuiltIn   []apitypes.Template `json:"built_in"`
	Templates []apitypes.Template `json:"templates"`
}

// Dashboards reads contract/dashboards.json.
func Dashboards() (*Boards, error) {
	b := new(Boards)
	if err := apitypes.Read(bytes.NewReader(dashboards), b, true); err != nil {
		return nil, fmt.Errorf("contract/dashboards.json: %w", err)
	}
	return b, nil
}
