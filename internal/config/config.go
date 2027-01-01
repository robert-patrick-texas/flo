package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"
	_ "time/tzdata" // a small Ubuntu has no time zones, and flo must know its own

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

// Directory is where the files are on a server.
const Directory = "/etc/flo"

// maxFile is far more than every option with a long value needs.
const maxFile = 1 << 20

// Config holds the options in force.
type Config struct {
	values map[string]any
	from   map[string]string
}

// Problem is one mistake in a file.
type Problem struct {
	File string
	Line int
	Key  string
	Text string
}

func (p Problem) Error() string {
	if p.Key == "" {
		return fmt.Sprintf("%s:%d: %s", p.File, p.Line, p.Text)
	}
	return fmt.Sprintf("%s:%d: %s %s", p.File, p.Line, p.Key, p.Text)
}

// Load reads config.toml in dir and then conf.d/*.toml in the order of their names. A later file wins.
// A file that is not there is no mistake. The error joins every Problem, so that a person sees all of
// them at once.
func Load(dir string) (*Config, error) {
	files, err := filepath.Glob(filepath.Join(dir, "conf.d", "*.toml"))
	if err != nil {
		return nil, err
	}
	c := &Config{values: map[string]any{}, from: map[string]string{}}
	for _, o := range known.Options {
		v, err := o.parse(o.Default)
		if err != nil {
			return nil, fmt.Errorf("the default of %s %w", o.Key, err) // a test loads the defaults
		}
		c.values[o.Key], c.from[o.Key] = v, "default"
	}
	var problems []error
	for _, file := range append([]string{filepath.Join(dir, "config.toml")}, files...) {
		info, err := os.Stat(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.Size() > maxFile {
			return nil, fmt.Errorf("%s is larger than %d bytes: it cannot be a settings file", file, maxFile)
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		for _, p := range c.add(file, data) {
			problems = append(problems, p)
		}
	}
	return c, errors.Join(problems...)
}

// add puts the values of one file over those that are there.
func (c *Config) add(file string, data []byte) []Problem {
	var tree map[string]any
	if err := toml.Unmarshal(data, &tree); err != nil {
		line := 1
		var d *toml.DecodeError
		if errors.As(err, &d) {
			line, _ = d.Position()
		}
		return []Problem{{File: file, Line: line, Text: "is not TOML: " + strings.TrimPrefix(err.Error(), "toml: ")}}
	}
	lines := keyLines(data)
	var problems []Problem
	flatten("", tree, func(key string, v any) {
		p := Problem{File: file, Line: lines[key], Key: key}
		o, ok := find(key)
		if !ok {
			p.Text = "is not an option of flo." + nearest(key)
			problems = append(problems, p)
			return
		}
		value, err := o.parse(v)
		if err != nil {
			p.Text = err.Error()
			problems = append(problems, p)
			return
		}
		c.values[key], c.from[key] = value, fmt.Sprintf("%s:%d", file, p.Line)
	})
	return problems
}

func flatten(prefix string, tree map[string]any, yield func(string, any)) {
	for k, v := range tree {
		if sub, ok := v.(map[string]any); ok {
			flatten(prefix+k+".", sub, yield)
			continue
		}
		yield(prefix+k, v)
	}
}

// keyLines finds the line of each key. The file is TOML without a mistake: add has read it.
func keyLines(data []byte) map[string]int {
	lines := map[string]int{}
	table := ""
	var p unstable.Parser
	p.Reset(data)
	for p.NextExpression() {
		e := p.Expression()
		if e.Kind != unstable.Table && e.Kind != unstable.KeyValue {
			continue
		}
		key, line := "", 0
		for it := e.Key(); it.Next(); {
			part := it.Node()
			if key != "" {
				key += "."
			}
			key += string(part.Data)
			line = 1 + bytes.Count(data[:part.Raw.Offset], []byte("\n"))
		}
		if e.Kind == unstable.Table {
			table = key + "."
			continue
		}
		lines[table+key] = line
	}
	return lines
}

// nearest offers the option that a mistyped key most likely meant.
func nearest(key string) string {
	last := key[strings.LastIndex(key, ".")+1:]
	for _, o := range known.Options {
		if strings.HasSuffix(o.Key, "."+last) {
			return " Did you mean " + o.Key + "?"
		}
	}
	return " flo config new-options lists them all."
}

// Keep puts the values of old back for each option that needs a restart, and names those that differ. A service calls it
// when it reads the options again. Else a new number of the collector would come into force between two parts of a batch.
func (c *Config) Keep(old *Config) (waiting []string) {
	for _, o := range known.Options {
		if o.Reload != "restart" {
			continue
		}
		if !reflect.DeepEqual(c.values[o.Key], old.values[o.Key]) {
			waiting = append(waiting, o.Key)
		}
		c.values[o.Key], c.from[o.Key] = old.values[o.Key], old.from[o.Key]
	}
	return waiting
}

// From says where a value came from: "default", or the file and the line.
func (c *Config) From(key string) string { return c.from[key] }

// get stops the program when code asks for an option that does not exist, or with the wrong type. The
// first test that runs the code finds it.
func get[T any](c *Config, key string) T {
	v, ok := c.values[key].(T)
	if !ok {
		panic(fmt.Sprintf("the option %s is a %T", key, c.values[key]))
	}
	return v
}

func (c *Config) Text(key string) string            { return get[string](c, key) }
func (c *Config) Bool(key string) bool              { return get[bool](c, key) }
func (c *Config) Int(key string) int                { return int(get[int64](c, key)) }
func (c *Config) Size(key string) int64             { return get[int64](c, key) }
func (c *Config) Duration(key string) time.Duration { return get[time.Duration](c, key) }
func (c *Config) List(key string) []string          { return get[[]string](c, key) }

// LongestKept is how long a summary can name a range that has ended.
func (c *Config) LongestKept() time.Duration {
	days := 0
	for _, key := range []string{"retention.flow_days", "retention.minute_days", "retention.hour_days", "retention.range_hour_days", "retention.pair_days"} {
		days = max(days, c.Int(key))
	}
	return time.Duration(days) * 24 * time.Hour
}

// Zone is the time zone of flo.
func (c *Config) Zone() *time.Location {
	zone, err := time.LoadLocation(c.Text("time.zone"))
	if err != nil {
		panic(err) // Load has checked it
	}
	return zone
}
