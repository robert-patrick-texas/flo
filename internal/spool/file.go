package spool

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// A batch is one file: a head, and then frames. A frame has a checksum, and is written in one call. While it is filled
// the file is "<number>.open". When it is full its name becomes "<number>-<flows>-<ms>.batch", with the time when its
// first flow came, and nothing in it changes any more. So the names alone say what waits.

const (
	magic = "flospool"
	// format is what this program writes. needs is the oldest format that a program must know to read the file: it goes
	// up only when an older program would read something wrong, and then one release later than format, so that the
	// release before can always read what this one leaves.
	format = 1
	needs  = 1

	headSize  = 32
	frameSize = 16

	kindFlows  = 1
	kindHealth = 2
	kindLists  = 3 // the range numbers that are lists of providers, before the first flows that may have them
)

var checksum = crc32.MakeTable(crc32.Castagnoli)

type head struct {
	Magic         [8]byte
	Format, Needs uint16
	Collector     uint16
	_             uint16
	Number        uint64
	First         int64 // when the first flow came, in ms
}

func (h head) bytes() []byte {
	b, _ := binary.Append(nil, binary.LittleEndian, h) // every field has a fixed size
	return b
}

func readHead(r io.Reader) (h head, err error) {
	b := make([]byte, headSize)
	if _, err := io.ReadFull(r, b); err != nil {
		return h, errors.New("it has no head")
	}
	_, _ = binary.Decode(b, binary.LittleEndian, &h) // b has the size of h
	switch {
	case string(h.Magic[:]) != magic:
		return h, errors.New("it is not a file of the spool")
	case h.Needs > format:
		return h, newer{h.Needs}
	}
	return h, nil
}

// newer says that this flod is too old for a batch. The batch waits: passed over, its flows would be lost, because no
// table takes a batch after a later one.
type newer struct{ needs uint16 }

func (n newer) Error() string {
	return fmt.Sprintf("it needs format %d and this flod knows %d: install the newer release again", n.needs, format)
}

// frame puts the head of a frame before its payload.
func frame(kind, records int, payload []byte) []byte {
	b := make([]byte, frameSize, frameSize+len(payload))
	binary.LittleEndian.PutUint32(b[0:], uint32(kind))
	binary.LittleEndian.PutUint32(b[4:], uint32(records))
	binary.LittleEndian.PutUint32(b[8:], uint32(len(payload)))
	b = append(b, payload...)
	binary.LittleEndian.PutUint32(b[12:], crc32.Update(crc32.Checksum(b[:12], checksum), checksum, payload))
	return b
}

// part is a whole frame of a file, or a damaged piece of it.
type part struct {
	kind, records int // kind is 0 for a damaged piece. Then records is what the head of its frame says, if that can be so
	payload       []byte
	bytes         int
	cut           bool // it is the beginning of a frame at the end of the file: flod was killed while it wrote
}

// nextPart gives the first part of data. After damage it looks for the next whole frame: one bad byte must not take
// the flows behind it. The search takes 2 seconds in a file of 22 MB, with damage in a Put of 100,000 flows.
func nextPart(data []byte) part {
	if p, ok := wholeFrame(data); ok {
		return p
	}
	bad := part{bytes: len(data)}
	for i := 1; i < len(data); i++ {
		if _, ok := wholeFrame(data[i:]); ok {
			bad.bytes = i
			break
		}
	}
	kind, records, size, ok := frameHead(data)
	if bad.bytes == len(data) {
		bad.cut = len(data) < frameSize || (ok && size > len(data))
	}
	if ok && kind == kindFlows && size == bad.bytes {
		bad.records = min(records, maxPut)
	}
	return bad
}

// frameHead gives what the head of a frame says, with the size of the whole frame.
func frameHead(data []byte) (kind, records, size int, ok bool) {
	if len(data) < frameSize {
		return 0, 0, 0, false
	}
	kind, records = int(binary.LittleEndian.Uint32(data)), int(binary.LittleEndian.Uint32(data[4:]))
	return kind, records, frameSize + int(binary.LittleEndian.Uint32(data[8:])), kind > 0 && kind < 256
}

func wholeFrame(data []byte) (p part, ok bool) {
	kind, records, size, ok := frameHead(data)
	if !ok || size > len(data) {
		return p, false
	}
	payload := data[frameSize:size]
	if crc32.Update(crc32.Checksum(data[:12], checksum), checksum, payload) != binary.LittleEndian.Uint32(data[12:]) {
		return p, false
	}
	return part{kind: kind, records: records, payload: payload, bytes: size}, true
}

// entry is one sealed batch.
type entry struct {
	number  uint64
	records int
	first   time.Time
	bytes   int64
}

func (e entry) name() string {
	return fmt.Sprintf("%020d-%08d-%014d.batch", e.number, e.records, e.first.UnixMilli())
}

func parseName(name string) (e entry, ok bool) {
	var ms int64
	if _, err := fmt.Sscanf(name, "%d-%d-%d.batch", &e.number, &e.records, &ms); err != nil {
		return e, false
	}
	e.first = time.UnixMilli(ms)
	return e, e.name() == name
}

