package settings

import (
	"encoding/json"
	"fmt"
	"path"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// schema is what the contract says of a type or a field, as far as within reads it.
type schema struct {
	Ref                 string `json:"$ref"`
	AllOf               []*schema
	Properties          map[string]*schema
	Items               *schema
	MaxItems, MaxLength *int
	Minimum, Maximum    *float64
}

type schemas map[string]*schema

// limits has the types of the contract, by name. The contract is the one place that has the limits.
var limits = sync.OnceValues(func() (schemas, error) {
	var doc struct{ Components struct{ Schemas schemas } }
	if err := json.Unmarshal(contract.OpenAPI, &doc); err != nil {
		return nil, fmt.Errorf("contract/openapi.json: %w", err)
	}
	return doc.Components.Schemas, nil
})

// follow gives the schema that s names. nil: the contract says nothing, as of the options of a panel.
func (all schemas) follow(s *schema) *schema {
	for s != nil && s.Ref != "" {
		s = all[path.Base(s.Ref)]
	}
	if s == nil {
		return new(schema)
	}
	return s
}

func (all schemas) field(s *schema, name string) *schema {
	s = all.follow(s)
	for _, part := range s.AllOf {
		if f := all.field(part, name); f != nil {
			return f
		}
	}
	return s.Properties[name]
}

// maxInput is how many bytes one thing has at most, as the body of a request: contract/README.md.
const maxInput = 1 << 20

// within checks an input against the limits of the contract, however deep a field is. The API checks each request too: here
// it holds for every other way to the same change. in points to a type of the contract.
func (m *mistakes) within(in any) error {
	all, err := limits()
	if err != nil {
		return err
	}
	v := reflect.ValueOf(in).Elem()
	m.hold(all, "", all[v.Type().Name()], v)
	if err := m.problem(); err != nil {
		return err
	}
	raw, err := json.Marshal(in)
	if err == nil && len(raw) > maxInput {
		err = apitypes.Invalid(fmt.Sprintf("This has %d bytes, and %d are allowed.", len(raw), maxInput), "Leave something out.")
	}
	return err
}

func (m *mistakes) hold(all schemas, at string, s *schema, v reflect.Value) {
	s = all.follow(s)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			m.hold(all, at, s, v.Elem())
		}
	case reflect.Struct:
		for i := range v.NumField() {
			name, more, _ := strings.Cut(v.Type().Field(i).Tag.Get("json"), ",")
			if name != "" && !(v.Field(i).IsZero() && strings.Contains(more, "omitempty")) { // else it was not given
				m.hold(all, strings.TrimPrefix(at+"."+name, "."), all.field(s, name), v.Field(i))
			}
		}
	case reflect.Slice:
		if s.MaxItems != nil && v.Len() > *s.MaxItems {
			m.add(at, "has %d entries: %d at most", v.Len(), *s.MaxItems)
			return
		}
		for i := range v.Len() {
			m.hold(all, at+"."+strconv.Itoa(i), s.Items, v.Index(i))
		}
	case reflect.Map:
		for _, key := range v.MapKeys() {
			m.hold(all, at, nil, key)
			m.hold(all, at, nil, v.MapIndex(key))
		}
	case reflect.String:
		if n := utf8.RuneCountInString(v.String()); s.MaxLength != nil && n > *s.MaxLength {
			m.add(at, "has %d characters: %d at most", n, *s.MaxLength)
		}
		if !plain(v.String()) {
			m.add(at, badCharacter)
		}
	case reflect.Int64:
		if n := float64(v.Int()); s.Minimum != nil && s.Maximum != nil && (n < *s.Minimum || n > *s.Maximum) {
			m.add(at, "is from %.0f to %.0f", *s.Minimum, *s.Maximum)
		}
	}
}

// plain says that a text is one that people type and read, and PostgreSQL stores. The characters of the class Cf are not
// seen, or turn the direction of the text: with them, two names can look the same.
func plain(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' || unicode.Is(unicode.Cf, r) })
}

// OneLine says that a name is plain, and has no line break and no tab.
func OneLine(name string) bool { return plain(name) && !strings.ContainsAny(name, "\n\t") }

const badCharacter = "holds a control character, or one that nobody sees"
