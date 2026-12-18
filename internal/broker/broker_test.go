package broker

import (
	"encoding/json/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	bolt "go.etcd.io/bbolt"
)

// ─── Helpers ────────────────────────────────────────────────────────────────

func call(t *testing.T, handler http.HandlerFunc, method, target, body string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	handler(rec, httptest.NewRequest(method, target, strings.NewReader(body)))
	out := map[string]any{}
	if strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode %q: %v", rec.Body.String(), err)
		}
	}
	return rec.Code, out
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// closedAddr restituisce un indirizzo locale su cui nessuno ascolta.
func closedAddr(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

func openDB(t *testing.T) *bolt.DB {
	t.Helper()
	database, err := bolt.Open(filepath.Join(t.TempDir(), "broker.db"), 0o600, nil)
	if err != nil {
		t.Fatal(err)
	}
	SetDB(database)
	t.Cleanup(func() {
		_ = database.Close() // può essere già chiuso dal test
		SetDB(nil)
	})
	return database
}

func messages(t *testing.T, out map[string]any) []map[string]any {
	t.Helper()
	raw, _ := out["messages"].([]any)
	result := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("message = %#v", item)
		}
		result = append(result, m)
	}
	return result
}

// ─── Validation shared by every protocol handler ────────────────────────────

func TestHandlersValidateInput(t *testing.T) {
	cases := []struct {
		name    string
		handler http.HandlerFunc
		body    string
		want    string
	}{
		{"rabbit publish url", rabbitPublishHandler, `{}`, "url required"},
		{"rabbit consume queue", rabbitConsumeHandler, `{"config":{"url":"amqp://x"}}`, "url and queue required"},
		{"mqtt publish topic", mqttPublishHandler, `{}`, "topic required"},
		{"mqtt subscribe topic", mqttSubscribeHandler, `{}`, "topic required"},
		{"redis publish channel", redisPublishHandler, `{}`, "channel required"},
		{"redis subscribe channels", redisSubscribeHandler, `{}`, "channels required"},
		{"nats publish subject", natsPublishHandler, `{}`, "subject required"},
		{"nats subscribe subject", natsSubscribeHandler, `{}`, "subject required"},
		{"preset save JSON", brokerPresetsSaveHandler, `{`, "invalid JSON"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if code, _ := call(t, tc.handler, http.MethodGet, "/", tc.body); code != http.StatusMethodNotAllowed {
				t.Fatalf("GET status = %d", code)
			}
			code, out := call(t, tc.handler, http.MethodPost, "/", tc.body)
			if code != http.StatusBadRequest || !strings.Contains(out["error"].(string), tc.want) {
				t.Fatalf("status=%d out=%v, want %q", code, out, tc.want)
			}
			if tc.body != "{" {
				if code, out := call(t, tc.handler, http.MethodPost, "/", "{"); code != http.StatusBadRequest || !strings.Contains(out["error"].(string), "invalid JSON") {
					t.Fatalf("bad JSON: status=%d out=%v", code, out)
				}
			}
		})
	}
}

func TestHandlersReportConnectionFailures(t *testing.T) {
	addr := closedAddr(t)
	cases := []struct {
		name    string
		handler http.HandlerFunc
		body    string
		want    string
	}{
		{"rabbit publish", rabbitPublishHandler, mustJSON(t, RabbitPublishRequest{Config: RabbitConfig{URL: "amqp://guest:guest@" + addr + "/"}}), "connect failed"},
		{"rabbit consume", rabbitConsumeHandler, mustJSON(t, RabbitConsumeRequest{Config: RabbitConfig{URL: "amqp://" + addr + "/", Queue: "q"}}), "connect failed"},
		{"mqtt publish", mqttPublishHandler, mustJSON(t, MQTTPublishRequest{Config: MQTTConfig{Broker: "tcp://" + addr, Username: "u", Password: "p"}, Topic: "t"}), "connect failed"},
		{"mqtt subscribe", mqttSubscribeHandler, mustJSON(t, MQTTSubscribeRequest{Config: MQTTConfig{Broker: "tcp://" + addr}, Topic: "t"}), "connect failed"},
		{"redis publish", redisPublishHandler, mustJSON(t, RedisPublishRequest{Config: RedisConfig{Addr: addr}, Channel: "c"}), "publish failed"},
		{"nats publish", natsPublishHandler, mustJSON(t, NATSPublishRequest{Config: NATSConfig{URL: "nats://" + addr}, Subject: "s"}), "connect failed"},
		{"nats subscribe", natsSubscribeHandler, mustJSON(t, NATSSubscribeRequest{Config: NATSConfig{URL: "nats://" + addr}, Subject: "s"}), "connect failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, out := call(t, tc.handler, http.MethodPost, "/", tc.body)
			if code != http.StatusBadGateway || !strings.Contains(out["error"].(string), tc.want) {
				t.Fatalf("status=%d out=%v, want %q", code, out, tc.want)
			}
		})
	}
}

