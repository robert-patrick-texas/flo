package flogen

import "testing"

// BenchmarkRecords says how fast the generator is: PT-03 needs more than 250,000 records a second.
func BenchmarkRecords(b *testing.B) {
	s := load(b, "load-steady")
	s.Minutes = 1
	records := uint64(0)
	for b.Loop() {
		r := &Run{Scenario: s, OnPacket: func(Packet) error { return nil }}
		if err := r.Prepare(); err != nil {
			b.Fatal(err)
		}
		if _, err := r.Play(b.Context()); err != nil {
			b.Fatal(err)
		}
		records += r.Records
	}
	b.ReportMetric(float64(records)/b.Elapsed().Seconds(), "records/s")
}
