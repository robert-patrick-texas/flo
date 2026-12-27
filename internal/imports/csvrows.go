package imports

import (
	"math"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

func siteRow(d *data, r *row) {
	s := model.ImportedSite{Line: r.line, Code: r.needed("code"), Name: r.text("name"), Region: r.text("region"), Latitude: r.degrees("latitude", 90), Longitude: r.degrees("longitude", 180)}
	r.once("code", s.Code)
	if kind := r.text("kind"); kind != "" {
		if err := s.Kind.UnmarshalText([]byte(kind)); err != nil {
			r.bad("kind", "%s", err)
		}
	}
	if (s.Latitude == nil) != (s.Longitude == nil) {
		r.bad("latitude", "and longitude go together: give both, or none")
	}
	d.Sites = append(d.Sites, s)
}

func routerRow(d *data, r *row) {
	x := model.ImportedRouter{Line: r.line, Name: r.needed("name"), Address: r.address("address"), Site: r.text("site"),
		Location: r.text("location"), Position: r.text("position"), InterfacesFrom: r.text("interfaces_from")}
	r.once("name", x.Name)
	if x.Address.IsValid() {
		r.once("address", x.Address.String())
	}
	d.Routers = append(d.Routers, x)
}

func interfaceRow(d *data, r *row) {
	x := model.ImportedInterface{Line: r.line, Router: r.needed("router"), Name: r.needed("name"), Index: uint32(r.number("index", math.MaxUint32)),
		Description: r.text("description"), Speed: r.rate("speed")}
	if r.once("name", x.Router, nameKey(x.Name)) && x.Index != 0 { // Gi0/0/1 and GigabitEthernet0/0/1 are one interface
		r.once("index", x.Router, "index "+strconv.FormatUint(uint64(x.Index), 10))
	}
	if role := r.text("role"); role != "" {
		if err := x.Role.UnmarshalText([]byte(role)); err != nil {
			r.bad("role", "%s", err)
		}
	}
	switch class := r.text("class"); class {
	case "":
	case "extranet":
		x.Class = model.ClassExtranet
	default:
		r.bad("class", "%q is not extranet: an interface has that class, or none", class)
	}
	for _, s := range r.list("addresses") {
		text, _, _ := strings.Cut(s, "/")
		a, err := netip.ParseAddr(text)
		if err != nil || a.Zone() != "" {
			r.bad("addresses", "%q is not an address, such as 192.0.2.1", s)
			continue
		}
		x.Addresses = append(x.Addresses, a.Unmap())
	}
	d.Interfaces = append(d.Interfaces, x)
}

func circuitRow(d *data, r *row) {
	x := model.ImportedCircuit{Line: r.line, Name: r.needed("name"), Router: r.text("router"), Interface: r.text("interface"), Carrier: r.text("carrier"),
		RateIn: r.rate("rate_in"), RateOut: r.rate("rate_out"), Backup: r.yes("backup"), Internet: r.yes("internet")}
	r.once("name", x.Name)
	if (x.Router == "") != (x.Interface == "") {
		r.bad("interface", "and router go together: give both, or none")
	}
	d.Circuits = append(d.Circuits, x)
}

func organizationRow(d *data, r *row) {
	x := model.ImportedOrganization{Line: r.line, Code: r.needed("code"), Name: r.needed("name"), Parent: r.text("parent")}
	r.once("code", x.Code)
	d.Organizations = append(d.Organizations, x)
}

func labelRow(d *data, r *row) {
	label, text := r.needed("label"), r.needed("range")
	if label == "" || text == "" {
		return
	}
	list, err := settings.ParseRange(text)
	if err != nil {
		r.bad("range", "%s", err)
	}
	for _, p := range list {
		if r.once("range", p.String()) {
			d.Labels = append(d.Labels, model.ImportedLabel{Line: r.line, Label: label, Prefix: p})
		}
	}
}

func serverRow(d *data, r *row) {
	x := model.ImportedServer{Line: r.line, Name: r.needed("application"), PublicAddress: r.address("public_address"), PublicPort: uint16(r.number("public_port", 65535)),
		ServerAddress: r.address("server_address"), ServerPort: uint16(r.number("server_port", 65535)), Site: r.text("site")}
	for _, column := range []string{"public_address", "server_address"} {
		r.needed(column)
	}
	switch s := strings.ToLower(r.needed("protocol")); s {
	case "tcp":
		x.Protocol = 6
	case "udp":
		x.Protocol = 17
	default:
		n, err := strconv.ParseUint(s, 10, 8)
		if err != nil && s != "" {
			r.bad("protocol", "%q is not tcp, udp or a number up to 255", s)
		}
		x.Protocol = uint8(n)
	}
	ports := x.Protocol == 6 || x.Protocol == 17 || x.Protocol == 132 // TCP, UDP and SCTP
	switch {
	case x.Protocol == 0 && r.text("protocol") != "":
		r.bad("protocol", "0 is no protocol of a server: give tcp, udp or a number")
	case (x.PublicPort == 0) != (x.ServerPort == 0):
		r.bad("public_port", "0 means all ports, so both ports are 0, or none is")
	case !ports && x.PublicPort != 0:
		r.bad("public_port", "protocol %d has no ports: give 0 for both", x.Protocol)
	}
	if x.PublicAddress.IsValid() && x.PublicAddress.IsUnspecified() {
		r.bad("public_address", "%s is no address that anybody can reach", x.PublicAddress)
	}
	if x.PublicAddress.IsValid() && x.ServerAddress.IsValid() && x.PublicAddress.Is4() != x.ServerAddress.Is4() {
		r.bad("server_address", "is of another IP version than the public one")
	}
	r.once("public_address", strconv.Itoa(int(x.Protocol)), x.PublicAddress.String(), strconv.Itoa(int(x.PublicPort)))
	if x.PublicAddress.IsValid() && x.ServerAddress.IsValid() {
		d.Servers = append(d.Servers, x)
	}
}

// none is the word that clears a value on purpose, in a file of ranges.
const none = "none"

// said gives nil for an empty cell, and an empty text for the word none.
func (r *row) said(column string) *string {
	s := r.text(column)
	switch s {
	case "":
		return nil
	case none:
		s = ""
	}
	return &s
}

func rangeRow(d *data, r *row) {
	text := r.needed("prefix")
	if text == "" {
		return
	}
	prefixes, err := settings.ParseRange(text)
	if err != nil {
		r.bad("prefix", "%s", err)
	}
	e := entry{line: r.line, Entry: settings.Entry{SourceRange: model.SourceRange{Site: r.said("site"), Organization: r.said("organization"), Function: r.said("function")}, Reason: r.text("reason")}}
	if s := r.text("scope"); s != "" {
		e.Scope = new(model.Scope)
		if s != none { // the zero value clears it
			if err := e.Scope.UnmarshalText([]byte(s)); err != nil {
				r.bad("scope", "%s", err)
			}
		}
	}
	list := r.class(&e)
	switch e.Overrule = r.text("overrule"); e.Overrule {
	case "", "fields", "all":
	default:
		r.bad("overrule", "%q is not fields or all", e.Overrule)
	}
	day := r.text("expires")
	e.Expires, _ = time.Parse(time.DateOnly, day) // words says what is wrong with it
	for _, s := range r.list("tags") {
		key, value, ok := strings.Cut(s, "=")
		if key = strings.TrimSpace(key); !ok || key == "" {
			r.bad("tags", "%q is not key=value", s)
			continue
		}
		if e.Tags == nil {
			e.Tags = map[string]string{}
		}
		if value = strings.TrimSpace(value); value == none {
			value = ""
		}
		e.Tags[key] = value
	}
	r.words(apitypes.RangeEntryInput{Function: or(e.Function), Reason: e.Reason, Expires: day, Tags: e.Tags})
	reason := e.Reason
	if len(list) > 0 { // everybody can read the ranges, and a reason or a tag can give an investigation away
		reason = strings.Join(append([]string{e.Reason}, r.list("tags")...), " ")
		e.Reason, e.Tags = "", nil
	}
	if d.watched == nil {
		d.watched = []watched{} // a whole file of ranges can also say that there are none of these
	}
	says := len(list) == 0 || e.Site != nil || e.Scope != nil || e.Class != nil || e.Organization != nil || e.Function != nil
	for _, p := range prefixes {
		r.once("prefix", p.String())
		if e.Prefix = p; says {
			d.entries = append(d.entries, e)
		}
		for _, class := range list {
			d.watched = append(d.watched, watched{line: r.line, prefix: p.String(), class: class, reason: strings.TrimSpace(reason), expires: day})
		}
	}
}

// words checks what a range says in words of its own, by the rules of the form.
func (r *row) words(in apitypes.RangeEntryInput) {
	wrong, err := settings.WrongWords(in)
	if err != nil {
		r.bad("", "%s", err)
	}
	for _, m := range wrong {
		r.bad(m.Field, "%s", m.Message)
	}
}

// class reads the classes of a range. Those that only some may see go to the list of watched and threat ranges.
func (r *row) class(e *entry) (restricted []string) {
	s := r.text("class")
	if s == "" {
		return nil
	}
	c := new(model.Class)
	if s != none {
		if err := c.UnmarshalText([]byte(s)); err != nil {
			r.bad("class", "%s", err)
			return nil
		}
	}
	for _, one := range []model.Class{model.ClassWatched, model.ClassThreat} {
		if *c&one != 0 {
			restricted = append(restricted, one.String())
		}
	}
	if *c = c.ForReader(); *c != 0 || s == none {
		e.Class = c
	}
	return restricted
}
