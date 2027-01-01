// Package imports brings the data of files and other systems into the settings: the CSV files of contract/csv.md, hirdir's
// bundle, vakr's interfaces, and whatever a reader of another package gives as a model.Import.
//
// Each import is a plan first. The plan is the change itself, done in a transaction that is taken back: so what the page
// shows is what will happen. Applying does it again on the newest data. Nothing is half imported.
package imports

import (
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// data is what an import says: a model.Import, and the rows of ranges with the line and the reason that a file gives them.
type data struct {
	model.Import
	entries     []entry // instead of Import.Ranges
	watched     []watched
	hosts       []host
	named       []namedServer     // of a file with enterprise servers. Import.Servers has the published ones
	connections []connectionLine  // of a file with VPNs and partners
	replaces    map[string]string // hirdir: the key of old hardware to that of the new one
	notes       []string          // what a person should know of the file
	warning     string            // what a person should know of the source itself, such as that its token ends

	leftBehind []string // after a run: why some routers got nothing. Everybody else did
}

type entry struct {
	settings.Entry
	line int
}

// watched is a row of a range file with the class watched or threat. Those have a list of their own (D-26).
type watched struct {
	line                  int
	prefix, class, reason string
	expires               string
}

// host is a row of a file with names of hosts.
type host struct {
	settings.GivenName
	line int
}

// dataOf wraps what a reader of another package gives.
func dataOf(in *model.Import) *data {
	d := &data{Import: *in, notes: in.Notes}
	if in.Ranges != nil {
		d.entries = []entry{}
	}
	for _, r := range in.Ranges {
		d.entries = append(d.entries, entry{Entry: settings.Entry{SourceRange: r}})
	}
	return d
}
