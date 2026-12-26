package model

import "time"

// Truth is what the pages must show for a made-up network. flogen works it out from the conversations
// that it invents, never from the records that it sends. Names and codes are the keys, because numbers
// differ after an import.
type Truth struct {
	Scenario string    `json:"scenario"`
	Seed     uint64    `json:"seed"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`

	// All amounts are those of the conversations. When packets are left out on purpose, flo shows less: SentBy.Missing.
	Total         Amount            `json:"total"`         // counted: the total of the enterprise
	Outside       Amount            `json:"outside"`       // outside totals: never part of Total
	Sites         map[string]InOut  `json:"sites"`         // site code, as when the site is selected
	SitePairs     map[string]Amount `json:"site_pairs"`    // "S01>S02"; the far end may be "outside", "unknown" or "none"
	Applications  map[string]Amount `json:"applications"`  // name of the category
	Interfaces    map[string]InOut  `json:"interfaces"`    // "s01-wan-r01:Te0/0/0", from all records, counted or not
	Organizations map[string]InOut  `json:"organizations"` // code; "" is no organization. A parent holds its children, as when it is selected
	Groups        map[string]InOut  `json:"groups"`        // slug of the group at the far end, over the near ends
	Providers     map[string]InOut  `json:"providers"`     // name of the list at the far end, seen from the near ends, as for Groups
	Hosts         map[string]InOut  `json:"hosts"`         // the busiest enterprise hosts, as many as the scenario asks for
	Minutes       []MinuteAmount    `json:"minutes"`       // of Total

	Sent   []SentBy `json:"sent"`   // for PT-11, and for the loss that must be reported
	Expect []Expect `json:"expect"` // what the pages must say beside the numbers
}

// Amount is exact. Flows is the number of records that the counting router sends: a transfer longer than
// its active timeout is several flows.
type Amount struct {
	Bytes   uint64 `json:"bytes"`
	Packets uint64 `json:"packets"`
	Flows   uint64 `json:"flows"`
}

func (a *Amount) Add(b Amount) {
	a.Bytes += b.Bytes
	a.Packets += b.Packets
	a.Flows += b.Flows
}

// InOut is one thing with both directions, as data-model.md defines them. Out: the source is in it. In: the
// destination is in it and the source is not. So a flow that stays inside one site is Out of that site, once. For
// Groups and Providers it is the near end: what a provider sends is In, as on every page.
type InOut struct {
	In  Amount `json:"in"`
	Out Amount `json:"out"`
}

// MinuteAmount may differ from what flo shows by one byte and one packet for each record that touches
// the minute: a record is cut at whole bytes. The sum over all minutes is exact.
type MinuteAmount struct {
	Time   time.Time `json:"time"`
	Amount Amount    `json:"amount"`
}

// SentBy is what one router sent. Dropped was left out on purpose, and Copied was sent twice.
type SentBy struct {
	Router  string `json:"router"`
	Domain  uint32 `json:"domain"`
	Packets uint64 `json:"packets"`
	Dropped uint64 `json:"dropped"`
	Copied  uint64 `json:"copied"`
	Amount  Amount `json:"amount"` // of the records sent once
	// Missing is what the total lacks of this router: dropped packets, sampling, a role that nobody set, a router that is not
	// registered, or metering on leaving only.
	Missing Amount `json:"missing"`
}

// Expect is a fault that the scenario plants and that flo must report.
type Expect struct {
	Kind   EventKind `json:"kind"` // or an alert rule's kind, or empty when only the share is expected
	Router string    `json:"router,omitempty"`
	Site   string    `json:"site,omitempty"`
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
	Share  *float64  `json:"share"` // the coverage of Site and direction out in this time. nil: it stays 1
}
