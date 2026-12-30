package spool

import "testing"

func TestSize(t *testing.T) {
	for bytes, want := range map[uint64]string{0: "0 bytes", 1023: "1023 bytes", 1 << 20: "1.0 MB", 1<<30 - 1<<20: "1023.0 MB", 703 << 30 / 10: "70.3 GB", 1 << 40: "1.0 TB", 1 << 53: "8192.0 TB"} {
		if got := Size(bytes); got != want {
			t.Errorf("%d: %s, want %s", bytes, got, want)
		}
	}
}
