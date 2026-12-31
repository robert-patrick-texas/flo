package settings

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// The text of an entry is one form for the plan of an import, the answers and the command line:
//
//	192.0.2.20
//	2001:db8:d001:1::20 tcp 443 8000-8100 public
//	192.0.2.20 tcp 8443 public at 203.0.113.80 443

// EntryText says all of an entry.
func EntryText(e apitypes.ServerEntryInput) string {
	text := PartText(e)
	switch e.Public {
	case "same":
		text += " public"
	case "other":
		text += " public at " + e.PublicAddress
		if e.PublicPort != 0 {
			text += " " + strconv.FormatInt(e.PublicPort, 10)
		}
	}
	return text
}

// PartText says which flows an entry holds.
func PartText(e apitypes.ServerEntryInput) string {
	text := e.Range
	switch e.Protocol {
	case 0:
	case 6:
		text += " tcp"
	case 17:
		text += " udp"
	default:
		text += fmt.Sprintf(" protocol %d", e.Protocol)
	}
	for _, p := range e.Ports {
		if text += " " + strconv.FormatInt(p.From, 10); p.To != p.From {
			text += "-" + strconv.FormatInt(p.To, 10)
		}
	}
	return text
}

// ReadEntry reads such a text. What it means is for ServerEntries to check.
func ReadEntry(text string) (e apitypes.ServerEntryInput, err error) {
	words := strings.Fields(text)
	if len(words) == 0 {
		return e, fmt.Errorf("is empty: write an address, such as 192.0.2.20 tcp 443")
	}
	e.Range, e.Public = words[0], "no"
	inside, outside := words[1:], []string(nil)
	if i := slices.Index(inside, "public"); i >= 0 {
		e.Public, inside, outside = "same", inside[:i], inside[i+1:]
	}
	if len(inside) > 0 && inside[0] == "protocol" { // as in "protocol 47"
		inside = inside[1:]
	}
	if len(inside) > 0 {
		protocol, err := ReadProtocol(inside[0])
		if err != nil {
			return e, err
		}
		e.Protocol = int64(protocol)
		if e.Ports, err = ReadPorts(inside[1:]); err != nil {
			return e, err
		}
	}
	switch {
	case len(outside) == 0:
		return e, nil
	case outside[0] != "at" || len(outside) < 2 || len(outside) > 3:
		return e, fmt.Errorf("after public stands nothing, or the address outside, such as: public at 203.0.113.80 443")
	}
	e.Public, e.PublicAddress = "other", outside[1]
	if len(outside) == 3 {
		port, err := strconv.ParseUint(outside[2], 10, 16)
		if err != nil {
			return e, fmt.Errorf("%q is not a port", outside[2])
		}
		e.PublicPort = int64(port)
	}
	return e, nil
}

// ReadProtocol reads tcp, udp or a number.
func ReadProtocol(text string) (uint8, error) {
	switch strings.ToLower(text) {
	case "tcp":
		return 6, nil
	case "udp":
		return 17, nil
	}
	n, err := strconv.ParseUint(text, 10, 8)
	if err != nil {
		return 0, fmt.Errorf("%q is not tcp, udp or a number up to 255", text)
	}
	return uint8(n), nil
}

// ReadPorts reads ports such as 443 and 8000-8100.
func ReadPorts(words []string) (out []apitypes.PortSpan, err error) {
	for _, s := range words {
		first, last, isRange := strings.Cut(s, "-")
		if !isRange {
			last = first
		}
		from, err1 := strconv.ParseUint(first, 10, 16)
		to, err2 := strconv.ParseUint(last, 10, 16)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("%q is not a port or a range of ports, such as 443 or 8000-8100", s)
		}
		out = append(out, apitypes.PortSpan{From: int64(from), To: int64(to)})
	}
	return out, nil
}
