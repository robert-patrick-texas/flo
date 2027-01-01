package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/doctor"
)

// runHere runs a command that needs no API, with a folder of settings.
func runHere(t *testing.T, config, input string, args ...string) (out, errOut string, code int) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	var o, e bytes.Buffer
	a := &App{In: strings.NewReader(input), Out: &o, Err: &e}
	code = Run(t.Context(), a, append([]string{"--config", dir}, args...))
	return o.String(), e.String(), code
}

func TestConfigValidate(t *testing.T) {
	if out, errOut, code := runHere(t, "[time]\nzone = \"Europe/Berlin\"\n", "", "config", "validate"); code != ExitOK || !strings.Contains(out, "are right") {
		t.Errorf("%d: %s%s", code, out, errOut)
	}
	for text, want := range map[string]string{
		"[time]\nzone = \"Mars\"\nzome = 1\n": "config.toml:",
		"[time]\nzone = \"Mars\"\n":           "config.toml:2: time.zone",
	} {
		if _, errOut, code := runHere(t, text, "", "config", "validate"); code != ExitFailed || !strings.Contains(errOut, want) {
			t.Errorf("%q gives %d: %s, want %s", text, code, errOut, want)
		}
	}
}

// The services start on it, so an update must go on. doctor says that it is a fault.
func TestValidateWarnsOfAProxyThatIsTrusted(t *testing.T) {
	out, errOut, code := runHere(t, "[auth]\ntrusted_sources = [\"127.0.0.0/8\"]\n", "", "config", "validate")
	if code != ExitOK || !strings.Contains(errOut, "WARNING: auth.trusted_sources holds 127.0.0.0/8") || !strings.Contains(out, "are right") {
		t.Errorf("%d: %s%s", code, out, errOut)
	}
}

func TestWarnsOfPagesWithoutTLS(t *testing.T) {
	if out, errOut, code := runHere(t, "[api]\nlisten = \"0.0.0.0:8480\"\n", "", "config", "validate"); code != ExitOK || !strings.Contains(errOut, "WARNING: api.listen is 0.0.0.0:8480") {
		t.Errorf("%d: %s%s", code, out, errOut)
	}
}

// The guides show such commands, and an ordinary user of the server types them.
func TestSettingsThatThisPersonMayNotRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"routers", "list"}, {"config", "validate"}} {
		var o, e bytes.Buffer
		if code := Run(t.Context(), &App{In: strings.NewReader(""), Out: &o, Err: &e}, append([]string{"--config", dir}, args...)); code != ExitRefused || !strings.Contains(e.String(), "put sudo before the command") {
			t.Errorf("%q gives %d: %s", args, code, e.String())
		}
	}
}

func TestAnEditorThatIsNotThere(t *testing.T) {
	for _, name := range []string{"VISUAL", "SUDO_EDITOR"} {
		t.Setenv(name, "")
	}
	t.Setenv("EDITOR", "no-such-editor -w")
	if _, err := (&App{}).inEditor(""); err == nil || !strings.Contains(err.Error(), "sudo apt-get install nano") {
		t.Errorf("%v", err)
	}
}

// Else the name of the first admin is asked again too, and nothing of flo runs meanwhile.
func TestAPasswordIsAskedUntilItIsRight(t *testing.T) {
	var said bytes.Buffer
	a := &App{In: strings.NewReader("short\ncorrect horse battery\ncorrect horse\ncorrect horse battery\ncorrect horse battery\n"), Err: &said}
	if got, err := a.typedPassword(t.Context(), "jsmith", 15); got != "correct horse battery" || err != nil {
		t.Errorf("%q, %v", got, err)
	}
	holds(t, "the questions", said.String(), "Password for jsmith, 15 characters or more: ", "has at least 15 characters", "The two passwords differ.")
	if _, err := a.typedPassword(t.Context(), "jsmith", 15); err == nil {
		t.Error("the end of the input is a password")
	}
}

func TestConfigShow(t *testing.T) {
	const text = "[spool]\nmax_size = \"1536 MB\"\nbatch_time = \"45s\"\n[collector]\nlisten = [\"192.0.2.1:2055\", \"[2001:db8::1]:4739\"]\n"
	out, errOut, code := runHere(t, text, "", "config", "show-effective", "--changed", "-o", "csv")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if code != ExitOK || len(lines) != 4 {
		t.Fatalf("%d:\n%s%s", code, out, errOut)
	}
	for i, want := range []string{"option,value,from", `collector.listen,"192.0.2.1:2055, [2001:db8::1]:4739",`, "spool.max_size,1536 MB,", "spool.batch_time,45s,"} {
		if !strings.HasPrefix(lines[i], want) {
			t.Errorf("line %d is %q, want %q", i, lines[i], want)
		}
	}
	out, _, _ = runHere(t, "", "", "config", "show-effective", "retention.flow", "-o", "jsonl")
	if out != `{"option":"retention.flow_days","value":"10","from":"default"}`+"\n" {
		t.Errorf("one option gives %q", out)
	}
	for _, args := range [][]string{{"nosuchword"}, {"--changed"}} {
		if out, _, _ = runHere(t, "", "", append([]string{"config", "show-effective"}, args...)...); !strings.Contains(out, "No ") {
			t.Errorf("%q finds nothing and does not say so: %q", args, out)
		}
	}
}

