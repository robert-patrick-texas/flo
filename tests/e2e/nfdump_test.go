//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/capture"
	"github.com/robert-patrick-texas/flo/internal/decode/wire"
)

// amount is what both programs count.
type amount struct {
	Flows, Packets, Bytes uint64
}

// TestPT11Nfdump is PT-11. The payloads of one capture file go to flod and to nfcapd. Both report the same flows, packets
// and bytes. FLO_CAPTURE names another file, such as one of a real router: it is only read, and nothing of it is printed
// but the sums.
func TestPT11Nfdump(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file, sent := os.Getenv("FLO_CAPTURE"), amount{}
	if file == "" {
		file = filepath.Join(dir, "made.pcap")
		sent = makeCapture(t, file)
	}
	copyFile(t, file, filepath.Join(dir, "capture.pcap"))
	flod := filepath.Join(dir, "flod")
	run(t, []string{"CGO_ENABLED=0"}, "go", "build", "-o", flod, "../../cmd/flod")

	var flo struct {
		amount
		Waited                  amount
		Skipped, Fragments, Cut int
	}
	if err := json.Unmarshal(run(t, nil, flod, "read", "-json", filepath.Join(dir, "capture.pcap")), &flo); err != nil {
		t.Fatal(err)
	}
	if sent.Flows > 0 && flo.amount != sent {
		t.Errorf("flod counts %+v, and the file has %+v", flo.amount, sent)
	}

	// The run has a tag of its own: another build can take away an image that has only the shared one.
	image := fmt.Sprintf("flo-nfdump:%d", os.Getpid())
	run(t, nil, "docker", "build", "--network", "host", "-q", "-t", "flo-nfdump:cache", "-t", image, "nfdump")
	t.Cleanup(func() { _ = exec.Command("docker", "rmi", image).Run() })
	out := run(t, nil, "docker", "run", "--rm", "--network", "none", "-v", dir+":/work:ro", image)
	var nfdump amount
	for name, into := range map[string]*uint64{"Flows": &nfdump.Flows, "Packets": &nfdump.Packets, "Bytes": &nfdump.Bytes} {
		m := regexp.MustCompile(`(?m)^` + name + `: +(\d+)`).FindSubmatch(out)
		if m == nil {
			t.Fatalf("nfdump gives no %s:\n%s", name, out)
		}
		if _, err := fmt.Sscan(string(m[1]), into); err != nil {
			t.Fatal(err)
		}
	}
	// A capture of a running router begins with flows whose template comes later. flod keeps them, and nfcapd does not.
	both := amount{flo.Flows - flo.Waited.Flows, flo.Packets - flo.Waited.Packets, flo.Bytes - flo.Waited.Bytes}
	if nfdump != both || both.Flows == 0 || (sent.Flows > 0 && flo.Waited.Flows == 0) {
		t.Fatalf("flod counts %+v, of which %+v came before their template, and nfdump %+v", flo.amount, flo.Waited, nfdump)
	}
	t.Logf("both count %+v. flod has %+v more, which came before their template. Left out of the file: %d not UDP, %d in pieces, %d cut", nfdump, flo.Waited, flo.Skipped, flo.Fragments, flo.Cut)
}

func run(t *testing.T, env []string, name string, args ...string) []byte {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), name, args...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.Output()
	if err != nil {
		text := ""
		if e, ok := err.(*exec.ExitError); ok {
			text = string(e.Stderr)
		}
		t.Fatalf("%s: %v\n%s", name, err, text)
	}
	return out
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	in, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

// makeCapture writes 200,000 records of 6 routers, half of them in IPFIX, and says what is in them. The templates come
// after the first packets, as in a capture of a router that runs.
func makeCapture(t *testing.T, path string) (sum amount) {
	t.Helper()
	const routers, packets, records, before = 6, 10_000, 20, 60 // packets before the templates
	random := rand.New(rand.NewPCG(1, 2))
	at := time.Unix(1_798_000_000, 0)
	var b []byte
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := capture.WriteHead(f); err != nil {
		t.Fatal(err)
	}
	var sequence [routers]uint32
	for i := range packets + routers {
		r := i % routers
		ipfix := r%2 == 1
		head := wire.Head{Uptime: 1_000_000, Time: uint32(at.Unix()), Sequence: sequence[r], Domain: uint32(r)}
		var body []byte
		if i < before || i >= before+routers {
			for range records {
				flow := wire.Flow{Src: netip.AddrFrom4([4]byte{198, 18, byte(random.Uint32()), byte(random.Uint32())}), Dst: netip.AddrFrom4([4]byte{203, 0, 113, byte(random.Uint32())}),
					NextHop: netip.MustParseAddr("192.0.2.1"), SrcPort: uint16(random.Uint32()), DstPort: 443, Protocol: 6, Flags: 0x1b, In: 1, Out: 2,
					Packets: 1 + random.Uint64N(9000), Start: at.UnixMilli() - 30_000, End: at.UnixMilli() - 1000}
				flow.Bytes = flow.Packets * (40 + random.Uint64N(1461)) // as a packet can have: flod lets data wait that says what cannot be
				sum.Flows, sum.Packets, sum.Bytes = sum.Flows+1, sum.Packets+flow.Packets, sum.Bytes+flow.Bytes
				boot := at.UnixMilli() - 1_000_000
				if ipfix {
					boot = 0
				}
				body = flow.Record(body, boot)
			}
		}
		var packet []byte
		switch {
		case ipfix && body == nil:
			packet = wire.IPFIX(head, wire.Set(2, wire.Template(256, wire.FlowIPFIX...)))
		case ipfix:
			packet, sequence[r] = wire.IPFIX(head, wire.Set(256, body)), sequence[r]+records
		case body == nil:
			packet, sequence[r] = wire.V9(head, wire.Set(0, wire.Template(256, wire.FlowV9...))), sequence[r]+1
		default:
			packet, sequence[r] = wire.V9(head, wire.Set(256, body)), sequence[r]+1
		}
		from := netip.AddrPortFrom(netip.AddrFrom4([4]byte{192, 0, 2, byte(10 + r)}), 5000)
		b = capture.Append(b[:0], capture.Datagram{At: at, From: from, To: netip.MustParseAddrPort("192.0.2.1:2055"), Data: packet})
		if _, err := f.Write(b); err != nil {
			t.Fatal(err)
		}
		at = at.Add(3 * time.Millisecond)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return sum
}
