package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/client"
	"github.com/robert-patrick-texas/flo/internal/mockapi"
)

const madeUpPath = `{"differ":true,"settles_seconds":900,"changes":[{"at":"2026-12-26T14:20:00Z","direction":"out","from":[{"kind":"router","id":"1","name":"s01-wan-r01"}],"to":[{"kind":"router","id":"1","name":"s01-wan-r01"},{"kind":"router","id":"2","name":"dc1-hub-r01"}]}],
"out":{"inferred":"From next hops and the addresses of interfaces.","hops":[{"router":{"kind":"router","id":"1","name":"s01-wan-r01"},"site":{"kind":"site","id":"101","name":"S01"},"in_interface":{"kind":"interface","id":"501","name":"Te0/0/1"},"out_interface":{"kind":"interface","id":"502","name":"Te0/0/0"},"bytes":6000,"share":1,"sure":true,"beside":false,"only":false},
{"router":{"kind":"router","id":"2","name":"dc1-hub-r01"},"site":{"kind":"site","id":"201","name":"DC1"},"in_interface":{"kind":"interface","id":"503","name":"Te0/0/0"},"out_interface":{"kind":"interface","id":"0","name":"ifIndex7"},"bytes":3000,"share":0.5,"sure":false,"beside":false,"only":true},
{"router":{"kind":"router","id":"3","name":"dc1-hub-r02"},"site":{"kind":"site","id":"201","name":"DC1"},"in_interface":{"kind":"interface","id":"504","name":"Te0/0/0"},"out_interface":{"kind":"interface","id":"505","name":"Te0/0/1"},"bytes":2000,"share":0.33,"sure":true,"beside":true,"only":true,"little":true}]},
"in":{"inferred":"No router saw this direction.","hops":[]},
"info":{"from":"2026-12-26T14:00:00Z","to":"2026-12-26T14:58:00Z","resolution":"records","settings_version":57,"newest":"2026-12-26T14:59:20Z","age_seconds":40,"demo":false,"coverage":{"status":"complete","share":1,"lost":0,"silent":[],"notes":[]}}}`

func TestPathCommand(t *testing.T) {
	for _, c := range []struct {
		args, near, far string
		terms           int
	}{{"path S01 S02", "site/101", "site/102", 0}, {"path 192.0.2.25 outside --port 443,445 --search app:backup", "192.0.2.25", "site/1", 2}} {
		var sent apitypes.PathQuery
		out, errOut, code := runOver(t, routes{"POST /path": keeps(t, &sent, says(http.StatusOK, madeUpPath))}, "", "", strings.Fields(c.args)...)
		if code != 0 || errOut != "" || sent.Near != c.near || sent.Far != c.far || sent.Time.Last != "1h" || len(sent.Selection) != c.terms {
			t.Errorf("%s: exit %d %s, sent %+v", c.args, code, errOut, sent)
		}
		holds(t, c.args, out, "s01-wan-r01  S01", "ifIndex7", "3.00 kB", "50%", "no\n", "Way out, "+strings.Fields(c.args)[1]+" to "+strings.Fields(c.args)[2]+": From next hops", "Way in, "+strings.Fields(c.args)[2]+" to "+strings.Fields(c.args)[1]+": No router saw",
			"out      2  dc1-hub-r01", "out      2  dc1-hub-r02", "The two ways use different routers, for all of the traffic or for a large part. Only on the way out: dc1-hub-r01. Mostly on the way out: dc1-hub-r02.", "when the new one lasts 15m.", "from s01-wan-r01 to s01-wan-r01, dc1-hub-r01.", "100% covered")
	}
	out, _, code := runOver(t, routes{"POST /path": says(http.StatusOK, strings.Replace(madeUpPath, `"differ":true`, `"differ":null`, 1))}, "", "", "path", "S01", "S02")
	if code != 0 || !strings.Contains(out, "is not known") {
		t.Errorf("exit %d\n%s", code, out)
	}
	var focus apitypes.Focus
	differences := `{"items":[{"near":{"kind":"site","id":"101","name":"S01"},"far":{"kind":"site","id":"201","name":"DC1"},"out":[{"kind":"router","id":"1","name":"s01-wan-r01"}],"in":[{"kind":"router","id":"2","name":"s01-wan-r02"}],"out_little":[{"kind":"router","id":"2","name":"s01-wan-r02"}],"in_little":[],"bytes":912345678}]` + madeUpPath[strings.Index(madeUpPath, ",\n\"info\""):]
	out, errOut, code := runOver(t, routes{"POST /path/differences": keeps(t, &focus, says(http.StatusOK, differences))}, "", "", "path", "--last", "2h", "--search", "site:S01", "--port", "443")
	if code != 0 || errOut != "" || focus.Time.Last != "2h" || len(focus.Selection) != 2 {
		t.Errorf("exit %d %s, sent %+v", code, errOut, focus)
	}
	holds(t, "path", out, "A LITTLE OUT", "s01-wan-r01  s01-wan-r02  912 MB  s01-wan-r02")
	out, _, _ = runOver(t, routes{"POST /path/differences": says(http.StatusOK, `{"items":[]`+madeUpPath[strings.Index(madeUpPath, ",\n\"info\""):])}, "", "", "path")
	holds(t, "none", out, "No two sites are known")
	for args, want := range map[string]string{"path S01": "give two ends", "path S01 S0X": "S0X", "path S01 app:backup": "is not a site or a host"} {
		if _, errOut, code := runMock(t, "", strings.Fields(args)...); code != ExitUsage || !strings.Contains(errOut, want) {
			t.Errorf("%s: exit %d, %s", args, code, errOut)
		}
	}
	if help, _, _ := runMock(t, "", "path", "--help"); !strings.Contains(help, "--port ports") || !strings.Contains(help, "only these ports") {
		t.Errorf("the help of --port reads badly:\n%s", help)
	}
}

