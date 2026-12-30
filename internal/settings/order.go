package settings

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// order is how a list is sorted: by a value, and where that is the same by the ID.
type order struct {
	name string // as the contract says it, such as -name. "" is the usual order of the list
	by   string // SQL of the value
	key  string // the same as text, for the cursor
	down bool
}

// natural is SQL that sorts a text as the pages do in the browser (contract/postgres/0457_order.sql).
func natural(text string) string { return "(" + text + ") COLLATE flo_natural" }

// inTurn is SQL that sorts words in an order of their own, such as that of the names that the pages give them.
func inTurn(column string, words ...string) string {
	return "array_position(ARRAY['" + strings.Join(words, "', '") + "'], " + column + ")"
}

// longest is how much of a text without a limit is sorted by. The cursor holds it, and a cursor has a limit in the contract.
const longest = "500"

func (t *Set[In, Out]) sorted(name string) (order, error) {
	if name == "" {
		return order{by: "(" + t.order + `) COLLATE "C"`, key: t.order}, nil
	}
	column, down := strings.CutPrefix(name, "-")
	by, ok := t.sorts[column]
	if !ok {
		return order{}, apitypes.Invalid("This list cannot be sorted by that column.", "Choose another one, or leave out order.")
	}
	return order{name: name, by: by, key: "(" + by + ")::text", down: down}, nil
}

// clause puts what is not known last, whichever way it goes.
func (o order) clause(id string) string {
	if o.down {
		return " ORDER BY " + o.by + " DESC NULLS LAST, " + id
	}
	return " ORDER BY " + o.by + ", " + id
}

// after is a condition: what comes after the row of a cursor. PostgreSQL reads @key as the type of the value.
func (o order) after(id string, last place) (string, pgx.NamedArgs) {
	condition := "((%[1]s, %[2]s) > (@key, @after::bigint) OR %[1]s IS NULL)"
	switch {
	case o.name == "": // the usual order has no unknown value
		condition = "(%s, %s) > (@key, @after::bigint)"
	case last.Key == nil:
		condition = "%s IS NULL AND %s > @after::bigint"
	case o.down:
		condition = "(%[1]s < @key OR %[1]s = @key AND %[2]s > @after::bigint OR %[1]s IS NULL)"
	}
	return " AND " + fmt.Sprintf(condition, o.by, id), pgx.NamedArgs{"key": last.Key, "after": last.ID}
}

// place is what a cursor holds: the last row of a page, so that rows that come and go move no other row. The rows are counted once, for
// the first page.
type place struct {
	Key   *string `json:"key"` // the value that it is sorted by. nil: not known
	ID    int64   `json:"id"`
	Order string  `json:"order,omitempty"`
	Total int64   `json:"total"`
}

func (p place) cursor() string {
	raw, _ := json.Marshal(p) // texts and numbers
	return base64.RawURLEncoding.EncodeToString(raw)
}

// readPlace refuses a cursor of another order.
func readPlace(text string, o order) (place, error) {
	var p place
	raw, err := base64.RawURLEncoding.DecodeString(text)
	if err == nil && strings.HasPrefix(string(raw), "[") {
		p, err = olderPlace(raw)
	} else if err == nil {
		err = json.Unmarshal(raw, &p)
	}
	if err != nil || p.Order != o.name || p.ID == 0 {
		return p, apitypes.BadCursor()
	}
	return p, nil
}

// olderPlace reads the cursor of a page that was open while flo was updated: a value and an ID.
func olderPlace(raw []byte) (place, error) {
	var parts [2]string
	if err := json.Unmarshal(raw, &parts); err != nil {
		return place{}, err
	}
	id, err := strconv.ParseInt(parts[1], 10, 64)
	return place{Key: &parts[0], ID: id, Total: notCounted}, err
}

const notCounted = -1

// madeUp says whether PostgreSQL could not read the value of a cursor: flo did not write it.
func madeUp(err error) bool {
	pg, ok := errors.AsType[*pgconn.PgError](err)
	return ok && strings.HasPrefix(pg.Code, "22") // data_exception
}
