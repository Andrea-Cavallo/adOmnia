package broker

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/url"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/netroute"
	mqtt "github.com/eclipse/paho.mqtt.golang"
)

func useBrokerRoute(t *testing.T, dial netroute.DialFunc) {
	t.Helper()
	netroute.Use("broker-test", dial)
	t.Cleanup(netroute.UseLocal)
}

func pipeDial(t *testing.T, called *bool, network, address *string) netroute.DialFunc {
	t.Helper()
	return func(_ context.Context, gotNetwork, gotAddress string) (net.Conn, error) {
		*called = true
		*network = gotNetwork
		*address = gotAddress
		client, server := net.Pipe()
		t.Cleanup(func() {
			_ = client.Close()
			_ = server.Close()
		})
		return client, nil
	}
}

func TestRouteMQTTLeavesLocalConnectionsAlone(t *testing.T) {
	netroute.UseLocal()
	opts := mqtt.NewClientOptions()
	routeMQTT(opts)
	if opts.CustomOpenConnectionFn != nil {
		t.Fatal("local route installed a custom connector")
	}
}

func TestRouteMQTTPlainSchemesUseActiveRoute(t *testing.T) {
	for _, scheme := range []string{"tcp", "mqtt"} {
		t.Run(scheme, func(t *testing.T) {
			var called bool
			var network, address string
			useBrokerRoute(t, pipeDial(t, &called, &network, &address))
			opts := mqtt.NewClientOptions()
			routeMQTT(opts)
			conn, err := opts.CustomOpenConnectionFn(&url.URL{Scheme: scheme, Host: "broker.test:1883"}, *opts)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if _, secure := conn.(*tls.Conn); secure {
				t.Fatalf("%s returned a TLS connection", scheme)
			}
			if !called || network != "tcp" || address != "broker.test:1883" {
				t.Fatalf("dial called=%v network=%q address=%q", called, network, address)
			}
		})
	}
}

func TestRouteMQTTSecureSchemesWrapActiveRouteWithTLS(t *testing.T) {
	for _, scheme := range []string{"ssl", "tls", "mqtts", "mqtt+ssl", "tcps"} {
		t.Run(scheme, func(t *testing.T) {
			var called bool
			var network, address string
			useBrokerRoute(t, pipeDial(t, &called, &network, &address))
			opts := mqtt.NewClientOptions()
			original := &tls.Config{}
			opts.TLSConfig = original
			routeMQTT(opts)
			conn, err := opts.CustomOpenConnectionFn(&url.URL{Scheme: scheme, Host: "broker.test:1883"}, *opts)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if _, secure := conn.(*tls.Conn); !secure {
				t.Fatalf("%s returned %T, want *tls.Conn", scheme, conn)
			}
			if original.ServerName != "" {
				t.Fatal("routeMQTT mutated the caller's TLS config instead of cloning it")
			}
		})
	}
}

func TestRouteMQTTPreservesConfiguredTLSServerName(t *testing.T) {
	var called bool
	var network, address string
	useBrokerRoute(t, pipeDial(t, &called, &network, &address))
	opts := mqtt.NewClientOptions()
	opts.TLSConfig = &tls.Config{ServerName: "preset.example"}
	routeMQTT(opts)
	conn, err := opts.CustomOpenConnectionFn(&url.URL{Scheme: "ssl", Host: "broker.test:1883"}, *opts)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if opts.TLSConfig.ServerName != "preset.example" {
		t.Fatalf("ServerName = %q", opts.TLSConfig.ServerName)
	}
}

func TestRouteMQTTRejectsUnsupportedSchemeBeforeDialing(t *testing.T) {
	var called bool
	var network, address string
	useBrokerRoute(t, pipeDial(t, &called, &network, &address))
	opts := mqtt.NewClientOptions()
	routeMQTT(opts)
	conn, err := opts.CustomOpenConnectionFn(&url.URL{Scheme: "ws", Host: "broker.test:1883"}, *opts)
	if conn != nil || err == nil {
		t.Fatalf("conn=%v err=%v", conn, err)
	}
	if called {
		t.Fatal("unsupported scheme reached the dialer")
	}
}

func TestRouteMQTTPropagatesDialFailure(t *testing.T) {
	dialErr := errors.New("route unavailable")
	useBrokerRoute(t, func(context.Context, string, string) (net.Conn, error) {
		return nil, dialErr
	})
	opts := mqtt.NewClientOptions()
	routeMQTT(opts)
	for _, scheme := range []string{"tcp", "ssl"} {
		conn, err := opts.CustomOpenConnectionFn(&url.URL{Scheme: scheme, Host: "broker.test:1883"}, *opts)
		if conn != nil || !errors.Is(err, dialErr) {
			t.Fatalf("%s: conn=%v err=%v", scheme, conn, err)
		}
	}
}

type deadlineErrorConn struct {
	net.Conn
	err    error
	closed bool
}

func (c *deadlineErrorConn) SetDeadline(time.Time) error {
	return c.err
}

func (c *deadlineErrorConn) Close() error {
	c.closed = true
	return c.Conn.Close()
}

func TestAMQPDialSetsHandshakeDeadlineAndClosesOnFailure(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		var called bool
		var network, address string
		useBrokerRoute(t, pipeDial(t, &called, &network, &address))
		conn, err := amqpDial("tcp", "broker.test:5672")
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if !called || network != "tcp" || address != "broker.test:5672" {
			t.Fatalf("dial called=%v network=%q address=%q", called, network, address)
		}
	})

	t.Run("dial error", func(t *testing.T) {
		dialErr := errors.New("dial failed")
		useBrokerRoute(t, func(context.Context, string, string) (net.Conn, error) {
			return nil, dialErr
		})
		if conn, err := amqpDial("tcp", "broker.test:5672"); conn != nil || !errors.Is(err, dialErr) {
			t.Fatalf("conn=%v err=%v", conn, err)
		}
	})

	t.Run("deadline error closes connection", func(t *testing.T) {
		deadlineErr := errors.New("deadline failed")
		var wrapped *deadlineErrorConn
		useBrokerRoute(t, func(context.Context, string, string) (net.Conn, error) {
			client, server := net.Pipe()
			t.Cleanup(func() { _ = server.Close() })
			wrapped = &deadlineErrorConn{Conn: client, err: deadlineErr}
			return wrapped, nil
		})
		conn, err := amqpDial("tcp", "broker.test:5672")
		if conn != nil || !errors.Is(err, deadlineErr) {
			t.Fatalf("conn=%v err=%v", conn, err)
		}
		if wrapped == nil || !wrapped.closed {
			t.Fatal("connection was not closed after the deadline error")
		}
	})
}
