package settings

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/robert-patrick-texas/flo/contract"
)

// bound is what the contract allows a field.
type bound struct {
	MaxLength *int   `json:"maxLength"`
	Minimum   *int64 `json:"minimum"`
	Maximum   *int64 `json:"maximum"`
}

// bounds has the limits of each type of the contract, by its name and the name of the field. The contract is the one place
// that has them.
var bounds = sync.OnceValues(func() (map[string]map[string]bound, error) {
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]json.RawMessage `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(contract.OpenAPI, &doc); err != nil {
		return nil, fmt.Errorf("contract/openapi.json: %w", err)
	}
	all := map[string]map[string]bound{}
	for name, schema := range doc.Components.Schemas {
		all[name] = map[string]bound{}
		for field, raw := range schema.Properties {
			var b bound
			if json.Unmarshal(raw, &b) == nil { // a fraction as a limit belongs to no field that is checked here
				all[name][field] = b
			}
		}
	}
	return all, nil
})

// within checks the texts and the whole numbers of an input against the contract. The API checks each request too: here
// it holds for every other way to the same change. in points to a type of the contract.
func (m *mistakes) within(in any) error {
	all, err := bounds()
	if err != nil {
		return err
	}
	v := reflect.ValueOf(in).Elem()
	of := all[v.Type().Name()]
	for i := range v.NumField() {
		name, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("json"), ",")
		switch f, b := v.Field(i), of[name]; f.Kind() {
		case reflect.String:
			if n := utf8.RuneCountInString(f.String()); b.MaxLength != nil && n > *b.MaxLength {
				m.add(name, "has %d characters: %d at most", n, *b.MaxLength)
			}
			if !plain(f.String()) {
				m.add(name, badCharacter)
			}
		case reflect.Int64:
			if n := f.Int(); b.Minimum != nil && b.Maximum != nil && (n < *b.Minimum || n > *b.Maximum) {
				m.add(name, "is from %d to %d", *b.Minimum, *b.Maximum)
			}
		}
	}
	return m.problem()
}

// plain says that a text is one that people type and read, and PostgreSQL stores. The characters of the class Cf are not
// seen, or turn the direction of the text: with them, two names can look the same.
func plain(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' || unicode.Is(unicode.Cf, r) })
}

const badCharacter = "holds a control character, or one that nobody sees"