// collector reads which collector wrote a batch, and gives other when nothing says so.
func (e entry) collector(dir string, other uint16) uint16 {
	f, err := os.Open(filepath.Join(dir, e.name()))
	if err != nil {
		return other
	}
	defer f.Close()
	h, err := readHead(f)
	if err != nil {
		return other
	}
	return h.Collector
}

func openName(number uint64) string { return fmt.Sprintf("%020d.open", number) }

// Batch is what one file holds. It is the same each time that it is read.
type Batch struct {
	Number    uint64
	Collector uint16
	Flows     []model.Flow
	Lists     []uint32 // the range numbers that were lists of providers when the flows arrived
	Health    []model.Health
}

// read reads a sealed batch and flushes it to disk first: what the database gets, a power loss must not take from the
// spool, or the same number would later stand for other flows.
func (e entry) read(dir string, flush func(*os.File) error) (*Batch, error) {
	f, err := os.Open(filepath.Join(dir, e.name()))
	if errors.Is(err, fs.ErrNotExist) { // a person removed it: waiting would stop the delivery for good
		return new(Batch), damaged{e, 0, errors.New("the file is gone")}
	}
	if err != nil {
		return nil, fmt.Errorf("%w: let the user of flod read this file, or move it away to go on without its flows", err)
	}
	defer f.Close()
	if err := errors.Join(flush(f), syncDir(dir)); err != nil {
		return nil, err
	}
	data, unread := io.ReadAll(f)
	b, err := decodeBatch(data, e.records)
	switch {
	case unread != nil: // a bad place on the disk: waiting would stop the delivery for good
		return b, damaged{e, len(b.Flows), unread}
	case errors.As(err, new(newer)):
		return nil, fmt.Errorf("%s in the spool cannot be read: %w", e.name(), err)
	case err != nil:
		return b, damaged{e, len(b.Flows), err}
	}
	return b, nil
}

// decodeBatch gives what can be read, also beside an error.
func decodeBatch(data []byte, records int) (*Batch, error) {
	b := new(Batch)
	h, err := readHead(bytes.NewReader(data))
	if err != nil {
		return b, err
	}
	b.Number, b.Collector, b.Flows = h.Number, h.Collector, make([]model.Flow, 0, min(records, len(data)))
	words, bad := map[string]string{}, 0
	for data = data[headSize:]; len(data) > 0; {
		p := nextPart(data)
		data = data[p.bytes:]
		switch p.kind {
		case 0:
			bad += p.bytes
		case kindFlows:
			b.Flows, err = decodeFlows(p.payload, p.records, words, b.Flows)
		case kindHealth:
			var health model.Health
			err = json.Unmarshal(p.payload, &health)
			b.Health = append(b.Health, health)
		case kindLists:
			var lists []uint32
			err = json.Unmarshal(p.payload, &lists)
			b.Lists = append(b.Lists, lists...)
		} // another kind comes from a newer flod, which has set needs if it matters
		if err != nil {
			return b, err
		}
	}
	if bad > 0 {
		return b, fmt.Errorf("%d bytes of it are damaged", bad)
	}
	if len(b.Flows) < records { // more, when recoverOpen could not count them
		return b, errors.New("its end is missing")
	}
	return b, nil
}

// damaged says that a batch cannot be read whole. No new try will change that.
type damaged struct {
	entry
	read int
	err  error
}

func (d damaged) Error() string {
	lost := fmt.Sprintf("%d of its %d flows are lost", d.records-d.read, d.records)
	if d.records <= d.read {
		lost = "What was there is lost: flows that nobody can count, measures, or which ranges are lists of providers"
	}
	return fmt.Sprintf("%s in the spool cannot be read whole: %v. %s", d.name(), d.err, lost)
}

// recoverOpen seals the batch that flod was filling when it ended. It cuts off a frame that was half written. Damage
// stays in the file and its flows count in the name, so that the delivery says what is lost. So does a file that cannot be
// read, with no flows in its name. A file without a frame goes away.
func recoverOpen(dir, name string) (e entry, ok bool, err error) {
	path := filepath.Join(dir, name)
	_, other := fmt.Sscanf(name, "%d.open", &e.number)
	data, err := os.ReadFile(path)
	if err != nil && other == nil {
		e.first = time.Now()
		return e, true, os.Rename(path, filepath.Join(dir, e.name()))
	}
	if other != nil || len(data) <= headSize {
		return e, false, os.Remove(path)
	}
	h, err := readHead(bytes.NewReader(data))
	if e.first = time.Now(); err == nil {
		e.first = time.UnixMilli(h.First)
	}
	e.bytes = headSize
	for rest := data[headSize:]; len(rest) > 0; {
		p := nextPart(rest)
		if p.cut && !errors.As(err, new(newer)) { // what a newer flod wrote stays as it is
			break
		}
		if p.kind == kindFlows || p.kind == 0 {
			e.records += p.records
		}
		e.bytes += int64(p.bytes)
		rest = rest[p.bytes:]
	}
	return e, true, errors.Join(os.Truncate(path, e.bytes), os.Rename(path, filepath.Join(dir, e.name())))
}

// syncDir makes the names of new files last through a power loss.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
