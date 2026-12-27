package query

import (
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// For the tests in query_test, which use packages that import this one.
var Reader = reader

func ForTest(t *testing.T, s *model.Settings, change ...func(*Options)) *Querier {
	return querier(database(t), s, change...)
}