func TestConfigNewOptions(t *testing.T) {
	all, _, _ := runHere(t, "", "", "config", "new-options", "-o", "jsonl")
	if n := strings.Count(all, "\n"); n < 50 {
		t.Errorf("it lists %d options", n)
	}
	if out, _, code := runHere(t, "", "", "config", "new-options", "--since", "98.0.0", "-o", "jsonl"); out != "" || code != ExitOK {
		t.Errorf("after the last release: %d, %q", code, out)
	}
	for since, want := range map[string]bool{"0.0.0": true, "v0.0.9": true, "v98.0.0": false} {
		if out, errOut, code := runHere(t, "", "", "config", "new-options", "--since", since, "-o", "jsonl"); code != ExitOK || (out != "") != want {
			t.Errorf("since %s: %d, %d bytes, %s", since, code, len(out), errOut)
		}
	}
	if _, errOut, code := runHere(t, "", "", "config", "new-options", "--since", "1.x"); code != ExitUsage || !strings.Contains(errOut, "1.2.0") {
		t.Errorf("a wrong version gives %d: %s", code, errOut)
	}
}

// Without root, each command that runs the server says so, and changes nothing.
func TestOnlyRootRunsTheServer(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("this test is for a user who is not root")
	}
	for _, args := range [][]string{{"setup", "--yes"}, {"doctor"}, {"backup"}, {"restore", "x", "--yes"}, {"config", "edit"}, {"config", "upgrade"}} {
		_, errOut, code := runHere(t, "", "", args...)
		if code != ExitRefused || !strings.Contains(errOut, "sudo") {
			t.Errorf("flo %s gives %d: %s", strings.Join(args, " "), code, errOut)
		}
		_, errOut, code = runHere(t, "", "", append(args, "--server", "https://flo.example.com")...)
		if code != ExitUsage || !strings.Contains(errOut, "--server") {
			t.Errorf("flo %s for another server gives %d: %s", strings.Join(args, " "), code, errOut)
		}
	}
	out, errOut, code := runHere(t, "", "", "check", "health")
	if code != 3 || !strings.HasPrefix(out, "FLO UNKNOWN - ") || errOut != "" {
		t.Errorf("check health gives %d: %s%s", code, out, errOut)
	}
	for _, form := range []string{"json", "jsonl", "csv"} { // the line of Nagios is none of them
		if out, _, code := runHere(t, "", "", "check", "health", "-o", form); code != 3 || !strings.HasPrefix(out, "FLO UNKNOWN - ") || !strings.Contains(out, "leave out --output") {
			t.Errorf("check health as %s gives %d: %s", form, code, out)
		}
	}
}

func TestConfirm(t *testing.T) {
	for typed, want := range map[string]bool{"y\n": true, "Yes\n": true, "n\n": false, "\n": false, "": false, "yes please\n": false} {
		a := &App{In: strings.NewReader(typed), Err: new(bytes.Buffer)}
		if got := a.confirm(t.Context(), "Go on?"); got != want {
			t.Errorf("%q is %v", typed, got)
		}
	}
	a := &App{In: strings.NewReader("jsmith\r\nthe password\n"), Err: new(bytes.Buffer)}
	first, err1 := a.line(t.Context())
	second, err2 := a.line(t.Context())
	if first != "jsmith" || second != "the password" || err1 != nil || err2 != nil {
		t.Errorf("%q, %q (%v, %v)", first, second, err1, err2)
	}
}

// Ctrl-C ends a question at once, although the read goes on.
func TestCtrlCAtALine(t *testing.T) {
	in, typing := io.Pipe()
	defer typing.Close()
	a := &App{In: in, Err: new(bytes.Buffer)}
	ctx, stop := context.WithCancel(t.Context())
	time.AfterFunc(10*time.Millisecond, stop)
	if a.confirm(ctx, "Go on?") {
		t.Error("Ctrl-C is a yes")
	}
	if text, err := a.line(ctx); err == nil {
		t.Errorf("Ctrl-C gives the line %q", text)
	}
}

func TestTheSummaryOfDoctor(t *testing.T) {
	for want, states := range map[string][]doctor.State{
		"1 fault, 1 warning.":                             {doctor.Fault, doctor.Warning, doctor.OK},
		"0 faults, 2 warnings, and 1 check that failed.":  {doctor.Warning, doctor.Warning, doctor.Unknown},
		"2 faults, 0 warnings, and 2 checks that failed.": {doctor.Fault, doctor.Fault, doctor.Unknown, doctor.Unknown},
	} {
		var findings []doctor.Finding
		for _, s := range states {
			findings = append(findings, doctor.Finding{State: s})
		}
		if notes := findingsTable(findings).Notes; notes[len(notes)-1] != want {
			t.Errorf("%q, want %q", notes[len(notes)-1], want)
		}
	}
}

func TestWhatAChangeNeeds(t *testing.T) {
	for _, c := range []struct {
		change          change
		question, later string
	}{
		{change{}, "Nothing stops", "sudo systemctl reload flod"},
		{change{restart: []string{"node.name", "api.listen"}}, "A restart is needed for node.name, api.listen.", "force: sudo systemctl restart flod"},
		{change{sockets: true, restart: []string{"collector.listen"}}, "That loses the flows", "sudo flo setup --yes, and then sudo systemctl restart flod"},
		{change{restart: []string{"time.zone"}}, "No flow is lost", "sudo flo setup --yes, and then"},
	} {
		if q, l := c.change.question(), c.change.later(); !strings.Contains(q, c.question) || !strings.Contains(l, c.later) {
			t.Errorf("%+v asks %q, and after a no says %q", c.change, q, l)
		}
	}
}
