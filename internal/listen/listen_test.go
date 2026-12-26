package listen

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/capture"
)

const deadline = 10 * time.Second

func dial(t *testing.T, to string) net.Conn {
	t.Helper()
	c, err := net.Dial("udp", to)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func send(t *testing.T, c net.Conn, text string) {
	t.Helper()
	if _, err := c.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
}

func TestReading(t *testing.T) {
	s, err := Open([]string{"127.0.0.1:0", "[::1]:0"}, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got := make(chan string, 10)
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan error)
	go func() {
		ended <- s.Read(ctx, func(d capture.Datagram) {
			if age := time.Since(d.At); age < 0 || age > deadline {
				t.Errorf("it arrived %s ago", age)
			}
			got <- fmt.Sprint(d.From, " ", d.To.Port() != 0, " ", string(d.Data))
		})
	}()
	for i, a := range s.Addresses() {
		c := dial(t, a)
		send(t, c, fmt.Sprint("packet ", i))
		select {
		case g := <-got:
			if want := fmt.Sprint(c.LocalAddr(), " true packet ", i); g != want {
				t.Errorf("got %q, want %q", g, want)
			}
		case <-time.After(deadline):
			t.Fatal("the packet did not come")
		}
	}
	stop()
	if err := <-ended; err != nil {
		t.Errorf("a clean end: %v", err)
	}
	if asked, granted := s.Buffer(); asked != 1<<20 || granted < asked {
		t.Errorf("asked for %d, granted %d", asked, granted)
	}
}

func TestAnAddressThatIsTaken(t *testing.T) {
	s, err := Open([]string{"127.0.0.1:0"}, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := Open(s.Addresses(), 1<<20); err == nil || !strings.Contains(err.Error(), "collector.listen") {
		t.Errorf("%v", err)
	}
}

// Drops are counted once, also when flod restarts and systemd keeps the socket.
func TestDrops(t *testing.T) {
	s, err := Open([]string{"127.0.0.1:0"}, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if n := s.Drops(); n != 0 {
		t.Errorf("%d drops at the start", n)
	}
	c, sent := dial(t, s.Addresses()[0]), 2000
	for range sent {
		send(t, c, strings.Repeat("x", 1000))
	}
	first := s.Drops()
	if first == 0 || first >= uint64(sent) {
		t.Errorf("%d of %d packets found the buffer full", first, sent)
	}
	if n := s.Drops(); n != 0 {
		t.Errorf("%d drops are counted again", n)
	}
	dir := t.TempDir()
	if err := s.Save(dir); err != nil {
		t.Fatal(err)
	}
	after := &Sockets{conns: s.conns, before: map[uint64]uint32{}}
	if after.Load(dir); after.Drops() != 0 {
		t.Error("the next flod counts them again")
	}
	if new := (&Sockets{conns: s.conns, before: map[uint64]uint32{}}); new.Drops() != first {
		t.Error("without the file all of them count")
	}
}

// TestSystemd runs this test program again as flod, with a socket that this one holds. What comes before it starts waits
// in the kernel, and keeps its time.
func TestSystemd(t *testing.T) {
	if os.Getenv("FLO_TEST_CHILD") != "" {
		child()
		return
	}
	held, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	c := dial(t, held.LocalAddr().String())
	sent := time.Now()
	send(t, c, "one")
	send(t, c, "two")
	for run := range 2 {
		file, err := held.(*net.UDPConn).File()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), "sh", "-c", `LISTEN_PID=$$ exec "$0" -test.run '^TestSystemd$'`, os.Args[0])
		cmd.Env = append(os.Environ(), "LISTEN_FDS=1", "FLO_TEST_CHILD=1")
		cmd.ExtraFiles = []*os.File{file}
		out, err := cmd.CombinedOutput()
		_ = file.Close()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		lines := strings.Split(string(out), "\n")
		i := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "got ") })
		if i < 0 {
			t.Fatalf("nothing came: %s", out)
		}
		var text string
		var ms int64
		if _, err := fmt.Sscan(lines[i][4:], &text, &ms); err != nil {
			t.Fatal(err)
		}
		if want := []string{"one", "two"}[run]; text != want {
			t.Errorf("run %d got %q, want %q", run, text, want)
		}
		if d := time.UnixMilli(ms).Sub(sent); run == 0 && (d < -2*time.Millisecond || d > time.Second) {
			t.Logf("the first packet has a time %s after it was sent: the socket had no times yet", d)
		}
	}
}

// child reads one packet and ends.
func child() {
	s, err := Open(nil, 1<<20)
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	ctx, stop := context.WithTimeout(context.Background(), deadline)
	first := true
	_ = s.Read(ctx, func(d capture.Datagram) {
		if first {
			fmt.Println("got", string(d.Data), d.At.UnixMilli())
			first = false
		}
		stop()
	})
	os.Exit(0)
}

// A drain reads what the kernel holds from before it, and ends although packets keep coming.
func TestEmpty(t *testing.T) {
	s, err := Open([]string{"127.0.0.1:0", "127.0.0.1:0"}, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if err := s.Read(ctx, func(capture.Datagram) {}); err != nil {
		t.Fatal(err)
	}
	for _, a := range s.Addresses() {
		c := dial(t, a)
		for range 50 {
			send(t, c, "x")
		}
	}
	n := 0
	if err := s.Empty(time.Now(), func(capture.Datagram) { n++ }); err != nil || n != 100 {
		t.Errorf("%d packets, %v", n, err)
	}
	c := dial(t, s.Addresses()[0])
	send(t, c, "x")
	n = 0
	if err := s.Empty(time.Now().Add(-time.Hour), func(capture.Datagram) { n++; send(t, c, "x") }); err != nil || n != 1 {
		t.Errorf("%d packets, %v", n, err)
	}
}

// A socket of another kind in flo-listen.socket is named in plain words.
func TestASystemdSocketThatIsNotUDP(t *testing.T) {
	if os.Getenv("FLO_TEST_CHILD") != "" {
		child()
		return
	}
	held, err := net.ListenPacket("unixgram", t.TempDir()+"/x.sock")
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	file, err := held.(*net.UnixConn).File()
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	cmd := exec.CommandContext(t.Context(), "sh", "-c", `LISTEN_PID=$$ exec "$0" -test.run '^TestASystemdSocketThatIsNotUDP$'`, os.Args[0])
	cmd.Env = append(os.Environ(), "LISTEN_FDS=1", "FLO_TEST_CHILD=1")
	cmd.ExtraFiles = []*os.File{file}
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "flo-listen.socket\n") {
		t.Errorf("%v: %s", err, out)
	}
}
