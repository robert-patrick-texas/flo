package demo

import (
	"context"
	"testing"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"
)

func textOf(t testing.TB, p *chpool.Pool, sql string) (out string) {
	t.Helper()
	var n proto.ColStr
	must(t, p.Do(t.Context(), ch.Query{Body: sql, Result: proto.Results{{Name: "n", Data: &n}}, OnResult: func(context.Context, proto.Block) error {
		for i := range n.Rows() {
			out += n.Row(i)
		}
		return nil
	}}))
	return out
}
