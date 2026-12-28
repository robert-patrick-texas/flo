// Openapi joins the parts of the API contract, contract/openapi/*.yaml, into contract/openapi.json, and
// checks what every part must have. Run it with `make openapi`, which also makes the Go and web types.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"
)

type object = map[string]any

var (
	roles  = []string{"public", "read-only", "operator", "admin"}
	verbs  = []string{"get", "post", "put", "delete"}
	refRex = regexp.MustCompile(`"#/components/(\w+)/(\w+)"`)
)

func main() {
	out := flag.String("out", "contract/openapi.json", "where the joined document goes")
	flag.Parse()
	if err := run("contract/openapi", *out, "bin/openapi-for-go.json"); err != nil {
		fmt.Fprintln(os.Stderr, "openapi:", err)
		os.Exit(1)
	}
}

// run joins the parts of dir into out. forGo gets the same document with hints for the Go types.
func run(dir, out, forGo string) error {
	files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil || len(files) == 0 {
		return fmt.Errorf("no part in %s: run this in the root of the repository", dir)
	}
	paths, components := object{}, object{}
	for _, file := range files {
		if err := addPart(file, paths, components); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
	}
	doc := object{
		"openapi": "3.0.3",
		"info": object{
			"title": "flo", "version": "1", "license": object{"name": "Apache-2.0"},
			"description": "The API of flo. The web pages, the command line and the text interface use it too. Times are in UTC. x-role is the least role that a route needs, and x-display says that a wall screen may use it.",
		},
		"servers":    []any{object{"url": "/api/v1"}},
		"security":   []any{object{"session": []any{}}, object{"token": []any{}}},
		"paths":      paths,
		"components": components,
	}
	data, err := json.MarshalIndent(doc, "", " ")
	if err != nil {
		return err
	}
	if err := checkRefs(data, components); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(forGo), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(out, append(data, '\n'), 0o644); err != nil {
		return err
	}
	addGoHints(doc)
	hints, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return os.WriteFile(forGo, hints, 0o644)
}

// addGoHints tells oapi-codegen two things that the document says already, in its own words. A value that
// can be null becomes a pointer, so that "no data" never turns into 0. A date stays text.
func addGoHints(v any) {
	switch v := v.(type) {
	case object:
		if v["nullable"] == true {
			v["x-go-type-skip-optional-pointer"] = false
		}
		if v["format"] == "date" {
			v["x-go-type"] = "string"
		}
		for _, x := range v {
			addGoHints(x)
		}
	case []any:
		for _, x := range v {
			addGoHints(x)
		}
	}
}

func addPart(file string, paths, components object) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var part struct {
		Paths      object            `yaml:"paths"`
		Components map[string]object `yaml:"components"`
	}
	if err := yaml.Unmarshal(data, &part); err != nil {
		return err
	}
	area := strings.TrimSuffix(filepath.Base(file), ".yaml")
	for path, item := range part.Paths {
		if paths[path] != nil {
			return fmt.Errorf("the path %s is in another part too", path)
		}
		if err := checkPath(area, path, item.(object)); err != nil {
			return err
		}
		paths[path] = item
	}
	for kind, things := range part.Components {
		all, _ := components[kind].(object)
		if all == nil {
			all = object{}
			components[kind] = all
		}
		for name, thing := range things {
			if all[name] != nil {
				return fmt.Errorf("%s %s is in another part too", kind, name)
			}
			all[name] = thing
		}
	}
	return nil
}

func checkPath(area, path string, item object) error {
	for verb, v := range item {
		op, _ := v.(object)
		at := strings.ToUpper(verb) + " " + path
		role, _ := op["x-role"].(string)
		tags, _ := op["tags"].([]any)
		responses, _ := op["responses"].(object)
		switch {
		case !slices.Contains(verbs, verb):
			return fmt.Errorf("%s: use one of %v", at, verbs)
		case op["operationId"] == nil || op["summary"] == nil:
			return fmt.Errorf("%s needs an operationId and a summary", at)
		case !slices.Contains(roles, role):
			return fmt.Errorf("%s needs x-role: one of %v", at, roles)
		case len(tags) != 1 || tags[0] != area:
			return fmt.Errorf("%s needs tags: [%s], the name of its file", at, area)
		case responses["default"] == nil:
			return fmt.Errorf("%s needs the default response", at)
		}
	}
	return nil
}

// checkRefs finds names that no part has, and names that nobody uses.
func checkRefs(data []byte, components object) error {
	used := map[string]bool{}
	for _, m := range refRex.FindAllSubmatch(data, -1) {
		kind, name := string(m[1]), string(m[2])
		if all, _ := components[kind].(object); all[name] == nil {
			return fmt.Errorf("no part has %s/%s, and something uses it", kind, name)
		}
		used[kind+"/"+name] = true
	}
	for _, kind := range slices.Sorted(maps.Keys(components)) {
		for _, name := range slices.Sorted(maps.Keys(components[kind].(object))) {
			if kind != "securitySchemes" && !used[kind+"/"+name] {
				return fmt.Errorf("nothing uses %s/%s: take it out", kind, name)
			}
		}
	}
	return nil
}