func TestRedisSubscribeConnectionFailureReturnsEmpty(t *testing.T) {
	body := mustJSON(t, RedisSubscribeRequest{Config: RedisConfig{Addr: closedAddr(t)}, Channels: []string{"c"}, MaxWait: 1, MaxMsgs: 500})
	code, out := call(t, redisSubscribeHandler, http.MethodPost, "/", body)
	if code != http.StatusOK || out["count"] != float64(0) {
		t.Fatalf("status=%d out=%v", code, out)
	}
}

func TestRegisterHandlers(t *testing.T) {
	mux := http.NewServeMux()
	RegisterHandlers(mux)
	for _, path := range []string{"/broker/rabbitmq/publish", "/broker/mqtt/subscribe", "/broker/redis/publish", "/broker/nats/subscribe", "/broker/presets/save"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: status %d", path, rec.Code)
		}
	}
}

// ─── Presets ────────────────────────────────────────────────────────────────

func TestPresetsRoundTrip(t *testing.T) {
	database := openDB(t)

	if code, out := call(t, brokerPresetsListHandler, http.MethodGet, "/", ""); code != http.StatusOK || len(out["presets"].([]any)) != 0 {
		t.Fatalf("empty list = %d %v", code, out)
	}
	if code, out := call(t, brokerPresetsDeleteHandler, http.MethodDelete, "/?id=nothing", ""); code != http.StatusOK || out["ok"] != true {
		t.Fatalf("delete without bucket = %d %v", code, out)
	}

	code, out := call(t, brokerPresetsSaveHandler, http.MethodPost, "/", `{"name":"order","protocol":"nats","content":"{}","headers":{"k":"v"}}`)
	generated, _ := out["id"].(string)
	if code != http.StatusOK || !strings.HasPrefix(generated, "preset-") {
		t.Fatalf("save = %d %v", code, out)
	}
	if code, out := call(t, brokerPresetsSaveHandler, http.MethodPost, "/", `{"id":"fixed","name":"fixed"}`); code != http.StatusOK || out["id"] != "fixed" {
		t.Fatalf("save fixed = %d %v", code, out)
	}
	// Una voce corrotta viene saltata dalla lista.
	if err := database.Update(func(tx *bolt.Tx) error {
		return tx.Bucket(brokerPresetsBucket).Put([]byte("broken"), []byte("{"))
	}); err != nil {
		t.Fatal(err)
	}

	_, out = call(t, brokerPresetsListHandler, http.MethodGet, "/", "")
	presets := out["presets"].([]any)
	if len(presets) != 2 {
		t.Fatalf("presets = %v", presets)
	}

	if code, out := call(t, brokerPresetsDeleteHandler, http.MethodDelete, "/", ""); code != http.StatusBadRequest || out["error"] != "id required" {
		t.Fatalf("delete without id = %d %v", code, out)
	}
	if code, _ := call(t, brokerPresetsDeleteHandler, http.MethodDelete, "/?id=fixed", ""); code != http.StatusOK {
		t.Fatalf("delete = %d", code)
	}
	_, out = call(t, brokerPresetsListHandler, http.MethodGet, "/", "")
	if presets := out["presets"].([]any); len(presets) != 1 || presets[0].(map[string]any)["id"] != generated {
		t.Fatalf("after delete = %v", presets)
	}

	// Database chiuso: salvataggio e cancellazione falliscono con 500.
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	if code, out := call(t, brokerPresetsSaveHandler, http.MethodPost, "/", `{"name":"x"}`); code != http.StatusInternalServerError || !strings.Contains(out["error"].(string), "save failed") {
		t.Fatalf("save on closed db = %d %v", code, out)
	}
	if code, out := call(t, brokerPresetsDeleteHandler, http.MethodDelete, "/?id=x", ""); code != http.StatusInternalServerError || !strings.Contains(out["error"].(string), "delete failed") {
		t.Fatalf("delete on closed db = %d %v", code, out)
	}
}

