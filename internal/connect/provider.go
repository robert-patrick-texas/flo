package connect

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"uuid"

	"github.com/robert-patrick-texas/flo/internal/model"
)

type providerOptions struct {
	List string `json:"list"` // a key of published
}

// maxListed is how many ranges flo takes of one list, as settings.PutProvider does. AWS has some 10,000.
const maxListed = 100_000

// list is one address list as it was read, before what two lists share goes to one of them.
type list struct {
	name     string
	prefixes []netip.Prefix
}

// publication is what one provider publishes, and where.
type publication struct {
	address string // "": the provider has no fixed one
	beside  string // a second file in the same folder
	read    func(io.Reader) ([]list, error)
}

// published has the lists that flo knows. Every address stands without a key and needs no account.
var published = map[string]publication{
	"microsoft-365": {address: "https://endpoints.office.com/endpoints/worldwide", read: readMicrosoft365},
	"azure":         {read: readAzure}, // Microsoft gives the file a new name each week
	"aws":           {address: "https://ip-ranges.amazonaws.com/ip-ranges.json", read: readAWS},
	"google":        {address: "https://www.gstatic.com/ipranges/goog.json", beside: "cloud.json", read: readGoogle},
	"cloudflare":    {address: "https://api.cloudflare.com/client/v4/ips", read: readCloudflare},
	"plain":         {}, // one range on each line. It has the name of the source
}

func newProvider(s Source, web *http.Client) (reader, error) {
	var o providerOptions
	if err := options(s, &o); err != nil {
		return nil, err
	}
	from, ok := published[o.List]
	if !ok {
		return nil, fmt.Errorf("the option list must be one of %s", strings.Join(slices.Sorted(maps.Keys(published)), ", "))
	}
	if o.List == "plain" {
		from.read = func(in io.Reader) ([]list, error) { return readPlain(in, s.Name) }
	}
	ask := ""
	if s.Address == "" { // everybody may read it there, so the secret stays here
		s.Address, s.Secret = from.address, ""
		if o.List == "microsoft-365" { // Microsoft asks for a random number, and refuses a call without one
			ask = "?clientrequestid=" + uuid.NewV4().String()
		}
	}
	if s.Address == "" {
		return nil, fmt.Errorf("the list %s has no fixed address: download the file, and give its path on this server as the address", o.List)
	}
	return func(ctx context.Context) (*model.Import, error) {
		lists, err := readLists(ctx, web, s, s.Address+ask, from.read)
		if err == nil && from.beside != "" {
			var more []list
			more, err = readLists(ctx, web, s, s.Address[:strings.LastIndex(s.Address, "/")+1]+from.beside, from.read)
			lists = append(more, lists...)
		}
		if err != nil {
			return nil, err
		}
		return apart(lists)
	}, nil
}

func readLists(ctx context.Context, web *http.Client, s Source, address string, read func(io.Reader) ([]list, error)) ([]list, error) {
	f, err := open(ctx, web, s, address, maxList)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return read(f)
}

// apart gives each address to one list only: the first that has it, and the first is the narrowest. An address has one
// provider in flo, so with the same range in two lists chance would choose. An empty list is an error, because it
// would take a provider out of every chart.
func apart(lists []list) (*model.Import, error) {
	out := &model.Import{}
	taken := map[netip.Prefix]bool{}
	for _, l := range lists {
		var own []netip.Prefix
		for _, p := range l.prefixes {
			if !within(p, taken) {
				own = append(own, p)
			}
		}
		slices.SortFunc(own, netip.Prefix.Compare)
		own = slices.Compact(own)
		if len(own) == 0 {
			return nil, fmt.Errorf("the list %s has no range: is it the right file?", l.name)
		}
		for _, p := range own {
			taken[p] = true
		}
		out.Providers = append(out.Providers, model.ImportedProvider{Name: l.name, Prefixes: own})
	}
	return out, nil
}

func within(p netip.Prefix, taken map[netip.Prefix]bool) bool {
	for bits := p.Bits(); bits > 0 && len(taken) > 0; bits-- {
		if taken[netip.PrefixFrom(p.Addr(), bits).Masked()] {
			return true
		}
	}
	return false
}

// add puts ranges into a list. One that cannot be read stops the import: the form of the file has changed.
func (l *list) add(texts ...string) error {
	for _, text := range texts {
		p, err := prefixOf(text)
		if err != nil {
			return fmt.Errorf("range %d of the list %s %w", len(l.prefixes)+1, l.name, err)
		}
		if err := l.put(p); err != nil {
			return err
		}
	}
	return nil
}

