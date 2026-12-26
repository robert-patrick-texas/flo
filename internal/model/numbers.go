package model

// Numbers that name a thing in flow records come from PostgreSQL, are never used again, and start at
// FirstNumber. The numbers below it are the fixed ones on this page.
const FirstNumber = 100

// Fixed site numbers. "Outside" and "not known" are different facts, so they are different numbers.
const (
	SiteOutside uint32 = 1 // the address is outside the enterprise
	SiteUnknown uint32 = 2 // an enterprise address, but no range says which site
	SiteNone    uint32 = 3 // multicast, broadcast or link-local: no site can hold it
)

// Fixed range numbers. Address ranges and provider lists share one row of numbers.
const (
	RangeInternet   uint32 = 1 // outside the enterprise, and on no provider's list
	RangeUnassigned uint32 = 2 // private address space that no range covers
	RangeNone       uint32 = 3 // multicast, broadcast or link-local
)

// Unclassified is the category of a flow that no rule matched, and RuleNone is its rule.
const (
	Unclassified uint16 = 1
	RuleNone     uint32 = 1
)
