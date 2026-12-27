package config

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

type unit struct {
	name string
	size int64
}

// The units of a size and of a duration, the largest first.
var (
	sizes     = []unit{{"TB", 1 << 40}, {"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}, {"B", 1}}
	durations = []unit{{"d", 24 * int64(time.Hour)}, {"h", int64(time.Hour)}, {"m", int64(time.Minute)}, {"s", int64(time.Second)}}
)

// Shown writes the value of an option as it stands in config.toml, without the quotes.
func (c *Config) Shown(o Option) string {
	switch o.Type {
	case "bool":
		return strconv.FormatBool(c.Bool(o.Key))
	case "int":
		return strconv.Itoa(c.Int(o.Key))
	case "size":
		return inUnits(c.Size(o.Key), sizes, " ")
	case "duration":
		return inUnits(int64(c.Duration(o.Key)), durations, "")
	case "list":
		return strings.Join(c.List(o.Key), ", ")
	}
	return c.Text(o.Key)
}

// ShownDefault writes the default of an option in the same way.
func (o Option) ShownDefault() string {
	list, ok := o.Default.([]any)
	if !ok {
		return fmt.Sprint(o.Default)
	}
	words := make([]string, len(list))
	for i, x := range list {
		words[i] = fmt.Sprint(x)
	}
	return strings.Join(words, ", ")
}

// inUnits takes the largest unit that divides a value.
func inUnits(n int64, units []unit, space string) string {
	i := slices.IndexFunc(units, func(u unit) bool { return n >= u.size && n%u.size == 0 })
	if i < 0 {
		return "0" + space + units[len(units)-1].name
	}
	return strconv.FormatInt(n/units[i].size, 10) + space + units[i].name
}
