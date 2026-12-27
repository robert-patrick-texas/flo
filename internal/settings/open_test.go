package settings

import (
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// TestAServerThatHangs answers first, and then says nothing any more, as on a disk that does not answer. A question then fails in seconds.
func TestAServerThatHangs(t *testing.T) {
	t.Parallel()
	c := testdb.EmptyPostgres(t).Config().ConnConfig
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var hangs atomic.Bool
	pass := func(to io.Writer, from io.Reader) {
		b := make([]byte, 1<<16)
		for {
			n, err := from.Read(b)
			if err != nil {
				return
			}
			if !hangs.Load() {
				_, _ = to.Write(b[:n])
			}
		}
	}
	go func() {
		for {
			one, err := l.Accept()
			if err != nil {
				return
			}
			network, address := pgconn.NetworkAddress(c.Host, c.Port)
			other, err := net.Dial(network, address)
			if err != nil {
				_ = one.Close()
				continue
			}
			go pass(other, one)
			go pass(one, other)
		}
	}()
	db, err := Open(t.Context(), "postgres://"+c.User+"@"+l.Addr().String()+"/"+c.Database+"?sslmode=disable", "flo-test")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(t.Context(), "SELECT 1"); err != nil { // a connection that was in use a moment ago is no better than others
		t.Fatal(err)
	}
	hangs.Store(true)
	begin := time.Now()
	if _, err := db.Exec(t.Context(), "SELECT 1"); err == nil {
		t.Error("a server that hangs gave an answer")
	}
	if took := time.Since(begin); took > 15*time.Second {
		t.Errorf("it took %v", took)
	}
}
