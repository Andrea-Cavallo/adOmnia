package devsession

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
)

type covSessionStubListener struct{ closed bool }

func (l *covSessionStubListener) Accept() (net.Conn, error) {
	return nil, errors.New("accept is not implemented by the fake listener")
}
func (l *covSessionStubListener) Close() error {
	l.closed = true
	return nil
}
func (l *covSessionStubListener) Addr() net.Addr { return nil }

func TestCovSessionCaptureToolsValidateKafkaBeforeDial(t *testing.T) {
	manager, _ := covSessionManager(Hooks{})
	id := covSessionStartRun(t, manager, "r", 8080)
	tools := NewCaptureTools(manager)
	manyTopics := make([]string, maxWatchedTopics+1)
	for i := range manyTopics {
		manyTopics[i] = fmt.Sprintf("topic-%d", i)
	}
	tests := []struct {
		name    string
		brokers []string
		topics  []string
		want    string
	}{
		{name: "missing brokers", topics: []string{"orders"}, want: "at least one broker"},
		{name: "missing topics", brokers: []string{"unused"}, want: "at least one broker"},
		{name: "too many topics", brokers: []string{"unused"}, topics: manyTopics, want: "watch at most"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := tools.WatchKafka(id, test.brokers, test.topics); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("WatchKafka error = %v, want text %q", err, test.want)
			}
			if got := tools.Get(id).Kafka; got != nil {
				t.Fatalf("invalid input left a Kafka watch: %+v", got)
			}
		})
	}
}

func TestCovSessionHealthyRejectsInvalidPathBeforeDial(t *testing.T) {
	if healthy(context.Background(), 80, "bad\npath") {
		t.Fatal("invalid health path unexpectedly succeeded")
	}
}

func TestCovSessionSQLProxyClosedServeUsesFakeConnection(t *testing.T) {
	client, server := net.Pipe()
	t.Cleanup(func() {
		_ = client.Close() // in-memory test cleanup
		_ = server.Close() // in-memory test cleanup
	})
	proxy := &SQLProxy{closed: true, conns: map[net.Conn]struct{}{}}
	proxy.serve(client)
	if _, err := client.Write([]byte{1}); err == nil {
		t.Fatal("closed proxy did not close the client connection")
	}
}

func TestCovSessionSQLProxyCloseClosesTrackedFakeConnections(t *testing.T) {
	client, server := net.Pipe()
	t.Cleanup(func() {
		_ = client.Close() // in-memory test cleanup
		_ = server.Close() // in-memory test cleanup
	})
	listener := &covSessionStubListener{}
	proxy := &SQLProxy{
		listener: listener,
		conns:    map[net.Conn]struct{}{client: {}},
	}
	proxy.Close()
	if !listener.closed || !proxy.closed {
		t.Fatalf("proxy close state: listener=%v proxy=%v", listener.closed, proxy.closed)
	}
	if _, err := client.Write([]byte{1}); err == nil {
		t.Fatal("proxy Close did not close the tracked connection")
	}
}
