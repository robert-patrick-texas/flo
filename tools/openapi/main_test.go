package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const good = `
paths:
  /things:
    get:
      operationId: listThings
      summary: List things
      tags: [things]
      x-role: read-only
      responses:
        "200": {description: Done, content: {application/json: {schema: {$ref: "#/components/schemas/Thing"}}}}
        default: {description: Not done}
components:
  schemas:
    Thing: {type: object, properties: {size: {type: number, nullable: true}}}
`

func join(t *testing.T, parts map[string]string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	for name, text := range parts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	forGo := filepath.Join(dir, "go.json")
	err := run(dir, filepath.Join(dir, "all.json"), forGo)
	text, _ := os.ReadFile(forGo) // not there after an error
	return string(text), err
}

func TestAValueThatCanBeNullIsAPointerInGo(t *testing.T) {
	text, err := join(t, map[string]string{"things.yaml": good})
	if err != nil || !strings.Contains(text, `"x-go-type-skip-optional-pointer":false`) {
		t.Errorf("got %v and %s", err, text)
	}
}

func TestAPartWithAMistakeStops(t *testing.T) {
	for want, parts := range map[string]map[string]string{
		"needs x-role":              {"things.yaml": strings.Replace(good, "x-role: read-only", "x-role: king", 1)},
		"needs tags: [other]":       {"other.yaml": good},
		"needs the default":         {"things.yaml": strings.Replace(good, "default:", "\"500\":", 1)},
		"no part has schemas/Thing": {"things.yaml": strings.Replace(good, "    Thing:", "    Think:", 1)},
		"nothing uses schemas/More": {"things.yaml": good + "    More: {type: string}\n"},
		"schemas Thing is in":       {"things.yaml": good, "zoo.yaml": "components: {schemas: {Thing: {type: string}}}"},
	} {
		if _, err := join(t, parts); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}
