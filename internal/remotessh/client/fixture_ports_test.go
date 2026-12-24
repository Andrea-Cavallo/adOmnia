package client

import (
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// END-01: 20 tunnels to an HTTP server on the loopback of the server; none leaves a listener here, and
// Disconnect closes the ones still open.
func TestFixtureEND01TunnelCycles(t *testing.T) {
	key, helpers := fixture(t)
	m := trusted(t, key, helpers, targetA)
	id := m.Statuses()[0].ConnectionID
	t.Cleanup(func() { m.Disconnect(id); waitNoHelper(t, targetA) })
	s := openShells(t, m, "/home/dev/project")
	s.invoke("SetToolAuthorization", s.session, true)
	shell := s.open("")
	const port = 18099
	// perl is part of git's dependencies on Debian: a loopback HTTP server without installing anything.
	s.run(shell, `perl -MIO::Socket::INET -e '$l=IO::Socket::INET->new(LocalAddr=>"127.0.0.1:18099",Listen=>9,ReuseAddr=>1) or die; print "re","ady\n"; $|=1; while($c=$l->accept){while(<$c>){last if /^\r?$/} print $c "HTTP/1.0 200 OK\r\n\r\nfrom-a"; close $c}'`, "ready")
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	get := func(local int) {
		t.Helper()
		response, err := client.Get("http://127.0.0.1:" + strconv.Itoa(local))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if body, err := io.ReadAll(response.Body); err != nil || string(body) != "from-a" {
			t.Fatalf("body %q %v", body, err)
		}
	}
	for range 20 {
		opened := mustOpenTunnel(t, m, s.session, port)
		if opened.Error != "" {
			t.Fatalf("tunnel = %+v", opened)
		}
		get(opened.LocalPort)
		if err := m.CloseTunnel(s.session, opened.LocalPort); err != nil {
			t.Fatal(err)
		}
		checkFree(t, opened.LocalPort)
	}

	// A port taken here is never shared: a free one is proposed.
	taken, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	result, err := m.OpenTunnel(t.Context(), s.session, port, 0)
	_ = taken.Close()
	if err != nil || result.Tunnel != nil || result.SuggestedPort == 0 {
		t.Fatalf("collision = %+v %v", result, err)
	}

	last := mustOpenTunnel(t, m, s.session, port)
	dead := mustOpenTunnel(t, m, s.session, 18100)
	if !strings.Contains(dead.Error, "18100") {
		t.Fatalf("closed server port = %+v", dead)
	}
	m.Disconnect(id)
	checkFree(t, last.LocalPort)
	checkFree(t, dead.LocalPort)
}
