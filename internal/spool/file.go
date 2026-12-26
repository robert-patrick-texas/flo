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
		return h, fmt.Errorf("it needs format %d and this flod knows %d: install the newer release again", h.Needs, format)
	}
	return h, nil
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

// nextFrame cuts the first frame off data. ok is false at the end, and where a frame is cut short or damaged.
func nextFrame(data []byte) (kind, records int, payload, rest []byte, ok bool) {
	if len(data) < frameSize {
		return 0, 0, nil, data, false
	}
	size := int64(binary.LittleEndian.Uint32(data[8:]))
	if size > int64(len(data)-frameSize) {
		return 0, 0, nil, data, false
	}
	payload = data[frameSize : frameSize+size]
	if crc32.Update(crc32.Checksum(data[:12], checksum), checksum, payload) != binary.LittleEndian.Uint32(data[12:]) {
		return 0, 0, nil, data, false
	}
	return int(binary.LittleEndian.Uint32(data)), int(binary.LittleEndian.Uint32(data[4:])), payload, data[frameSize+size:], true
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

func openName(number uint64) string { return fmt.Sprintf("%020d.open", number) }

// Batch is what one file holds. It is the same each time that it is read.
type Batch struct {
	Number    uint64
	Collector uint16
	Flows     []model.Flow
	Health    []model.Health
}

// read reads a sealed batch and flushes it to disk first: what the database gets, a power loss must not take from the
// spool, or the same number would later stand for other flows.
func (e entry) read(dir string) (*Batch, error) {
	f, err := os.Open(filepath.Join(dir, e.name()))
	if errors.Is(err, fs.ErrNotExist) { // a person removed it: waiting would stop the delivery for good
		return new(Batch), damaged{e, 0, errors.New("the file is gone")}
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if err := errors.Join(f.Sync(), syncDir(dir)); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	b, err := decodeBatch(data, e.records)
	if err != nil {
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
	words := map[string]string{}
	for data = data[headSize:]; len(data) > 0; {
		kind, n, payload, rest, ok := nextFrame(data)
		if !ok {
			return b, errors.New("a part of it is damaged")
		}
		data = rest
		switch kind {
		case kindFlows:
			b.Flows, err = decodeFlows(payload, n, words, b.Flows)
		case kindHealth:
			var health model.Health
			err = json.Unmarshal(payload, &health)
			b.Health = append(b.Health, health)
		} // another kind comes from a newer flod, which has set needs if it matters
		if err != nil {
			return b, err
		}
	}
	if len(b.Flows) != records {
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
	return fmt.Sprintf("%s in the spool cannot be read whole: %v. %d of its %d flows are lost", d.name(), d.err, d.records-d.read, d.records)
}

// recoverOpen seals the batch that flod was filling when it ended. It keeps every whole frame, and cuts off what comes
// after the last one. A file without a frame goes away.
func recoverOpen(dir, name string) (e entry, ok bool, err error) {
	path := filepath.Join(dir, name)
	data, err := os.ReadFile(path)
	if err != nil {
		return e, false, err
	}
	if _, err := fmt.Sscanf(name, "%d.open", &e.number); err != nil || len(data) <= headSize {
		return e, false, os.Remove(path)
	}
	e.first, e.bytes = time.Now(), int64(len(data))
	if h, err := readHead(bytes.NewReader(data)); err == nil { // else it is sealed as it is, and its delivery says what is wrong
		e.first, e.bytes = time.UnixMilli(h.First), headSize
		for rest := data[headSize:]; ; {
			kind, n, _, after, whole := nextFrame(rest)
			if !whole {
				break
			}
			if kind == kindFlows {
				e.records += n
			}
			e.bytes += int64(len(rest) - len(after))
			rest = after
		}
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
