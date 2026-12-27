package model

import (
	"math"
	"net/netip"
	"slices"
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

// At gives one value of a list that can be shorter than its steps. nil: not known.
func At(list []*float64, i int) *float64 {
	if i < len(list) {
		return list[i]
	}
	return nil
}

// Both adds the two directions of a row. nil: one of them is not known.
func Both(r Row) *float64 {
	if r.In == nil || r.Out == nil {
		return nil
	}
	return new(*r.In + *r.Out)
}

// Percentile95 leaves out the highest twentieth, and gives the highest value of the rest. nil: there is none. It sorts the list.
func Percentile95(list []float64) *float64 {
	if len(list) == 0 {
		return nil
	}
	slices.Sort(list)
	return &list[int(math.Ceil(0.95*float64(len(list))))-1]
}

// Sound is the coverage from which on an hour counts as measured, and can be compared with others.
const Sound = 0.95

// OrZero gives a number, or 0 where it is not known: for a sum or an order, and never for a person to read.
func OrZero(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

// Median gives the middle value of a list that is not empty. It sorts the list.
func Median(list []float64) float64 {
	slices.Sort(list)
	n := len(list)
	return (list[(n-1)/2] + list[n/2]) / 2
}