func (l *list) put(p netip.Prefix) error {
	if len(l.prefixes) == maxListed {
		return fmt.Errorf("the list %s has more than %d ranges, which is the most that flo takes", l.name, maxListed)
	}
	l.prefixes = append(l.prefixes, p)
	return nil
}

func decode(in io.Reader, what string, into any) error {
	if err := json.UnmarshalRead(in, into); err != nil {
		return fmt.Errorf("the file is not the address list of %s, or it is cut short", what) // the cause can quote the file
	}
	return nil
}

// readMicrosoft365 makes two lists. Teams stands apart, because a rule for calls needs its addresses alone.
func readMicrosoft365(in io.Reader) ([]list, error) {
	var sets []struct {
		Area string   `json:"serviceArea"`
		IPs  []string `json:"ips"`
	}
	if err := decode(in, "Microsoft 365", &sets); err != nil {
		return nil, err
	}
	teams, all := list{name: "Microsoft Teams"}, list{name: "Microsoft 365"}
	for _, s := range sets {
		to := &all
		if s.Area == "Skype" { // the old name of the service: the calls and meetings of Teams
			to = &teams
		}
		if err := to.add(s.IPs...); err != nil {
			return nil, err
		}
	}
	return []list{teams, all}, nil
}

// readAzure reads the file "Azure IP Ranges and Service Tags". The tag AzureCloud holds all of Azure.
func readAzure(in io.Reader) ([]list, error) {
	var file struct {
		Values []struct {
			Name       string `json:"name"`
			Properties struct {
				Prefixes []string `json:"addressPrefixes"`
			} `json:"properties"`
		} `json:"values"`
	}
	if err := decode(in, "Microsoft Azure", &file); err != nil {
		return nil, err
	}
	all := list{name: "Microsoft Azure"}
	for _, tag := range file.Values {
		if tag.Name == "AzureCloud" {
			if err := all.add(tag.Properties.Prefixes...); err != nil {
				return nil, err
			}
		}
	}
	return []list{all}, nil
}

// readAWS takes every range: the services in the file are parts of the whole.
func readAWS(in io.Reader) ([]list, error) {
	var file struct {
		Four []struct {
			Prefix string `json:"ip_prefix"`
		} `json:"prefixes"`
		Six []struct {
			Prefix string `json:"ipv6_prefix"`
		} `json:"ipv6_prefixes"`
	}
	if err := decode(in, "AWS", &file); err != nil {
		return nil, err
	}
	all := list{name: "AWS"}
	for _, p := range file.Four {
		if err := all.add(p.Prefix); err != nil {
			return nil, err
		}
	}
	for _, p := range file.Six {
		if err := all.add(p.Prefix); err != nil {
			return nil, err
		}
	}
	return []list{all}, nil
}

// readGoogle reads goog.json, all of Google, or cloud.json, what customers of Google Cloud use. Only the second has a scope.
func readGoogle(in io.Reader) ([]list, error) {
	var file struct {
		Prefixes []struct {
			Four  string `json:"ipv4Prefix"`
			Six   string `json:"ipv6Prefix"`
			Scope string `json:"scope"`
		} `json:"prefixes"`
	}
	if err := decode(in, "Google", &file); err != nil {
		return nil, err
	}
	all := list{name: "Google"}
	for _, p := range file.Prefixes {
		if p.Scope != "" {
			all.name = "Google Cloud"
		}
		if err := all.add(p.Four + p.Six); err != nil {
			return nil, err
		}
	}
	return []list{all}, nil
}

func readCloudflare(in io.Reader) ([]list, error) {
	var file struct {
		Result struct {
			Four []string `json:"ipv4_cidrs"`
			Six  []string `json:"ipv6_cidrs"`
		} `json:"result"`
	}
	if err := decode(in, "Cloudflare", &file); err != nil {
		return nil, err
	}
	all := list{name: "Cloudflare"}
	if err := all.add(slices.Concat(file.Result.Four, file.Result.Six)...); err != nil {
		return nil, err
	}
	return []list{all}, nil
}

// readPlain reads one range on each line. What follows # is a comment.
func readPlain(in io.Reader, name string) ([]list, error) {
	all := list{name: name}
	lines := bufio.NewScanner(in)
	for n := 1; lines.Scan(); n++ {
		text, _, _ := strings.Cut(lines.Text(), "#")
		if text = strings.TrimSpace(text); text == "" {
			continue
		}
		p, err := prefixOf(text)
		if err != nil {
			return nil, fmt.Errorf("line %d of the list %w", n, err)
		}
		if err := all.put(p); err != nil {
			return nil, err
		}
	}
	if err := lines.Err(); err != nil {
		return nil, fmt.Errorf("the list cannot be read: %w", err)
	}
	return []list{all}, nil
}
