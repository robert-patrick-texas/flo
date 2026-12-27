package spool

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	minute = 60_000 // ms
	// maxLosses is how many damaged batches a feed remembers. The measures of a minute can come long after its flows: those of
	// the minute in which flod stopped come after its next start.
	maxLosses = 100
)

// loss is what a damaged batch takes from the coverage. Nobody knows which routers the lost flows came from. So each minute
// of the batch loses the same share: that can be too much, and the coverage never says too much.
type loss struct {
	Batch uint64  `json:"batch"`
	From  int64   `json:"from"` // the first and the last minute of its flows
	To    int64   `json:"to"`
	Left  float64 `json:"left"` // the part of its flows that could be read
}

// lossOf says what is lost with a batch of which these flows could be read. The next batch says when it ended.
func (s *Spool) lossOf(d damaged, read []model.Flow) loss {
	s.mu.Lock()
	next, there := s.after(d.number)
	s.mu.Unlock()
	from, to := d.first.UnixMilli(), s.o.Clock.Now().UnixMilli()
	if there {
		to = next.first.UnixMilli()
	}
	for i := range read {
		from, to = min(from, read[i].Received), max(to, read[i].Received)
	}
	x := loss{Batch: d.number, From: from / minute, To: max(from, to) / minute, Left: 1 - 1e-6} // when nobody can count what is gone
	if d.records > d.read {
		x.Left = float64(d.read) / float64(d.records)
	}
	return x
}

func addLoss(list []loss, x loss) []loss {
	list = slices.DeleteFunc(slices.Clone(list), func(old loss) bool { return old.Batch == x.Batch }) // a replay
	return append(list[max(0, len(list)+1-maxLosses):], x)
}

// lower takes the loss from the measures of its minutes.
func (x loss) lower(health []model.Health) {
	hit := func(seconds int64) bool { return seconds/60 >= x.From && seconds/60 <= x.To }
	for _, h := range health {
		for i := range h.Coverage {
			if c := &h.Coverage[i]; hit(c.Time) {
				c.Share *= float32(x.Left)
			}
		}
		for i := range h.Routers {
			if r := &h.Routers[i]; hit(r.Time) {
				r.NotStored += uint64(math.Ceil(float64(r.Records-min(r.Records, r.NotStored)) * (1 - x.Left)))
			}
		}
	}
}

func lossesPath(dir, database string) string { return filepath.Join(dir, "losses-"+database) }

// keepLosses lets them live through a restart.
func (s *Spool) keepLosses(f *feed) {
	data, err := json.Marshal(f.losses)
	if err == nil {
		err = model.WriteFile(lossesPath(s.o.Directory, f.db.Name()), data, 0o600)
	}
	if err != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.blame("the spool cannot write down what is lost", err)
	}
}

// readLosses gives nothing when the file is not there, or was damaged too.
func readLosses(dir, database string) (list []loss) {
	data, err := os.ReadFile(lossesPath(dir, database))
	if err != nil || json.Unmarshal(data, &list) != nil {
		return nil
	}
	return list
}

const againFile = "sent-again"

// keepAgain writes down that flows from a time on go to a database once more. flo-worker may be away for a day, so an earlier time stays
// for as long.
func (s *Spool) keepAgain(from time.Time) {
	now := time.Now()
	if a := s.again; a != nil && now.Sub(a.At) < faultsStay && a.From.Before(from) {
		from = a.From
	}
	s.again = &control.Again{At: now, From: from}
	data, err := json.Marshal(s.again)
	if err == nil {
		err = model.WriteFile(filepath.Join(s.o.Directory, againFile), data, 0o600)
	}
	if err != nil {
		s.blame("the spool cannot write down which flows it sent again", err)
	}
}

// readAgain gives nothing when there is no such file, or it was damaged.
func readAgain(dir string) *control.Again {
	a := new(control.Again)
	data, err := os.ReadFile(filepath.Join(dir, againFile))
	if err != nil || json.Unmarshal(data, a) != nil {
		return nil
	}
	return a
}
