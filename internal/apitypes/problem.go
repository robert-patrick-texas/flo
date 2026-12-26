package apitypes

import "net/http"

// The problems that more than one part of flo has. A problem that one part has alone stands there.

// Invalid is a request that is wrong in itself, whatever the settings are.
func Invalid(title, next string, fields ...FieldProblem) Problem {
	return Problem{Code: "invalid", Status: http.StatusBadRequest, Title: title, Next: next, Fields: fields}
}

// Mistakes names each field that is wrong. Without any it is nil.
func Mistakes(fields []FieldProblem) error {
	if len(fields) == 0 {
		return nil
	}
	return Invalid("The request has a mistake.", "Correct the fields that are named.", fields...)
}

// BadCursor is a page of a list that flo did not name.
func BadCursor() Problem {
	return Invalid("The cursor is not one that flo gave.", "Begin again at the first page.")
}

// NotPossible is a request that is well formed, and that flo cannot do as things are.
func NotPossible(title, next string) Problem {
	return Problem{Code: "not_possible", Status: http.StatusUnprocessableEntity, Title: title, Next: next}
}

// NotFound is a thing that is not there. word says what it is, such as label.
func NotFound(word string) Problem {
	return Problem{Code: "not_found", Status: http.StatusNotFound, Title: "There is no such " + word + ".", Next: "Look in the list. It may have been deleted."}
}

// HiddenRanges refuses a question about watched and threat ranges.
func HiddenRanges() Problem {
	return Problem{Code: "refused", Status: http.StatusForbidden, Title: "Your role does not see these ranges.", Next: "Ask an operator.", Role: AccountRoleOperator}
}
