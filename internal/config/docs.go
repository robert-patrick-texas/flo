package config

import (
	"fmt"
	"strings"
)

// Markdown writes docs/operations/configuration.md.
func Markdown() string {
	var b strings.Builder
	b.WriteString(`# Options

<!-- Made by make config-docs from internal/config/options.toml. Change that file, not this one. -->

flo reads ` + "`/etc/flo/config.toml`" + `, then each file in ` + "`/etc/flo/conf.d/`" + ` in the order of their names. A later file wins.
An option that is in no file has its default. ` + "`flo config edit`" + ` opens the file and checks it before it saves, and
` + "`flo config show-effective`" + ` shows what is in force and where each value comes from.

A size is a number with B, KB, MB, GB or TB. A duration is a number with s, m, h or d.
`)
	table := ""
	for _, o := range known.Options {
		name, _, _ := strings.Cut(o.Key, ".")
		if name != table {
			fmt.Fprintf(&b, "\n## [%s]\n\n| Option | Default | Allowed | Meaning |\n|---|---|---|---|\n", name)
			table = name
		}
		meaning := o.Description
		if o.Reload == "restart" {
			meaning += " *Needs a restart.*"
		}
		fmt.Fprintf(&b, "| `%s` | `%s` | %s | %s |\n", strings.TrimPrefix(o.Key, name+"."), literal(o.Default), o.allowed(), meaning)
	}
	return b.String()
}

func literal(v any) string {
	switch v := v.(type) {
	case string:
		return `"` + v + `"`
	case []any:
		var items []string
		for _, i := range v {
			items = append(items, literal(i))
		}
		return "[" + strings.Join(items, ", ") + "]"
	}
	return fmt.Sprint(v)
}

func (o Option) allowed() string {
	switch {
	case len(o.Choices) > 0:
		return strings.Join(o.Choices, ", ")
	case o.Min != nil && o.Max != nil:
		return fmt.Sprintf("%v to %v", o.Min, o.Max)
	case o.Form != "":
		return map[string]string{"address": "address:port", "zone": "a time zone", "path": "a path", "url": "http:// or https://", "prefix": "a prefix", "version": "a version", "time": "HH:MM"}[o.Form]
	}
	return o.Type
}
