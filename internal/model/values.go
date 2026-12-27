package model

import (
	"net/netip"
	"time"
)

// OrNil gives nil for an empty value: for a column that may be NULL, and for a field that says "not known" with null.
func OrNil[T comparable](v T) *T {
	var empty T
	if v == empty {
		return nil
	}
	return &v
}

// Earlier gives the first of two times. One that is not set does not count.
func Earlier(a, b time.Time) time.Time {
	if a.IsZero() || !b.IsZero() && b.Before(a) {
		return b
	}
	return a
}

// Later gives the last of two times.
func Later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// PlainAddress is an address as the settings name it: IPv4 in its own form, and without a zone.
func PlainAddress(a netip.Addr) netip.Addr { return a.Unmap().WithZone("") }
