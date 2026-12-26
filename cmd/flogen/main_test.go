package main

import (
	"bytes"
	"net"
	"path/filepath"
	"strings"
	"testing"
)

func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	c := root()
	c.SetArgs(append(args, "--out", t.TempDir()))
	c.SetOut(&out)
	c.SetErr(&out)
	err := c.ExecuteContext(t.Context())
	return out.String(), err
}

func scenario(name string) string { return filepath.Join("../../testdata/scenarios", name+".toml") }

// TestWhatIsRefused: each of these stops before a packet is sent or a database is asked. Nobody listens at the addresses.
func TestWhatIsRefused(t *testing.T) {
	for want, args := range map[string][]string{
		`"database" not set`:         {"history", scenario("history")},
		"1 to 400 days":              {"history", scenario("history"), "--database", "flo_test_none", "--clickhouse", "192.0.2.1:9", "--days", "0"},
		"repeats an hour":            {"history", scenario("flow-01"), "--database", "flo_test_none", "--clickhouse", "192.0.2.1:9"},
		"unknown flag: --now":        {"history", scenario("history"), "--now"},
		"unknown flag: --min":        {"history", scenario("history"), "--minutes", "5"},
		"unknown flag: --loop":       {"history", scenario("history"), "--loopback"},
		"needs --now":                {"send", scenario("case-clock-ahead"), "--loopback"},
		"reach only this host":       {"send", scenario("flow-06"), "--loopback", "--to", "192.0.2.9:2055"},
		"over IPv4 only":             {"send", scenario("flow-06"), "--loopback", "--to", "[::1]:2055"},
		"--minutes must be 1 to 60":  {"files", scenario("hour"), "--minutes", "120"},
		"--minutes must be 1 to 60:": {"files", scenario("hour"), "--minutes", "-5"},
	} {
		if out, err := run(t, args...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v, and the error must say %q\n%s", args, err, want, out)
		}
	}
}

// TestWhatIsSaid: the last lines name what was sent, each record once, and nothing that was not.
func TestWhatIsSaid(t *testing.T) {
	out, err := run(t, "files", scenario("flow-01"))
	if err != nil || !strings.Contains(out, "nothing was sent") || !strings.Contains(out, "flo must show 12000 bytes, 20 packets and 2 flows") {
		t.Errorf("%v: %s", err, out)
	}
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	out, err = run(t, "send", scenario("flow-01"), "--loopback", "--to", c.LocalAddr().String())
	if err != nil || !strings.Contains(out, "flow-01: 4 records in ") {
		t.Errorf("%v: %s", err, out)
	}
}
