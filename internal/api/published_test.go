package api

import (
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestTheFileHasEachServerThatHolds: an import of a whole file ends each public address that it leaves out. So the file has one that ends next week,
// and none that ended. The file of all servers has none that ended either.
func TestTheFileHasEachServerThatHolds(t *testing.T) {
	b := newBench(t)
	now := time.Now().UTC()
	for i, to := range []time.Time{{}, now.Add(7 * 24 * time.Hour), now.Add(-time.Hour)} {
		in := entry("198.18.3."+text(int64(i)), 6, 8443, "203.0.113.20")
		in.PublicPort += int64(i)
		made[apitypes.EnterpriseServer](b, b.operator, "POST", "/enterprise-servers", apitypes.EnterpriseServerInput{Name: "Server " + text(int64(i)), From: now.Add(-48 * time.Hour), To: to, Entries: []apitypes.ServerEntryInput{in}})
	}
	for _, kind := range []string{"published-servers", "servers"} {
		file := string(b.send(b.admin, "GET", "/csv/"+kind, nil).body)
		for name, want := range map[string]bool{"Server 0": true, "Server 1": true, "Server 2": false} {
			if strings.Contains(file, name) != want {
				t.Errorf("%s is in the file %s: %v, want %v", name, kind, !want, want)
			}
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
