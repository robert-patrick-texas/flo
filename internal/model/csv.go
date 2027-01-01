package model

// CSVColumns has the columns of each CSV file that flo reads and writes, in order. The first ones, up to
// CSVNeeded, must be there; a file can leave out any other. contract/csv.md explains them, and a test keeps
// the two equal. The importer, the export and flogen all use this list.
var CSVColumns = map[string][]string{
	"sites":             {"code", "name", "region", "kind", "latitude", "longitude", "behind"},
	"routers":           {"name", "address", "site", "location", "position", "interfaces_from"},
	"interfaces":        {"router", "name", "index", "description", "speed", "role", "class", "addresses", "measured", "only_sites"},
	"circuits":          {"name", "router", "interface", "rate_in", "rate_out", "carrier", "backup", "internet"},
	"ranges":            {"prefix", "site", "scope", "class", "organization", "function", "tags", "overrule", "expires", "reason"},
	"organizations":     {"code", "name", "parent"},
	"labels":            {"label", "range"},
	"published-servers": {"application", "protocol", "public_address", "public_port", "server_address", "server_port", "site"},
	"servers":           {"server", "address", "protocol", "ports", "public", "public_address", "public_port"},
	"connections":       {"name", "kind", "outside", "other_end", "ends_at", "use", "site", "ranges", "hides", "ports"},
	"hosts":             {"address", "name"},
	"as-data":           {"prefix", "as", "name"},
}

// CSVNeeded says how many of the first columns a file must have.
var CSVNeeded = map[string]int{"sites": 1, "routers": 3, "interfaces": 2, "circuits": 5, "ranges": 1, "organizations": 2, "labels": 2, "published-servers": 6, "servers": 2, "connections": 3, "hosts": 2, "as-data": 2}
