package client

import (
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/loadtest"
	"github.com/Andrea-Cavallo/adOmnia/internal/netroute"
)

// RTE-01: with no folder open, a request to localhost and to a name only the server knows is answered by the
// server; a lost connection fails instead of leaving from this computer, and a Reconnect brings the route back.
func TestFixtureRTE01RequestsStartFromTheServer(t *testing.T) {
	key, helpers := fixture(t)
	m := trusted(t, key, helpers, targetA)
	id := m.Statuses()[0].ConnectionID
	t.Cleanup(func() { m.Disconnect(id); waitNoHelper(t, targetA) })
	if err := m.RouteRequests("unknown"); err == nil {
		t.Fatal("route to an unknown connection accepted")
	}
	if err := m.RouteRequests(id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(netroute.UseLocal)
	const port = 18111
	serve := `$SIG{CHLD}="IGNORE"; $l=IO::Socket::INET->new(LocalPort=>18111,Listen=>99,ReuseAddr=>1) or die; while($c=$l->accept){if(fork){close $c; next} $n=0; while(<$c>){$n=$1 if /^content-length: (\d+)/i; last if /^\r?$/} read $c,$b,$n; print $c "HTTP/1.0 200 OK\r\n\r\nfrom-a:".unpack("H*",$b); close $c; exit}`
	dockerExec(t, targetA, fmt.Sprintf(`nohup perl -MIO::Socket::INET -e '%s' >/dev/null 2>&1 & echo $! >/tmp/rte01.pid; sleep 1`, serve))
	t.Cleanup(func() { dockerExec(t, targetA, "kill $(cat /tmp/rte01.pid)") })
	send := func(host, body string) httpexec.HTTPExecResponse {
		t.Helper()
		request, err := json.Marshal(httpexec.HTTPExecRequest{Method: "POST", URL: fmt.Sprintf("http://%s:%d/", host, port), BodyBase64: body, TimeoutMs: 10000})
		if err != nil {
			t.Fatal(err)
		}
		var out httpexec.HTTPExecResponse
		if err := json.Unmarshal([]byte(httpexec.Execute(string(request))), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	hostname := dockerExec(t, targetA, "hostname")
	for _, host := range []string{"localhost", "127.0.0.1", hostname} {
		if out := send(host, base64.StdEncoding.EncodeToString([]byte{0, 0xff})); out.Error != nil || out.Body != "from-a:00ff" {
			t.Fatalf("%s: %+v %+v", host, out, out.Error)
		}
	}
	if out := send("no-such-host.invalid", ""); out.Error == nil || !strings.Contains(out.Error.Message, "from the SSH server") {
		t.Fatalf("unknown name = %+v", out.Error)
	}

	scenario := loadtest.Scenario{Name: "route", Request: &httpexec.HTTPExecRequest{Method: "GET", URL: fmt.Sprintf("http://localhost:%d/", port)}}
	scenario.Workload = loadtest.Workload{Executor: loadtest.ExecutorVUs, VUs: 20, Iterations: 400, DurationS: 30}
	result, err := loadtest.Run(t.Context(), scenario, nil)
	if err != nil || result.Failed != 0 || result.Successful != 400 {
		t.Fatalf("load test = %d ok, %d failed, %v", result.Successful, result.Failed, err)
	}
	t.Logf("400 requests over ssh in %.0f ms", result.TotalTimeMs)

	dockerExec(t, targetA, "pkill -f '[a]domnia-remote'")
	for deadline := time.Now().Add(10 * time.Second); m.Statuses()[0].State == StateReady; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the lost connection was not noticed")
		}
	}
	if out := send("localhost", ""); out.Error == nil || !strings.Contains(out.Error.Message, "not connected") {
		t.Fatalf("lost connection = %+v %+v", out, out.Error)
	}
	if _, err := m.Reconnect(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if out := send("localhost", ""); out.Error != nil {
		t.Fatalf("after Reconnect = %+v", out.Error)
	}
}
