package broker

import (
	"crypto/tls"
	"errors"
	"net"
	"net/url"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/netroute"
	mqtt "github.com/eclipse/paho.mqtt.golang"
)

const dialTimeout = 10 * time.Second

// amqpDial is amqp.DefaultDial on the active route: the deadline covers the AMQP handshake, which clears it.
func amqpDial(network, address string) (net.Conn, error) {
	conn, err := netroute.NetDialer{Timeout: dialTimeout}.Dial(network, address)
	if err != nil {
		return nil, err
	}
	if err := conn.SetDeadline(time.Now().Add(dialTimeout)); err != nil {
		_ = conn.Close() // the deadline error is the one to report
		return nil, err
	}
	return conn, nil
}

// routeMQTT makes the client connect from the active route; on this computer the library dials by itself.
func routeMQTT(opts *mqtt.ClientOptions) {
	if netroute.ID() == "" {
		return
	}
	opts.SetCustomOpenConnectionFn(func(uri *url.URL, options mqtt.ClientOptions) (net.Conn, error) {
		secure := false
		switch uri.Scheme {
		case "tcp", "mqtt":
		case "ssl", "tls", "mqtts", "mqtt+ssl", "tcps":
			secure = true
		default:
			return nil, errors.New("MQTT over " + uri.Scheme + " does not go through Remote SSH: use tcp:// or ssl://, or send from this computer")
		}
		conn, err := netroute.NetDialer{Timeout: dialTimeout}.Dial("tcp", uri.Host)
		if err != nil || !secure {
			return conn, err
		}
		config := &tls.Config{MinVersion: tls.VersionTLS12}
		if options.TLSConfig != nil {
			config = options.TLSConfig.Clone()
		}
		if config.ServerName == "" {
			config.ServerName = uri.Hostname()
		}
		return tls.Client(conn, config), nil // the first write runs the handshake
	})
}
