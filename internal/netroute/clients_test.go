package netroute_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/broker"
	"github.com/Andrea-Cavallo/adOmnia/internal/grpc"
	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/kafka"
	"github.com/Andrea-Cavallo/adOmnia/internal/netroute"
	"github.com/Andrea-Cavallo/adOmnia/internal/nettools"
	"github.com/Andrea-Cavallo/adOmnia/internal/sse"
	"github.com/Andrea-Cavallo/adOmnia/internal/ws"
)

// Every client must hand the name it was given to the route, unresolved: only the server knows it. A client
// that dials by itself never shows up here.
func TestEveryClientDialsThroughTheRoute(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1") // a proxy of this computer must not be used from the server
	var mu sync.Mutex
	var dialed []string
	netroute.Use("test", func(_ context.Context, network, address string) (net.Conn, error) {
		mu.Lock()
		defer mu.Unlock()
		dialed = append(dialed, network+" "+address)
		return nil, errors.New("recorded")
	})
	t.Cleanup(netroute.UseLocal)
	t.Cleanup(grpc.CloseConnections)
	mux := http.NewServeMux()
	for _, register := range []func(*http.ServeMux){broker.RegisterHandlers, kafka.RegisterHandlers, ws.RegisterHandlers, sse.RegisterHandlers, grpc.RegisterHandlers, nettools.RegisterHandlers} {
		register(mux)
	}
	for _, tc := range []struct{ path, body, address string }{
		{"/broker/rabbitmq/publish", `{"config":{"url":"amqp://u:p@rabbit.srv:5672/","queue":"q"},"body":"x"}`, "rabbit.srv:5672"},
		{"/broker/mqtt/publish", `{"config":{"broker":"tcp://mqtt.srv:1883"},"topic":"t"}`, "mqtt.srv:1883"},
		{"/broker/redis/publish", `{"config":{"addr":"redis.srv:6379"},"channel":"c"}`, "redis.srv:6379"},
		{"/broker/nats/publish", `{"config":{"url":"nats://nats.srv:4222"},"subject":"s"}`, "nats.srv:4222"},
		{"/kafka/topics", `{"brokers":["kafka.srv:9092"]}`, "kafka.srv:9092"},
		{"/ws/connect", `{"url":"ws://ws.srv:81/"}`, "ws.srv:81"},
		{"/sse/connect", `{"url":"http://sse.srv:82/"}`, "sse.srv:82"},
		{"/grpc/reflect", `{"address":"grpc.srv:50051"}`, "grpc.srv:50051"},
		{"/portscan", `{"host":"scan.srv","ports":"22","timeoutMs":200}`, "scan.srv:22"},
		{"/cors", `{"url":"http://cors.srv:83/","origin":"http://x"}`, "cors.srv:83"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			answer := httptest.NewRecorder()
			mux.ServeHTTP(answer, httptest.NewRequestWithContext(ctx, http.MethodPost, tc.path, strings.NewReader(tc.body)))
			mu.Lock()
			defer mu.Unlock()
			if !slices.Contains(dialed, "tcp "+tc.address) {
				t.Fatalf("not dialed through the route: %v (%d %s)", dialed, answer.Code, answer.Body)
			}
		})
	}
	httpexec.Execute(`{"method":"GET","url":"http://api.srv:84/","hostsMap":[{"host":"api.srv","ip":"10.1.2.3","enabled":true}]}`)
	if mu.Lock(); !slices.Contains(dialed, "tcp 10.1.2.3:84") {
		t.Errorf("the hosts map is not applied on the route: %v", dialed)
	}
	mu.Unlock()
}

// A server that went away must not look like a closed port, nor let the request leave from here.
func TestUnavailableRouteIsAnError(t *testing.T) {
	netroute.Use("gone", func(context.Context, string, string) (net.Conn, error) { return nil, netroute.ErrUnavailable })
	t.Cleanup(netroute.UseLocal)
	local := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("the request left from this computer") }))
	defer local.Close()
	if out := httpexec.Execute(`{"method":"GET","url":"` + local.URL + `"}`); !strings.Contains(out, "not connected") {
		t.Errorf("response = %s", out)
	}
	mux := http.NewServeMux()
	nettools.RegisterHandlers(mux)
	answer := httptest.NewRecorder()
	mux.ServeHTTP(answer, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/portscan", strings.NewReader(`{"host":"127.0.0.1","ports":"1-3"}`)))
	if answer.Code != http.StatusBadGateway {
		t.Errorf("scan = %d %s", answer.Code, answer.Body)
	}
}