// byGateways is the answer to the second question about madeUpPath. All of the way in came by one gateway, so its list is empty.
const byGateways = `{"out":[{"gateway":{"kind":"site","id":"201","name":"DC1"},"bytes":3600,"share":0.6,"hops":[
{"router":{"kind":"router","id":"1","name":"s01-wan-r01"},"site":{"kind":"site","id":"101","name":"S01"},"in_interface":{"kind":"interface","id":"501","name":"Te0/0/1"},"out_interface":{"kind":"interface","id":"502","name":"Te0/0/0"},"bytes":3600,"share":1,"sure":true,"beside":false},
{"router":{"kind":"router","id":"2","name":"dc1-hub-r01"},"site":{"kind":"site","id":"201","name":"DC1"},"in_interface":{"kind":"interface","id":"503","name":"Te0/0/0"},"out_interface":{"kind":"interface","id":"0","name":"ifIndex7"},"bytes":3000,"share":0.83,"sure":false,"beside":false},
{"router":{"kind":"router","id":"3","name":"dc1-hub-r02"},"site":{"kind":"site","id":"201","name":"DC1"},"in_interface":{"kind":"interface","id":"504","name":"Te0/0/0"},"out_interface":{"kind":"interface","id":"505","name":"Te0/0/1"},"bytes":600,"share":0.17,"sure":true,"beside":true}]},
{"gateway":{"kind":"site","id":"202","name":"DC2"},"bytes":2280,"share":0.38,"hops":[
{"router":{"kind":"router","id":"1","name":"s01-wan-r01"},"site":{"kind":"site","id":"101","name":"S01"},"in_interface":{"kind":"interface","id":"501","name":"Te0/0/1"},"out_interface":{"kind":"interface","id":"502","name":"Te0/0/0"},"bytes":2280,"share":1,"sure":true,"beside":false}]},
{"gateway":{"kind":"site","id":"0","name":"Not seen"},"bytes":120,"share":0.02,"hops":[
{"router":{"kind":"router","id":"1","name":"s01-wan-r01"},"site":{"kind":"site","id":"101","name":"S01"},"in_interface":{"kind":"interface","id":"501","name":"Te0/0/1"},"out_interface":{"kind":"interface","id":"502","name":"Te0/0/0"},"bytes":120,"share":1,"sure":true,"beside":false}]}],
"in":[],
"info":{"from":"2026-12-26T14:00:00Z","to":"2026-12-26T14:58:00Z","resolution":"records","settings_version":57,"newest":"2026-12-26T14:59:20Z","age_seconds":50,"demo":false,"coverage":{"status":"complete","share":1,"lost":0,"silent":[],"notes":[]}}}`

// severalGateways is madeUpPath with traffic back, where there is a second question to ask.
var severalGateways = strings.NewReplacer(`{"differ"`, `{"by_gateway":true,"differ"`, `"No router saw this direction.","hops":[]`, `"From next hops.","hops":[{"router":{"kind":"router","id":"2","name":"dc1-hub-r01"},"site":{"kind":"site","id":"201","name":"DC1"},
"in_interface":{"kind":"interface","id":"0","name":"ifIndex7"},"out_interface":{"kind":"interface","id":"503","name":"Te0/0/0"},"bytes":9000,"share":1,"sure":true,"beside":false,"only":false}]`).Replace(madeUpPath)

