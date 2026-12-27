package connect

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

const (
	// wapi is old enough for each NIOS in use: a server answers all versions before its own.
	wapi = "/wapi/v2.7/"
	// pageSize is the most objects that Infoblox gives at once.
	pageSize = 1000
	// maxRanges is how many ranges flo takes of one source (contract/openapi, POST /imports).
	maxRanges = 200_000
	// maxPage is far more than 1,000 networks with all their attributes.
	maxPage = 64 << 20
	// maxMistakes is how many a plan can show.
	maxMistakes = 1000
)

type infobloxOptions struct {
	// View is the network view. Two views can hold the same addresses, so flo reads one.
	View string `json:"view"`
	// Fields says which extensible attribute holds a field of flo: site, scope, class, organization, function, or
	// tag:owner for the address tag owner.
	Fields map[string]string `json:"fields"`
}

type infoblox struct {
	web                  *http.Client
	base, user, password string
	infobloxOptions
}

var infobloxFields = []string{"site", "scope", "class", "organization", "function"}

func newInfoblox(s Source, web *http.Client) (reader, error) {
	x := &infoblox{base: strings.TrimSuffix(s.Address, "/"), user: s.User, password: s.Secret}
	if err := options(s, &x.infobloxOptions); err != nil {
		return nil, err
	}
	x.View = cmp.Or(x.View, "default")
	if x.Fields == nil {
		x.Fields = map[string]string{"site": "Site"}
	}
	for field, attribute := range x.Fields {
		if tag, ok := strings.CutPrefix(field, "tag:"); !(ok && tag != "" || slices.Contains(infobloxFields, field)) || attribute == "" {
			return nil, fmt.Errorf("the option fields has %q: use %s, or tag: with a key, each with the name of an attribute", field, strings.Join(infobloxFields, ", "))
		}
	}
	if !strings.HasPrefix(x.base, "https://") {
		return nil, errors.New("the address of Infoblox must begin with https://, because flo sends a password to it")
	}
	if s.User == "" || s.Secret == "" {
		return nil, errors.New("flo needs a user and a password for Infoblox: use an account that can only read")
	}
	x.web = careful(direct(web), true)
	return x.read, nil
}

// infobloxNetwork is a network or a container, with what flo asks for and no more.
type infobloxNetwork struct {
	Network    string `json:"network"`
	Attributes map[string]struct {
		Value jsontext.Value `json:"value"`
	} `json:"extattrs"`
}

