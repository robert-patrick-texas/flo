package connect

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// extractFormat marks the file. Another file is refused: a whole configuration has secrets that flo must never hold.
const extractFormat = "flo-firewall-extract-1"

// Extract is all that flo takes of the configuration of a firewall: the NAT rules that are in use, with the addresses and
// services that they name. The people of the firewall can read it before they send it.
type Extract struct {
	Format string    `json:"format"`
	Made   time.Time `json:"made"`
	Rules  []NATRule `json:"nat_rules"`
}

// NATRule is one rule, from the top down. The names of objects are replaced by what they stand for.
type NATRule struct {
	Firewall    string   `json:"firewall"` // virtual system or device group
	Name        string   `json:"name"`
	From        []string `json:"from"` // zones, or any
	To          []string `json:"to"`
	Source      []string `json:"source"` // addresses, or any
	Destination []string `json:"destination"`
	Services    []string `json:"services"` // tcp/443, udp/5000-5010, or any
	// SourceNAT is dynamic, static or both-ways, and "" for none. DestinationNAT is fixed or spread, over several servers.
	SourceNAT      string   `json:"source_nat,omitempty"`
	SourceTo       []string `json:"source_to,omitempty"`
	DestinationNAT string   `json:"destination_nat,omitempty"`
	DestinationTo  []string `json:"destination_to,omitempty"`
	PortTo         uint16   `json:"port_to,omitzero"`
	// LeftOut says what flo cannot use. A rule with an entry here suggests nothing.
	LeftOut []string `json:"left_out,omitempty"`
}

const (
	anything = "any"
	// maxRules is more than the largest firewall can hold.
	maxRules = 20_000
	// maxCompare is how long ReadFirewall may read the rules and hold them against each other. A real firewall takes less than a second.
	maxCompare = time.Minute
	// maxAhead is how far the clock of the computer that made the file may be ahead.
	maxAhead = time.Hour
)

var errSlow = errors.New("the NAT rules take too long to compare: give the configuration of one firewall")

// ReadFirewall reads what flo firewall extract wrote, and suggests published servers and the scopes of ranges. A person
// approves them: a rule can depend on a zone, and flo does not know what the zones are.
func ReadFirewall(ctx context.Context, in io.Reader, now time.Time) (*model.Import, error) {
	ctx, stop := context.WithTimeout(ctx, maxCompare)
	defer stop()
	x, err := readExtract(ctx, &limited{in: in, left: maxList, err: tooLarge(maxList)})
	if err != nil {
		return nil, err
	}
	switch {
	case x.Made.IsZero():
		return nil, errors.New("the file does not say when it was made, and older flows would get its servers: write the file again with flo firewall extract")
	case x.Made.After(now.Add(maxAhead)):
		return nil, fmt.Errorf("the file was made at %s, which is still to come: correct the clock of that computer, and write the file again", x.Made.UTC().Format(time.DateTime))
	case x.Made.After(now):
		x.Made = now
	}
	out, notes, err := x.Suggest(ctx)
	if err != nil {
		return nil, err
	}
	out.Notes = notes
	return out, nil
}

func readExtract(ctx context.Context, in io.Reader) (*Extract, error) {
	x, rules := new(Extract), 0
	errRules := fmt.Errorf("the file has more than %d NAT rules, which is the most that flo takes", maxRules)
	count := json.UnmarshalFromFunc(func(*jsontext.Decoder, *NATRule) error {
		if rules++; rules > maxRules {
			return errRules
		}
		return errors.ErrUnsupported // so that the decoder reads the rule itself
	})
	err := json.UnmarshalRead(in, x, json.RejectUnknownMembers(true), json.WithUnmarshalers(count))
	if rules > maxRules {
		return nil, errRules
	}
	if err != nil || x.Format != extractFormat { // the cause can quote the file
		return nil, errors.New("this is not the output of flo firewall extract. flo takes no whole configuration, because it holds passwords and keys: run flo firewall extract CONFIG.xml -o json, and give that file")
	}
	for i, r := range x.Rules {
		if ctx.Err() != nil {
			return nil, errSlow
		}
		if err := r.check(); err != nil {
			return nil, fmt.Errorf("NAT rule %d of the file %w: write the file again with flo firewall extract", i+1, err)
		}
	}
	return x, nil
}

// check holds a rule against what ExtractPaloAlto writes. Someone may have changed the file.
func (r *NATRule) check() error {
	for _, list := range [][]string{r.From, r.To, r.Source, r.Destination, r.Services, r.SourceTo, r.DestinationTo} {
		if len(list) > maxMembers {
			return fmt.Errorf("names more than %d zones, addresses or services", maxMembers)
		}
	}
	for _, list := range [][]string{r.Source, r.Destination, r.SourceTo, r.DestinationTo} {
		for _, text := range list {
			if _, ok := literalAddress(text); !ok {
				return errors.New("holds something that is not an address")
			}
		}
	}
	for _, text := range r.Services {
		if _, ok := literalService(text); !ok {
			return errors.New("holds something that is not a service")
		}
	}
	if len(r.Name) > 120 || !settings.OneLine(r.Name) {
		return errors.New("has no plain name")
	}
	return nil
}

// addresses reads what Extract holds as text, for a suggestion. It gives nothing for half of all addresses or more.
func addresses(texts []string) (out []netip.Prefix) {
	for _, t := range texts {
		if p, err := settings.ParseRange(t); err == nil {
			out = append(out, p...)
		}
	}
	return out
}

// literalAddress reads an address, a prefix or a range. 192.0.2.5/24 is all of 192.0.2.0/24, as the firewall takes it.
func literalAddress(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if text == "0.0.0.0-255.255.255.255" {
		text = "0.0.0.0/0"
	}
	if p, err := netip.ParsePrefix(text); err == nil {
		return p.Masked().String(), !p.Addr().Is4In6()
	}
	if text == anything {
		return text, true
	}
	_, err := settings.ParseRange(text)
	return text, err == nil
}

func literalService(text string) (string, bool) {
	if text == anything {
		return text, true
	}
	_, ok := parseService(text)
	return text, ok
}

// service is one range of ports. All ports of a protocol are 0 to 65535.
type service struct {
	protocol    uint8
	first, last int
}

// parseService reads tcp/443 or udp/5000-5010.
func parseService(text string) (s service, ok bool) {
	name, ports, _ := strings.Cut(text, "/")
	from, to, dash := strings.Cut(ports, "-")
	if !dash {
		to = from
	}
	first, err1 := strconv.Atoi(from)
	last, err2 := strconv.Atoi(to)
	protocol, ok := protocols[name]
	if !ok || err1 != nil || err2 != nil || first < 0 || last < max(first, 1) || last > 65535 {
		return s, false
	}
	if first <= 1 && last == 65535 {
		return service{protocol, 0, last}, true
	}
	return service{protocol, first, last}, first > 0
}

var protocols = map[string]uint8{"tcp": 6, "udp": 17, "sctp": 132}

// parseServices gives nil for all services, and where flo could not read them: such a rule can be for any.
func parseServices(texts []string) (out []service) {
	if slices.Contains(texts, anything) {
		return nil
	}
	for _, t := range texts {
		if s, ok := parseService(t); ok {
			out = append(out, s)
		}
	}
	return out
}