// A way by each gateway is a question of its own, about the minutes of the first answer. What flo prints is the same as when one answer had both.
func TestThePathByEachGateway(t *testing.T) {
	var b strings.Builder
	var first, second apitypes.PathQuery
	both := routes{"POST /path": keeps(t, &first, says(http.StatusOK, severalGateways)), "POST /path/gateways": keeps(t, &second, says(http.StatusOK, byGateways))}
	for _, form := range []string{"table", "csv", "jsonl"} {
		out, errOut, code := runOver(t, both, "", "", "path", "S01", "outside", "--search", "app:backup", "-o", form)
		fmt.Fprintf(&b, "$ flo path S01 outside --search app:backup -o %s\n%s(standard error)\n%s(exit %d)\n\n", form, out, errOut, code)
	}
	sameAsKept(t, "path", b.String())
	if first.Time.Last != "1h" {
		t.Errorf("the first question is about %+v", first.Time)
	}
	if first.Time = (apitypes.TimeRange{From: mockapi.Now.Add(-time.Hour), To: mockapi.Now.Add(-2 * time.Minute)}); !reflect.DeepEqual(first, second) {
		t.Errorf("the second question is %+v, and want %+v", second, first)
	}

	out, errOut, code := runOver(t, both, "", "", "path", "S01", "outside", "-o", "json")
	var got struct {
		apitypes.PathAnswer
		Gateways apitypes.PathGateways
	}
	var want = got
	for text, to := range map[string]any{out: &got, severalGateways: &want.PathAnswer, byGateways: &want.Gateways} {
		if err := json.Unmarshal([]byte(text), to); err != nil {
			t.Fatal(err)
		}
	}
	if code != ExitOK || errOut != "" || !reflect.DeepEqual(got, want) {
		t.Errorf("exit %d %s: the JSON is\n%s", code, errOut, out)
	}
}

// Without the second answer the whole way is there, and the end says that something is missing.
func TestThePathWithoutItsGateways(t *testing.T) {
	never := func(http.ResponseWriter, *http.Request) {
		t.Error("flo asks for the gateways, and there are not several")
	}
	whole, _, _ := runOver(t, routes{"POST /path": says(http.StatusOK, strings.Replace(severalGateways, `"by_gateway":true`, `"by_gateway":false`, 1)), "POST /path/gateways": never}, "", "", "path", "S01", "outside")
	first := routes{"POST /path": says(http.StatusOK, severalGateways)}
	for scene, want := range map[string]int{"state=failed,only=getPathGateways": ExitFailed, "state=refused,only=getPathGateways": ExitRefused} {
		out, errOut, code := runOver(t, first, scene, "", "path", "S01", "outside")
		if code != want || out != whole || !strings.Contains(out, "dc1-hub-r02") || !strings.HasPrefix(errOut, "flo: the way by each gateway is missing: ") {
			t.Errorf("%s: exit %d %s\n%s", scene, code, errOut, out)
		}
		if out, _, code = runOver(t, first, scene, "", "path", "S01", "outside", "-o", "json"); code != want || strings.Contains(out, `"gateways"`) || !strings.Contains(out, `"by_gateway": true`) {
			t.Errorf("%s: exit %d\n%s", scene, code, out)
		}
	}
}

// Who stops flo while it waits for the gateways has the whole way, and reads no words of the program itself.
func TestThePathStoppedHalfWay(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/gateways") {
			stop()
			return
		}
		says(http.StatusOK, severalGateways)(w, r)
	}))
	defer server.Close()
	var out, errOut bytes.Buffer
	code := Run(ctx, &App{Out: &out, Err: &errOut, api: client.Server(server.URL, ""), tz: time.UTC}, []string{"path", "192.0.2.25", "outside"})
	if code != ExitFailed || !strings.Contains(out.String(), "dc1-hub-r02") || errOut.String() != "flo: stopped before the end\n" {
		t.Errorf("exit %d %s\n%s", code, &errOut, &out)
	}
}

// The made-up network has two gateways between a site and the outside: each is a way of its own.
func TestTheGatewaysOfAPathAndOfARanking(t *testing.T) {
	out, errOut, code := runMock(t, "", "path", "S01", "outside")
	if code != ExitOK || errOut != "" {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	holds(t, "path", out, "WAY  GATEWAY", "By gateway: DC1 ")
	out, errOut, code = runMock(t, "", "top", "gateways", "--search", "far.host:203.0.113.49")
	if code != ExitOK || errOut != "" {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	holds(t, "top gateways", out, "SEEN OUTSIDE AS", "192.0.2.10 192.0.2.11", "Its own line", "Not seen: it stayed inside, or no router")
	if out, _, _ = runMock(t, "", "top", "--help"); !strings.Contains(out, "With --host and an outside address, in and out are those of that address.") {
		t.Errorf("the help of top does not say whose in and out they are: %s", out)
	}
	if out, errOut, code = runMock(t, "", "top", "sites,gateways", "-o", "csv"); code != ExitOK || !strings.Contains(out, "gateway_id,seen_as,in,out") {
		t.Errorf("exit %d: %s\n%s", code, errOut, out)
	}
}
