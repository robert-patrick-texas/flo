package connect

import (
	"fmt"
	"strings"
	"testing"
)

const serverHead = "application,protocol,public_address,public_port,server_address,server_port,site\n"

func TestReadServers(t *testing.T) {
	got, err := ReadServers(strings.NewReader(serverHead + "Partner portal,tcp,198.51.100.80,443,192.0.2.215,8443,DC1\n# a comment\nPublic DNS,udp,198.51.100.53,53,192.0.2.210,53,\n" +
		"'=Mail,132,2001:db8:1::25,0,2001:db8:2::25,0,DC1\n"))
	if err != nil {
		t.Fatal(err)
	}
	servers, _ := said(got)
	same(t, "servers", servers, []string{"Partner portal: 6 198.51.100.80:443 > 192.0.2.215:8443", "Public DNS: 17 198.51.100.53:53 > 192.0.2.210:53", "=Mail: 132 2001:db8:1::25:0 > 2001:db8:2::25:0"})
	if got.Servers[0].Site != "DC1" || got.Servers[1].Site != "" || got.Servers[1].Line != 4 || len(got.Mistakes) != 0 {
		t.Errorf("got %+v, mistakes %v", got.Servers, got.Mistakes)
	}
	if got.Ranges != nil {
		t.Error("the file says nothing of ranges, so the list must be nil")
	}
}

func TestReadServersMistakes(t *testing.T) {
	got, err := ReadServers(strings.NewReader(serverHead +
		"Portal,tcp,198.51.100.80,443,192.0.2.215,8443,DC1\n" +
		"Again,tcp,198.51.100.80,443,192.0.2.216,8443,DC1\n" +
		",icmpx,192.0.2.0/24,70000,fe80::1%eth0,x,\n" +
		"All,tcp,198.51.100.81,0,192.0.2.216,8443,DC1\n"))
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, m := range got.Mistakes {
		all = append(all, fmt.Sprintf("%d %s %s", m.Line, m.Field, m.Message))
	}
	same(t, "mistakes", all, []string{
		"3 public_port is published on line 2 too: keep one of the two",
		`4 public_address "192.0.2.0/24" is not an address, such as 192.0.2.10`,
		`4 public_port "70000" is not a port from 1 to 65535, or 0 for all`,
		`4 server_address "fe80::1%eth0" is not an address, such as 192.0.2.10`,
		`4 server_port "x" is not a port from 1 to 65535, or 0 for all`,
		"4 application must have 1 to 120 plain characters",
		`4 protocol "icmpx" is not a protocol: use tcp, udp or a number up to 255`,
		"5 server_port must be 0 when the public port is 0, and only then: 0 is all ports",
	})
	got, err = ReadServers(strings.NewReader(serverHead + strings.Repeat("Portal,x,x,x,x,x,\n", 5000)))
	if err != nil || len(got.Mistakes) != maxMistakes {
		t.Errorf("a file of mistakes gives %d, and %v", len(got.Mistakes), err)
	}
	for text, want := range map[string]string{"application,protocol\n": "the column public_address is missing", serverHead + "a,b\n": "wrong number of fields", "site;application\n": "column 1 of the first line has a name"} {
		if _, err := ReadServers(strings.NewReader(text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", text, err, want)
		}
	}
}
