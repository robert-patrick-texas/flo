package api

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// The words for a request that does not fit the contract. The libraries that find a mistake speak of Go types and patterns. A
// person reads these on a form and on the command line.

// maxFields is how many mistakes an answer names.
const maxFields = 100

const wrongForm = "is not in the form that the contract asks for"

// mistaken names each field that does not fit the contract. The value itself is left out: it can be a password.
func mistaken(err error) error {
	var fields []apitypes.FieldProblem
	add := func(field, message string) {
		fields = append(fields, apitypes.FieldProblem{Field: field, Message: message})
	}
	var walk func(error, string)
	walk = func(err error, in string) {
		switch e := err.(type) {
		case openapi3.MultiError:
			for _, x := range e {
				walk(x, in)
			}
		case *openapi3filter.RequestError:
			if e.Parameter != nil {
				in = e.Parameter.Name
			}
			switch {
			case errors.Is(e.Err, openapi3filter.ErrInvalidRequired), errors.Is(e.Err, openapi3filter.ErrInvalidEmptyValue):
				add(in, "is missing")
			case e.Err != nil:
				walk(e.Err, in)
			case e.RequestBody != nil:
				add(in, "is not sent as JSON: set the header Content-Type to application/json")
			default:
				add(in, wrongForm)
			}
		case *openapi3.SchemaError:
			name := strings.Join(e.JSONPointer(), ".")
			switch {
			case name == "":
				name = in
			case in != "body":
				name = in + "." + name
			}
			if parts, ok := errors.AsType[openapi3.MultiError](e.Origin); ok && e.SchemaField == "allOf" { // they know the whole path of the field, and its limit
				walk(parts, in)
				return
			}
			add(name, inWords(e.SchemaField, e.Schema))
		default:
			add(in, wrongForm)
		}
	}
	walk(err, "body")
	return apitypes.Mistakes(fields[:min(len(fields), maxFields)])
}

// inWords says which rule of a field is broken.
func inWords(rule string, x *openapi3.Schema) string {
	switch {
	case rule == "required":
		return "is missing"
	case x == nil:
	case rule == "maxLength" && x.MaxLength != nil:
		return fmt.Sprintf("is longer than %d characters", *x.MaxLength)
	case rule == "minLength" && x.MinLength == 1:
		return "is empty"
	case rule == "minLength":
		return fmt.Sprintf("is shorter than %d characters", x.MinLength)
	case rule == "maxItems" && x.MaxItems != nil:
		return fmt.Sprintf("has more than %d entries", *x.MaxItems)
	case rule == "minItems":
		return fmt.Sprintf("has fewer than %d entries", x.MinItems)
	case rule == "maximum" && x.Max != nil:
		return fmt.Sprintf("is more than %.15g", *x.Max)
	case rule == "minimum" && x.Min != nil:
		return fmt.Sprintf("is less than %.15g", *x.Min)
	case rule == "enum":
		words := make([]string, len(x.Enum))
		for i, v := range x.Enum {
			words[i] = fmt.Sprint(v)
		}
		return "is not one of " + strings.Join(words, ", ")
	case x.Format == "date-time":
		return "is not a time such as 2026-12-26T15:00:00Z"
	case x.Format == "date":
		return "is not a date such as 2026-12-26"
	case rule == "type" && x.Type != nil:
		for kind, word := range map[string]string{"string": "text", "integer": "a whole number", "number": "a number", "boolean": "true or false", "array": "a list", "object": "a group of fields"} {
			if x.Type.Is(kind) {
				return "is not " + word
			}
		}
	}
	return wrongForm
}

// unread says why a body cannot be read into the type of the contract.
func unread(err error) error {
	x, ok := errors.AsType[*json.SemanticError](err)
	if !ok {
		return apitypes.Invalid("The request is not JSON that flo can read.", "Look for a comma, a quote or a bracket that is missing.")
	}
	field := strings.ReplaceAll(strings.TrimPrefix(string(x.JSONPointer), "/"), "/", ".")
	message := wrongForm
	if errors.Is(err, json.ErrUnknownName) {
		message = "is no field of this request. Look at how it is written, or leave it out"
	}
	return apitypes.Mistakes([]apitypes.FieldProblem{{Field: field, Message: message}})
}