// ─── Redis ──────────────────────────────────────────────────────────────────

func TestRedisPublishAndSubscribe(t *testing.T) {
	server := miniredis.RunT(t)

	code, out := call(t, redisPublishHandler, http.MethodPost, "/", mustJSON(t, RedisPublishRequest{Config: RedisConfig{Addr: server.Addr()}, Channel: "orders", Message: "hi"}))
	if code != http.StatusOK || out["receivers"] != float64(0) || out["channel"] != "orders" {
		t.Fatalf("publish = %d %v", code, out)
	}

	body := mustJSON(t, RedisSubscribeRequest{Config: RedisConfig{Addr: server.Addr()}, Channels: []string{"orders"}, MaxWait: 10, MaxMsgs: 1})
	done := make(chan map[string]any, 1)
	go func() {
		rec := httptest.NewRecorder()
		redisSubscribeHandler(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out) // verificato sotto tramite count
		done <- out
	}()
	// La sottoscrizione è asincrona: si pubblica finché non arriva.
	for {
		select {
		case out := <-done:
			msgs := messages(t, out)
			if len(msgs) != 1 || msgs[0]["content"] != "created" || msgs[0]["topic"] != "orders" {
				t.Fatalf("subscribe = %v", out)
			}
			return
		case <-time.After(50 * time.Millisecond):
			server.Publish("orders", "created")
		}
	}
}

// ─── NATS ───────────────────────────────────────────────────────────────────

func startNATS(t *testing.T) string {
	t.Helper()
	server, err := natsserver.NewServer(&natsserver.Options{Host: "127.0.0.1", Port: -1, NoLog: true, NoSigs: true})
	if err != nil {
		t.Fatal(err)
	}
	go server.Start()
	if !server.ReadyForConnections(10 * time.Second) {
		t.Fatal("nats server not ready")
	}
	t.Cleanup(server.Shutdown)
	return server.ClientURL()
}

func TestNATSPublishAndSubscribe(t *testing.T) {
	url := startNATS(t)

	code, out := call(t, natsPublishHandler, http.MethodPost, "/", mustJSON(t, NATSPublishRequest{Config: NATSConfig{URL: url, Token: "tok"}, Subject: "orders.new", Payload: "p", Headers: map[string]string{"X-Trace": "1"}}))
	if code != http.StatusOK || out["subject"] != "orders.new" {
		t.Fatalf("publish = %d %v", code, out)
	}

	body := mustJSON(t, NATSSubscribeRequest{Config: NATSConfig{URL: url, Username: "u", Password: "p"}, Subject: "orders.*", MaxWait: 10, MaxMsgs: 1})
	done := make(chan map[string]any, 1)
	go func() {
		rec := httptest.NewRecorder()
		natsSubscribeHandler(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out) // verificato sotto
		done <- out
	}()

	publisher, err := nats.Connect(url)
	if err != nil {
		t.Fatal(err)
	}
	defer publisher.Close()
	for {
		select {
		case out := <-done:
			msgs := messages(t, out)
			if len(msgs) != 1 || msgs[0]["content"] != "hello" || msgs[0]["topic"] != "orders.paid" {
				t.Fatalf("subscribe = %v", out)
			}
			headers, _ := msgs[0]["headers"].(map[string]any)
			if headers["X-Trace"] != "42" {
				t.Fatalf("headers = %v", headers)
			}
			return
		case <-time.After(50 * time.Millisecond):
			msg := &nats.Msg{Subject: "orders.paid", Data: []byte("hello"), Header: nats.Header{}}
			msg.Header.Set("X-Trace", "42")
			if err := publisher.PublishMsg(msg); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestNATSSubscribeTimesOutEmpty(t *testing.T) {
	url := startNATS(t)
	code, out := call(t, natsSubscribeHandler, http.MethodPost, "/", mustJSON(t, NATSSubscribeRequest{Config: NATSConfig{URL: url}, Subject: "quiet", MaxWait: 1}))
	if code != http.StatusOK || out["count"] != float64(0) {
		t.Fatalf("subscribe = %d %v", code, out)
	}
}
