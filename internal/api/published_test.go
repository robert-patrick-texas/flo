package api

import (
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestAnOperatorKeepsThePublishedServers: an operator adds a server, changes it and ends it, and the audit has each of these with
// their name. To delete one stays with the admins.
func TestAnOperatorKeepsThePublishedServers(t *testing.T) {
	b := newBench(t)
	in := apitypes.PublishedServerInput{Name: "Shop", Protocol: 6, PublicAddress: "203.0.113.20", PublicPort: 443, ServerAddress: "198.18.3.5", ServerPort: 8443}
	b.wants(b.reader, "POST", "/published-servers", in, 403, "refused")
	one := made[apitypes.PublishedServer](b, b.operator, "POST", "/published-servers", in)
	path := "/published-servers/" + text(one.Id)
	in.Name = "Web shop"
	b.wants(b.reader, "PUT", path+"?revision=1", in, 403, "refused")
	made[apitypes.PublishedServer](b, b.operator, "PUT", path+"?revision=1", in)
	in.To = one.From.Add(time.Hour)
	if ended := made[apitypes.PublishedServer](b, b.operator, "PUT", path+"?revision=2", in); !ended.To.Equal(in.To) || !ended.From.Equal(one.From) {
		t.Errorf("it holds from %v to %v", ended.From, ended.To)
	}
	b.wants(b.operator, "DELETE", path+"?revision=3", nil, 403, "refused")
	got := ""
	for _, line := range made[listOf[apitypes.AuditEntry]](b, b.admin, "GET", "/audit?kind=published-server", nil).Items {
		got = line.By + " " + line.Action + " " + line.Name + "\n" + got
	}
	if want := "Example operator created Shop\nExample operator changed Web shop\nExample operator changed Web shop\n"; got != want {
		t.Errorf("the audit has\n%swant\n%s", got, want)
	}
}

// TestTheFileHasEachServerThatHolds: an import of a whole file ends each server that it leaves out. So the file has one that ends next week,
// and none that ended.
func TestTheFileHasEachServerThatHolds(t *testing.T) {
	b := newBench(t)
	now := time.Now().UTC()
	for i, to := range []time.Time{{}, now.Add(7 * 24 * time.Hour), now.Add(-time.Hour)} {
		in := apitypes.PublishedServerInput{Name: "Server " + text(int64(i)), Protocol: 6, PublicAddress: "203.0.113.20", PublicPort: 443 + int64(i), ServerAddress: "198.18.3.5", ServerPort: 8443, From: now.Add(-48 * time.Hour), To: to}
		made[apitypes.PublishedServer](b, b.operator, "POST", "/published-servers", in)
	}
	file := string(b.send(b.admin, "GET", "/csv/published-servers", nil).body)
	for name, want := range map[string]bool{"Server 0": true, "Server 1": true, "Server 2": false} {
		if strings.Contains(file, name) != want {
			t.Errorf("%s is in the file: %v, want %v", name, !want, want)
		}
	}
}

// TestTheTrafficOfAPublishedServer: "Show traffic" beside a server asks with these terms (web/src/routes/published-servers). They hold what
// came to its port and what left from there, and nothing of its other ports.
func TestTheTrafficOfAPublishedServer(t *testing.T) {
	w := newWorld(t)
	w.carry(flow{"198.18.1.10", "198.18.3.5", "S01 hosts", 50000, 700}, flow{"198.18.3.5", "198.18.1.10", "DC1 hosts", 443, 500},
		flow{"198.18.1.10", "198.18.3.5", "S01 hosts", 443, 300}, flow{"198.18.1.10", "203.0.113.9", "S01 hosts", 50000, 200})
	got := made[model.Answer](w.bench, w.reader, "POST", "/query", model.Query{View: "counted", Kind: "total", Measure: "bytes", Time: model.TimeRange{Last: "6h"}, Selection: []model.Term{
		{Field: "protocol", Op: "is", Values: []string{"6"}}, {Field: "near.port", Op: "is", Values: []string{"50000"}}, {Field: "near.host", Op: "is", Values: []string{"198.18.3.5"}}}})
	is(t, "what came in", got.Total.In, 700)
	is(t, "what went out", got.Total.Out, 500)
}
