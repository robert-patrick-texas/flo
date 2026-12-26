package model

import (
	"fmt"
	"slices"
	"strings"
)

// Class says how much to trust or watch a range. A range can hold several, so each is one bit.
type Class uint8

const (
	ClassInternet Class = 1 << iota // the default outside the enterprise
	ClassInternal                   // the default inside it
	ClassExtranet
	ClassWatched
	ClassThreat
)

// classOrder has the first match first: a chart with one class for each address uses it.
var classOrder = []struct {
	bit  Class
	word string
}{{ClassThreat, "threat"}, {ClassWatched, "watched"}, {ClassExtranet, "extranet"}, {ClassInternal, "internal"}, {ClassInternet, "internet"}}

// Classes gives every class, the first match first.
func Classes() []Class {
	var out []Class
	for _, o := range classOrder {
		out = append(out, o.bit)
	}
	return out
}

// First gives the one class that a chart shows.
func (c Class) First() Class {
	for _, o := range classOrder {
		if c&o.bit != 0 {
			return o.bit
		}
	}
	return 0
}

// Restricted says that only operators and admins may see this class (D-26).
func (c Class) Restricted() bool { return c&(ClassWatched|ClassThreat) != 0 }

// ForReader takes away what a read-only account may not see.
func (c Class) ForReader() Class { return c &^ (ClassWatched | ClassThreat) }

// String joins the words with ";", as in the address CSV: "watched;extranet".
func (c Class) String() string {
	var words []string
	for _, o := range classOrder {
		if c&o.bit != 0 {
			words = append(words, o.word)
		}
	}
	return strings.Join(words, ";")
}

func (c Class) MarshalText() ([]byte, error) { return []byte(c.String()), nil }

func (c *Class) UnmarshalText(text []byte) error {
	*c = 0
	for _, w := range strings.Split(string(text), ";") {
		if w = strings.TrimSpace(w); w == "" {
			continue
		}
		i := slices.IndexFunc(classOrder, func(o struct {
			bit  Class
			word string
		}) bool {
			return o.word == w
		})
		if i < 0 {
			return fmt.Errorf("%q is not a class: use threat, watched, extranet, internal or internet", w)
		}
		*c |= classOrder[i].bit
	}
	return nil
}
