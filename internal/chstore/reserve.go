package chstore

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/chdb"
)

const reserveMB = 64

// makeRoom does a step that removes data. ClickHouse needs some free space for that too: on a full disk the reserve goes
// first, and the step gets a second try.
func (s *Store) makeRoom(ctx context.Context, db *chpool.Pool, step func() error) error {
	err := step()
	if !ch.IsErr(err, proto.ErrNotEnoughSpace) {
		return err
	}
	if gone := db.Do(ctx, ch.Query{Body: "TRUNCATE TABLE reserve"}); gone != nil {
		return errors.Join(err, gone)
	}
	if err = step(); ch.IsErr(err, proto.ErrNotEnoughSpace) {
		return fmt.Errorf("the disk of the flow database is full, and flo can remove nothing. Remove other files from it, or give it more space: %w", err)
	}
	return err
}

// keepReserve fills the reserve again. Call it only while the disk has space. It asks each time, because flo-worker can take the reserve too:
// ClickHouse knows its size without reading it, also right after a start.
func (s *Store) keepReserve(ctx context.Context, db *chpool.Pool) error {
	n, err := chdb.Number(ctx, db, "SELECT assumeNotNull(total_bytes) AS n FROM system.tables WHERE database = currentDatabase() AND name = 'reserve'")
	if err == nil && n == 0 {
		var filler proto.ColStr
		b := make([]byte, 1<<20)
		for range reserveMB {
			_, _ = rand.Read(b) // it never fails. Other bytes would be made smaller on the disk
			filler.AppendBytes(b)
		}
		in := proto.Input{{Name: "filler", Data: &filler}}
		err = db.Do(ctx, ch.Query{Body: in.Into("reserve"), Input: in})
	}
	if err != nil {
		return fmt.Errorf("flo cannot keep space for a full disk: %w", err)
	}
	return nil
}
