// Package config reads /etc/flo/config.toml and /etc/flo/conf.d/*.toml. The file options.toml beside this
// one names every option. A value that is wrong gives an error with its file and its line, and nothing
// starts on it.
package config

import (
	_ "embed"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
)

//go:embed options.toml
var catalogFile string

// Option is one entry of options.toml.
type Option struct {
	Key         string   `toml:"key"`
	Type        string   `toml:"type"`
	Default     any      `toml:"default"`
	Since       string   `toml:"since"`
	Reload      string   `toml:"reload"`
	Description string   `toml:"description"`
	Choices     []string `toml:"choices"`
	Min         any      `toml:"min"`
	Max         any      `toml:"max"`
	Form        string   `toml:"form"`
}

type catalog struct {
	Version int      `toml:"config_version"`
	Options []Option `toml:"options"`
}

var known = readCatalog()

func readCatalog() catalog {
	var c catalog
	if err := toml.Unmarshal([]byte(catalogFile), &c); err != nil {
		panic("options.toml: " + err.Error()) // a test reads it, so no release has this
	}
	return c
}

// Options lists every option in the order of the page.
func Options() []Option { return slices.Clone(known.Options) }

func find(key string) (Option, bool) {
	i := slices.IndexFunc(known.Options, func(o Option) bool { return o.Key == key })
	if i < 0 {
		return Option{}, false
	}
	return known.Options[i], true
}

// checkPrefix refuses an IPv4 network in the form of IPv6 too: it would match nothing.
func checkPrefix(s string) error {
	p, err := netip.ParsePrefix(s)
	if err == nil && p.Addr().Is4In6() {
		err = errors.New("IPv4 in the form of IPv6")
	}
	return err
}

// parse checks a value from a TOML file, and turns it into string, int64, bool, time.Duration or
// []string. A size becomes int64, in bytes.
func (o Option) parse(v any) (any, error) {
	switch o.Type {
	case "bool":
		if b, ok := v.(bool); ok {
			return b, nil
		}
		return nil, fmt.Errorf("must be true or false")
	case "int", "size", "duration":
		return o.parseAmount(v)
	case "text":
		if s, ok := v.(string); ok {
			return s, o.checkText(s)
		}
		return nil, fmt.Errorf("must be text in quotes")
	case "list":
		items, ok := v.([]any)
		if !ok {
			return nil, fmt.Errorf(`must be a list, such as ["a", "b"]`)
		}
		out := make([]string, 0, len(items))
		for _, item := range items {
			s, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("must be a list of texts in quotes")
			}
			if err := o.checkText(s); err != nil {
				return nil, err
			}
			out = append(out, s)
		}
		return out, nil
	}
	return nil, fmt.Errorf("has the type %q, which does not exist", o.Type)
}

func (o Option) parseAmount(v any) (any, error) {
	n, err := amount(o.Type, v)
	if err != nil {
		return nil, err
	}
	for _, limit := range []struct {
		value any
		word  string
		wrong func(int64) bool
	}{{o.Min, "at least", func(l int64) bool { return n < l }}, {o.Max, "at most", func(l int64) bool { return n > l }}} {
		if limit.value == nil {
			continue
		}
		if l, err := amount(o.Type, limit.value); err != nil || limit.wrong(l) {
			return nil, fmt.Errorf("must be %s %v", limit.word, limit.value)
		}
	}
	if o.Type == "duration" {
		return time.Duration(n), nil
	}
	return n, nil
}

// ParseDuration reads a duration of the command line. It has the form of the options, such as "90s" or "30d".
func ParseDuration(s string) (time.Duration, error) {
	v, err := Option{Type: "duration", Min: "1s", Max: "3660d"}.parseAmount(s)
	d, _ := v.(time.Duration)
	return d, err
}

var (
	sizeForm     = regexp.MustCompile(`^(\d{1,9}) ?(B|KB|MB|GB|TB)$`)
	durationForm = regexp.MustCompile(`^(\d{1,9})(s|m|h|d)$`)
	clockForm    = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
	passwordIn   = regexp.MustCompile(`(?i)password\s*=|://[^/@]*:[^/@]*@`)
	versionForm  = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9a-z.]+)?$`)
)

// amount reads an int, a size such as "128 MB" (1 MB is 1,048,576 bytes, as the kernel counts), or a
// duration such as "15m".
func amount(kind string, v any) (int64, error) {
	form, units, example := sizeForm, sizes, `"128 MB"`
	switch kind {
	case "int":
		if n, ok := v.(int64); ok {
			return n, nil
		}
		return 0, fmt.Errorf("must be a whole number, without quotes")
	case "duration":
		form, units, example = durationForm, durations, `"90s", "15m", "12h" or "30d"`
	}
	s, _ := v.(string)
	m := form.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("must be a %s such as %s", kind, example)
	}
	n, _ := strconv.ParseInt(m[1], 10, 64)                                                   // nine digits
	unit := units[slices.IndexFunc(units, func(u unit) bool { return u.name == m[2] })].size // the form has only these
	return min(n, math.MaxInt64/unit) * unit, nil                                            // each size and duration has a max, which refuses what is cut here
}

func (o Option) checkText(s string) error {
	if len(o.Choices) > 0 && !slices.Contains(o.Choices, s) {
		return fmt.Errorf("must be one of: %s", strings.Join(o.Choices, ", "))
	}
	if s == "" {
		if o.Default == "" || o.Form == "" || o.Form == "path" {
			return nil
		}
		return fmt.Errorf("must not be empty")
	}
	var err error
	hint := ""
	switch o.Form {
	case "address":
		_, err = netip.ParseAddrPort(s)
		hint = "an address and a port, such as 192.0.2.1:9000 or [2001:db8::1]:9000"
	case "prefix":
		err = checkPrefix(s)
		hint = "a prefix, such as 192.0.2.0/24 or 2001:db8:42::/48"
	case "connection":
		if passwordIn.MatchString(s) {
			return errors.New("must not hold a password: use the socket of this server, or a .pgpass file") // never the text
		}
	case "url":
		var u *url.URL
		if u, err = url.Parse(s); err == nil && (u.Host == "" || (u.Scheme != "http" && u.Scheme != "https")) {
			err = fmt.Errorf("not http")
		}
		if err == nil && u.User != nil {
			if _, has := u.User.Password(); has {
				return errors.New("must not hold a password: put it in the file that network.proxy_password_file names")
			}
		}
		hint = "an address that starts with http:// or https://"
	case "zone":
		_, err = time.LoadLocation(s)
		if s == "Local" {
			err = fmt.Errorf("not a name")
		}
		hint = "the name of a time zone, such as America/New_York"
	case "path":
		if !filepath.IsAbs(s) {
			err = fmt.Errorf("not absolute")
		}
		hint = "a path that starts with /"
	case "time":
		err = match(clockForm, s)
		hint = "a time of the day, such as 02:00"
	case "version":
		err = match(versionForm, s)
		hint = "a version, such as 1.2.3"
	}
	if err != nil && (o.Form == "url" || o.Form == "path") {
		return errors.New("must be " + hint) // without the text: it can hold a password in the wrong place
	}
	if err != nil {
		return fmt.Errorf("%q must be %s", s, hint)
	}
	return nil
}

func match(form *regexp.Regexp, s string) error {
	if !form.MatchString(s) {
		return fmt.Errorf("another form")
	}
	return nil
}
