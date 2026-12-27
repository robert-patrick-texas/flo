package exporter

import (
	"os"
	"path/filepath"
	"testing"

	nf "github.com/netsampler/goflow2/v2/decoders/netflow"

	"github.com/robert-patrick-texas/flo/internal/decode"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Each limit on what one router can make flod remember. The numbers stand here again: whoever raises one should think of 500 routers.
func TestLimitsOfARouter(t *testing.T) {
	r := newRig(t)
	x := r.group.sorted()[0]
	x.mu.Lock()
	defer x.mu.Unlock()
	d := newDomain(1, decode.IPFIX, start)
	s := new(stream)
	for i := range uint32(10_000) {
		x.packet.Learned.Interfaces = []decode.Interface{{Index: i + 1, Name: "Te0/0/0"}}
		x.learn(d, start)
		x.event(d, start, model.EventBack, "again")
		d.stream(uint16(i), &decode.Header{Sequence: i * 100_000}, start).Last = start
		s.dig(hole{i * 10, i*10 + 5, start / minute})
	}
	for id := range uint16(3) {
		template := &decode.Template{Key: decode.Key{Version: decode.IPFIX, Domain: 1, ID: 256 + id}}
		for i := range uint16(120) {
			template.Fields = append(template.Fields, nf.Field{Type: 20_000 + id*200 + i, Length: 4})
		}
		x.decoder.Templates.Load([]*decode.Template{template})
	}
	for name, n := range map[string][2]int{
		"interfaces":        {len(x.interfaces), 4096},
		"news of them":      {len(x.news), 4096},
		"events":            {len(x.events), 200},
		"senders inside":    {len(d.Streams), 16},
		"missing packets":   {len(s.Holes), 64},
		"fields of no name": {len(x.state(d, 0).Unknown), 200},
	} {
		if n[0] != n[1] {
			t.Errorf("%s: %d are kept, want %d", name, n[0], n[1])
		}
	}
}

// A file that is too large is not read into memory. It has holes, so it takes no space.
func TestAStateFileThatIsTooLarge(t *testing.T) {
	path := filepath.Join(t.TempDir(), countersFile)
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := load(path, new(savedGroup)); err != nil {
		t.Errorf("a small one: %v", err)
	}
	if err := os.Truncate(path, 256<<20+1); err != nil {
		t.Fatal(err)
	}
	if err := load(path, new(savedGroup)); err == nil || err.Error() != path+" is too large to be right" {
		t.Errorf("a file of 256 MB: %v", err)
	}
}
