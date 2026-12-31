package cli

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// leaves gives the commands that do something. One that has commands of its own can also do something alone, as flo flows: then it has an example.
func leaves(c *cobra.Command) []*cobra.Command {
	var out []*cobra.Command
	if !c.HasSubCommands() || c.Example != "" && c.HasParent() {
		out = append(out, c)
	}
	for _, sub := range c.Commands() {
		if sub.Name() != "completion" && sub.Name() != "help" && !sub.Hidden {
			out = append(out, leaves(sub)...)
		}
	}
	return out
}

// Each example of the help is one that works: the command, its arguments and its options are there.
func TestTheExamplesAreRight(t *testing.T) {
	for _, leaf := range leaves(New(&App{})) {
		if leaf.Short == "" || leaf.Example == "" {
			t.Errorf("%s needs a short text and an example", leaf.CommandPath())
		}
		for line := range strings.Lines(leaf.Example) {
			line, _, _ = strings.Cut(strings.TrimPrefix(strings.TrimSpace(line), "sudo "), " > ")
			if err := typed(words(t, line)[1:]); err != nil {
				t.Errorf("%q: %v", line, err)
			}
		}
	}
}

// typed says what is wrong with a command, without running it.
func typed(args []string) error {
	c, rest, err := New(&App{}).Find(args) // a new one each time: options keep what they were given
	if err != nil {
		return err
	}
	if err := c.ParseFlags(rest); err != nil {
		return err
	}
	if c.HasSubCommands() && c.Example == "" {
		return errors.New("it names no command")
	}
	return c.ValidateArgs(c.Flags().Args())
}

// The design promises these commands. A page that names one that does not work sends people the wrong way.
func TestTheCommandsOfTheDesign(t *testing.T) {
	have := map[string]bool{}
	for _, c := range New(&App{}).Commands() {
		have[c.Name()] = true
	}
	checked := 0
	for _, page := range []string{"components.md", "addresses.md"} {
		text, err := os.ReadFile(filepath.Join("..", "..", "docs", "design", page))
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.Lines(string(text)) {
			if !strings.HasPrefix(line, "flo ") || !have[strings.Fields(line)[1]] { // a sentence, or a command that is still to come
				continue
			}
			checked++
			if err := typed(words(t, strings.TrimSpace(line))[1:]); err != nil {
				t.Errorf("%s: %q: %v", page, strings.TrimSpace(line), err)
			}
		}
	}
	if checked < 20 {
		t.Errorf("only %d commands are in the design: did its pages move?", checked)
	}
}

// words cuts a line as a shell does. An example has double quotes only.
func words(t *testing.T, line string) []string {
	t.Helper()
	parts := strings.Split(line, `"`)
	if len(parts)%2 == 0 {
		t.Fatalf("%q has a quote without its end", line)
	}
	for i := 1; i < len(parts); i += 2 {
		parts[i] = strings.ReplaceAll(parts[i], " ", "\x00")
	}
	out := strings.Fields(strings.Join(parts, ""))
	for i := range out {
		out[i] = strings.ReplaceAll(out[i], "\x00", " ")
	}
	return out
}

func TestTheTabKey(t *testing.T) {
	out, _, code := runMock(t, "", "completion", "bash")
	if code != ExitOK || !strings.Contains(out, "__start_flo") {
		t.Errorf("flo completion bash ended with %d", code)
	}
	// The script of the shell keeps the words that begin with what is typed.
	complete := func(own routes, args ...string) []string {
		out, _, _ := runOver(t, own, "", "", append([]string{cobra.ShellCompNoDescRequestCmd}, args...)...)
		lines := strings.Split(strings.TrimSpace(out), "\n")
		return lines[:len(lines)-1] // the last line is a number for the shell
	}
	for _, c := range []struct {
		args []string
		want string
	}{{[]string{"top", ""}, "talkers " + strings.Join(thingWords(), " ")}, {[]string{"routers", "re"}, "report"}, {[]string{"top", "apps", "--with", ""}, "previous yesterday last-week"}} {
		if got := strings.Join(complete(nil, c.args...), " "); got != c.want {
			t.Errorf("%v offers %q, want %q", c.args, got, c.want)
		}
	}
	var asked apitypes.SearchText
	own := routes{"POST /search/suggest": keeps(t, &asked, says(200, `{"items":[{"ref":{"kind":"circuit","id":"1","name":"S01 main","detail":"Example Carrier"},"text":"circuit:\"S01 main\"","start":0},
		{"ref":{"kind":"site","id":"1","name":"S01"},"text":"site:S01","start":0}]}`))}
	if got := complete(own, "top", "apps", "--circuit", "S02 main,S0"); !slices.Equal(got, []string{"S02 main,S01 main"}) || asked.Text != "circuit:S0" {
		t.Errorf("the circuits are %q, for %q", got, asked.Text)
	}
	own["POST /search/suggest"] = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }
	if got := complete(own, "top", "apps", "--site", "S0"); len(got) != 0 {
		t.Errorf("a server that fails offers %q", got)
	}
}