func (x *infoblox) read(ctx context.Context) (*model.Import, error) {
	jar, err := cookiejar.New(nil) // so that Infoblox signs flo in once, and not for each page
	if err != nil {
		return nil, err
	}
	web := *x.web
	web.Jar = jar
	defer web.CloseIdleConnections()
	out := &model.Import{Ranges: []model.SourceRange{}}
	seen, used := map[netip.Prefix]bool{}, map[string]bool{}
	for _, kind := range []string{"network", "networkcontainer", "ipv6network", "ipv6networkcontainer"} {
		err := x.pages(ctx, &web, kind, func(n infobloxNetwork) error {
			for _, attribute := range x.Fields {
				if _, ok := n.Attributes[attribute]; ok {
					used[attribute] = true
				}
			}
			r, mistakes := x.entry(n)
			out.Mistakes = append(out.Mistakes, mistakes...)
			// A network that is added while flo reads can move another one to the next page, which then has it again.
			if r == nil || seen[r.Prefix] {
				return nil
			}
			seen[r.Prefix] = true
			if out.Ranges = append(out.Ranges, *r); len(out.Ranges) > maxRanges {
				return fmt.Errorf("the view %s of Infoblox has more than %d networks, which is the most that flo takes", x.View, maxRanges)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	if len(out.Ranges)+len(out.Mistakes) == 0 { // an empty answer would take every range of this source away
		return nil, fmt.Errorf("the account sees no network in the view %s of Infoblox: look at the option view, and at the rights of the account", x.View)
	}
	out.Mistakes = append(x.unused(used), out.Mistakes...)
	out.Mistakes = out.Mistakes[:min(len(out.Mistakes), maxMistakes)]
	return out, nil
}

// unused names the attributes that no network has. A new name in Infoblox, or a typing mistake, would else take each site away without
// a word.
func (x *infoblox) unused(used map[string]bool) (mistakes []apitypes.FieldProblem) {
	for _, field := range slices.Sorted(maps.Keys(x.Fields)) {
		if attribute := x.Fields[field]; !used[attribute] {
			mistakes = append(mistakes, apitypes.FieldProblem{Field: field, Message: fmt.Sprintf("comes from the attribute %s, and no network in Infoblox has it: correct the option fields, or take %s out of it", attribute, field)})
		}
	}
	return mistakes
}

// pages asks for all objects of one kind, 1,000 at a time: Infoblox refuses a longer answer.
func (x *infoblox) pages(ctx context.Context, web *http.Client, kind string, each func(infobloxNetwork) error) error {
	ask := url.Values{"network_view": {x.View}, "_return_fields": {"network,extattrs"}, "_paging": {"1"}, "_return_as_object": {"1"}, "_max_results": {strconv.Itoa(pageSize)}}
	for page := 0; page <= maxRanges/pageSize; page++ {
		body, err := get(ctx, web, x.base+wapi+kind+"?"+ask.Encode(), func(r *http.Request) { r.SetBasicAuth(x.user, x.password) })
		if err != nil {
			return err
		}
		var got struct {
			Result []infobloxNetwork `json:"result"`
			Next   string            `json:"next_page_id"`
		}
		err = json.UnmarshalRead(&limited{body, maxPage, tooLarge(maxPage)}, &got)
		body.Close()
		if err != nil {
			return fmt.Errorf("the answer of Infoblox cannot be read: %w", err)
		}
		for _, n := range got.Result {
			if err := each(n); err != nil {
				return err
			}
		}
		if got.Next == "" {
			return nil
		}
		ask = url.Values{"_page_id": {got.Next}}
	}
	return fmt.Errorf("the kind %[2]s has more than %[1]d pages in Infoblox, which is the most that flo takes", maxRanges/pageSize, kind)
}

// errorText gives what Infoblox says in an error, or "" for a server that answers in another form.
func errorText(body io.Reader) string {
	var said struct {
		Text string `json:"text"`
	}
	raw, _ := io.ReadAll(io.LimitReader(body, 64<<10))
	if json.Unmarshal(raw, &said) != nil || !settings.OneLine(said.Text) {
		return ""
	}
	return said.Text[:min(len(said.Text), 200)]
}

// entry turns a network into what the source says of its range. nil: flo does not take it.
func (x *infoblox) entry(n infobloxNetwork) (*model.SourceRange, []apitypes.FieldProblem) {
	p, err := prefixOf(n.Network)
	if errors.Is(err, errTooWide) {
		return nil, nil // a container for all of the Internet says nothing about the enterprise
	}
	if err != nil {
		return nil, []apitypes.FieldProblem{{Field: "network", Message: fmt.Sprintf("%.100q is not a network", n.Network)}}
	}
	out := &model.SourceRange{Prefix: p}
	var mistakes []apitypes.FieldProblem
	for _, field := range slices.Sorted(maps.Keys(x.Fields)) {
		attribute := x.Fields[field]
		value, err := attributeText(n.Attributes[attribute].Value)
		if err == nil && value != "" {
			err = put(out, field, value)
		}
		if err != nil {
			mistakes = append(mistakes, apitypes.FieldProblem{Field: field, Message: fmt.Sprintf("the attribute %s of %s in Infoblox %s", attribute, p, err)})
		}
	}
	return out, mistakes
}

// attributeText reads the value of an attribute: a text, a number, or a list with one of them. "" is not said.
func attributeText(raw jsontext.Value) (string, error) {
	var value any
	if len(raw) == 0 {
		return "", nil
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", errors.New("cannot be read")
	}
	if list, ok := value.([]any); ok {
		if len(list) > 1 {
			return "", errors.New("has several values, and flo takes one: keep one, or use another attribute")
		}
		value = nil
		if len(list) == 1 {
			value = list[0]
		}
	}
	switch v := value.(type) {
	case nil:
		return "", nil
	case string:
		return strings.TrimSpace(v), nil
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), nil
	}
	return "", errors.New("is neither a text nor a number")
}

// put writes one value into a range. The word none clears a field on purpose, as in a CSV.
func put(r *model.SourceRange, field, value string) error {
	most := 64
	tag, isTag := strings.CutPrefix(field, "tag:")
	if isTag {
		most = 200
	}
	if utf8.RuneCountInString(value) > most || !settings.OneLine(value) {
		return fmt.Errorf("is not a plain text of %d characters at most", most)
	}
	if value == "none" {
		value = ""
	}
	switch field {
	case "site":
		r.Site = &value
	case "organization":
		r.Organization = &value
	case "function":
		r.Function = &value
	case "scope":
		r.Scope = new(model.Scope)
		if value != "" {
			return r.Scope.UnmarshalText([]byte(value))
		}
	case "class":
		r.Class = new(model.Class)
		if err := r.Class.UnmarshalText([]byte(value)); err != nil {
			return err
		}
		if r.Class.Restricted() {
			return errors.New("names a watched or a threat range: keep those on the page Security, which not everybody sees")
		}
	default:
		if r.Tags == nil {
			r.Tags = map[string]string{}
		}
		r.Tags[tag] = value
	}
	return nil
}
