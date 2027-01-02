package query

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"
)

// readAll reads the names of all parts, with the rows and the times of each. The list that the database keeps of its parts has all of it in one
// place. A user who may not read that list asks each table for its own parts: the answer is the same, and takes five times as long.
func (q *Querier) readAll(ctx context.Context, into proto.Results, each func(rows int) error) error {
	m := &q.memory // its turn is ours
	var said *ch.Exception
	err := q.run(ctx, q.lookSQL(m.asksEach), &args{}, into, each)
	if !m.asksEach && errors.As(err, &said) && said.IsCode(proto.ErrAccessDenied) {
		m.asksEach = true // until flo-api starts again, as it does after an update
		err = q.run(ctx, q.lookSQL(true), &args{}, into, each)
	}
	return err
}

func (q *Querier) lookSQL(asksEach bool) string {
	var all, names, timed []string
	for _, t := range slices.Sorted(maps.Keys(tables)) {
		times := "toUInt64(0) AS since, toUInt64(0) AS until"
		names = append(names, "'"+t+"'")
		if tables[t].byTime {
			times = "toUInt64(toUnixTimestamp(min(time))) AS since, toUInt64(toUnixTimestamp(max(time))) AS until"
			timed = append(timed, "'"+t+"'")
		}
		if asksEach {
			all = append(all, "SELECT '"+t+"' AS name, CAST(_part, 'String') AS part, count() AS n, "+times+" FROM "+t+" GROUP BY part")
		}
	}
	if !asksEach {
		// A part without rows stands in for one that was removed.
		all = []string{"SELECT p.table AS name, p.name AS part, p.rows AS n, toUInt64(if(p.table IN (" + strings.Join(timed, ", ") + "), toUnixTimestamp(p.min_time), 0)) AS since, toUInt64(if(p.table IN (" + strings.Join(timed, ", ") + "), toUnixTimestamp(p.max_time), 0)) AS until " +
			"FROM system.parts AS p WHERE p.database = currentDatabase() AND p.active AND p.rows > 0 AND p.table IN (" + strings.Join(names, ", ") + ")"}
	}
	// A new table counts its parts from 1 again. Its own number stands beside them, as a part without a time.
	all = append(all, "SELECT name, '"+tablePrefix+"' || toString(uuid), toUInt64(0), toUInt64(0), toUInt64(0) FROM system.tables WHERE database = currentDatabase()",
		// Parts of the records and of the summaries that went early: the oldest ones first. What comes late can fill such a part again. One
		// that is still to come went while the clock was ahead, and says nothing of the data of now.
		"SELECT '"+removedParts+"', CAST(table, 'String'), toUInt64(0), toUInt64(0), toUInt64(toUnixTimestamp(max(until))) FROM removed_part WHERE until <= "+strconv.FormatInt(q.o.Clock.Now().Add(24*time.Hour).Unix(), 10)+" GROUP BY table",
		"SELECT '"+halfDays+"', '', toUInt64(0), toUInt64(toUnixTimestamp(min(begin))), toUInt64(toUnixTimestamp(max(end))) FROM half_day GROUP BY day")
	return "SELECT name, part, n, since, until FROM (" + strings.Join(all, " UNION ALL ") + ") ORDER BY name, part SETTINGS max_threads = 1"
}
