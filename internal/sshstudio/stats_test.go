package sshstudio

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/netroute"
)

const reading = `5000.25 9000.00
0.10 0.20 0.30 1/200 999
@@
cpu  100 10 50 800 40 5 5 0 30 0
cpu0 50 5 25 400 20 2 3 0 15 0
cpu1 50 5 25 400 20 3 2 0 15 0
intr 1 2 3
@@
MemTotal:       1000 kB
MemFree:         100 kB
MemAvailable:    600 kB
SwapTotal:       200 kB
SwapFree:        150 kB
@@
Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 9 1 0 0 0 0 0 0 9 1 0 0 0 0 0 0
  eth0:1000 1 0 0 0 0 0 0 2000 1 0 0 0 0 0 0
veth12: 7 1 0 0 0 0 0 0 7 1 0 0 0 0 0 0
@@
Filesystem 1024-blocks Used Available Capacity Mounted on
/dev/sda1 100 25 75 25% /
/dev/sda1 100 25 75 25% /var/lib/same
tmpfs 50 0 50 0% /run
/dev/loop3 10 10 0 100% /snap/core
snapfuse 10 10 0 100% /snap/snapd/1
/dev/sdb1 400 100 300 25% /mnt/my data
`

func TestStats(t *testing.T) {
	m, server := connected(t)
	if _, err := m.Stats(profile); err == nil || !strings.Contains(err.Error(), "does not allow") {
		t.Fatalf("commands refused: %v", err)
	}
	server.Exec = func(string) string { return "@@\n@@\n@@\n@@\n" }
	if _, err := m.Stats(profile); err == nil || !strings.Contains(err.Error(), "Linux") {
		t.Fatalf("not Linux: %v", err)
	}
	server.Exec = func(string) string { return reading }
	got, err := m.Stats(profile)
	want := Stats{
		Uptime: 5000.25, Load: "0.10 0.20 0.30", Cores: 2, CPUBusy: 170, CPUTotal: 1010,
		MemTotal: 1000 * 1024, MemUsed: 400 * 1024, SwapTotal: 200 * 1024, SwapUsed: 50 * 1024, Received: 1000, Sent: 2000,
		Disks: []Disk{{"/", 100 * 1024, 25 * 1024}, {"/mnt/my data", 400 * 1024, 100 * 1024}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, %v\nwant %+v", got, err, want)
	}
}

// API requests leave from the server; after a lost connection they fail instead of leaving from here.
func TestRequestsStartFromTheServer(t *testing.T) {
	m, server := connected(t)
	t.Cleanup(netroute.UseLocal)
	hits := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits++; _, _ = w.Write([]byte("hello-from-api")) }))
	defer api.Close()
	if _, err := m.RouteRequests("other"); err == nil || netroute.ID() != "" {
		t.Fatalf("unknown server: %v, route %q", err, netroute.ID())
	}
	if route, err := m.RouteRequests(profile); err != nil || route != netroute.ID() {
		t.Fatalf("route %q, %v", route, err)
	}
	request := `{"method":"GET","url":"` + api.URL + `"}`
	if out := httpexec.Execute(request); !strings.Contains(out, "hello-from-api") || hits != 1 {
		t.Fatalf("%d hits, %s", hits, out)
	}
	server.DropAll()
	eventually(t, "lost connection", func() bool { return m.State().Connections[0].State == Closed })
	if out := httpexec.Execute(request); !strings.Contains(out, "not connected") || hits != 1 {
		t.Fatalf("after the loss: %d hits, %s", hits, out)
	}
}
