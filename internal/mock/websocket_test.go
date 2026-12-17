package mock

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func wsCall(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	RegisterHandlers(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

func wsStatus(t *testing.T) (running bool, port int, hits []WsMockHit) {
	t.Helper()
	var out struct {
		Running bool        `json:"running"`
		Port    int         `json:"port"`
		Hits    []WsMockHit `json:"hits"`
	}
	rec := wsCall(t, http.MethodGet, "/ws/mock/status", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("status: %v %q", err, rec.Body.String())
	}
	return out.Running, out.Port, out.Hits
}

func TestWsMockMatch(t *testing.T) {
	cases := []struct {
		cond WsMockCondition
		msg  string
		want bool
	}{
		{WsMockCondition{Type: "any"}, "x", true},
		{WsMockCondition{Type: "exact", Value: "ping"}, "ping", true},
		{WsMockCondition{Type: "exact", Value: "ping"}, "ping!", false},
		{WsMockCondition{Type: "contains", Value: "ell"}, "hello", true},
		{WsMockCondition{Type: "regex", Value: `^\d+$`}, "123", true},
		{WsMockCondition{Type: "regex", Value: `(`}, "123", false},
		{WsMockCondition{Type: "jsonpath_eq", Field: "type", Value: "sub"}, `{"type":"sub"}`, true},
		{WsMockCondition{Type: "jsonpath_eq", Field: "type", Value: "sub"}, `{"type":"pub"}`, false},
		{WsMockCondition{Type: "jsonpath_exists", Field: "a.b"}, `{"a":{"b":1}}`, true},
		{WsMockCondition{Type: "jsonpath_exists", Field: "a.c"}, `{"a":{"b":1}}`, false},
		{WsMockCondition{Type: "unknown"}, "x", false},
	}
	for _, tc := range cases {
		if got := wsMockMatch(WsMockRule{Enabled: true, Condition: tc.cond}, tc.msg); got != tc.want {
			t.Errorf("wsMockMatch(%+v, %q) = %v", tc.cond, tc.msg, got)
		}
	}
	if wsMockMatch(WsMockRule{Enabled: false, Condition: WsMockCondition{Type: "any"}}, "x") {
		t.Error("disabled rule matched")
	}
}

func TestWsMockRender(t *testing.T) {
	in := `{"id":7,"user":{"name":"Ada"},"tags":["a","b"]}`
	out := wsMockRender(`{"echo":{{$MSG}},"id":{{.id}},"name":"{{.user.name}}","tags":{{.tags}},"user":{{.user}},"miss":"{{.nope}}","at":{{$NOW}},"uuid":"{{$UUID}}"}`, in)
	for _, want := range []string{`"echo":` + in, `"id":7`, `"name":"Ada"`, `"tags":["a","b"]`, `"user":{"name":"Ada"}`, `"miss":"{{.nope}}"`} {
		if !strings.Contains(out, want) {
			t.Errorf("render missing %q in %s", want, out)
		}
	}
	if !regexp.MustCompile(`"at":\d{13}`).MatchString(out) || !regexp.MustCompile(`"uuid":"[A-Za-z0-9_-]{16}"`).MatchString(out) {
		t.Errorf("NOW/UUID not rendered: %s", out)
	}
	if a, b := wsMockNewID(), wsMockNewID(); a == b {
		t.Error("ids repeat")
	}
}

func TestWsMockAppendHitCapsAt500(t *testing.T) {
	var hits []WsMockHit
	for i := range 502 {
		hits = wsMockAppendHit(hits, WsMockHit{RuleID: fmt.Sprint(i)})
	}
	if len(hits) != 500 || hits[0].RuleID != "2" || hits[499].RuleID != "501" {
		t.Fatalf("len %d first %q last %q", len(hits), hits[0].RuleID, hits[499].RuleID)
	}
}

func TestWsMockServerLifecycle(t *testing.T) {
	t.Cleanup(func() {
		wsCall(t, http.MethodPost, "/ws/mock/stop", "")
		wsMock.Lock()
		wsMock.rules, wsMock.hits, wsMock.port = nil, nil, 0
		wsMock.Unlock()
	})

	rules := `[
		{"id":"r1","name":"pong","enabled":true,"condition":{"type":"exact","value":"ping"},"response":"pong"},
		{"id":"r2","name":"echo","enabled":true,"condition":{"type":"jsonpath_exists","field":"id"},"response":"{\"ack\":{{.id}}}","delayMs":1},
		{"id":"off","name":"off","enabled":false,"condition":{"type":"any"},"response":"never"}
	]`
	if rec := wsCall(t, http.MethodPost, "/ws/mock/rules", rules); rec.Code != 200 {
		t.Fatalf("save rules = %d", rec.Code)
	}
	var saved []WsMockRule
	if err := json.Unmarshal(wsCall(t, http.MethodGet, "/ws/mock/rules", "").Body.Bytes(), &saved); err != nil || len(saved) != 3 {
		t.Fatalf("rules = %v %v", saved, err)
	}
	if rec := wsCall(t, http.MethodPost, "/ws/mock/rules", "{"); rec.Code != http.StatusBadRequest {
		t.Errorf("bad rules json = %d", rec.Code)
	}

	rec := wsCall(t, http.MethodPost, "/ws/mock/start", "")
	if rec.Code != 200 {
		t.Fatalf("start = %d", rec.Code)
	}
	running, port, _ := wsStatus(t)
	if !running || port == 0 {
		t.Fatalf("status after start = %v %d", running, port)
	}
	var again map[string]any
	_ = json.Unmarshal(wsCall(t, http.MethodPost, "/ws/mock/start", "").Body.Bytes(), &again)
	if again["port"] != float64(port) {
		t.Fatalf("second start changed port: %v vs %d", again, port)
	}

	conn, _, err := websocket.DefaultDialer.Dial(fmt.Sprintf("ws://127.0.0.1:%d/", port), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	exchange := func(msg string) string {
		t.Helper()
		if err := conn.WriteMessage(websocket.TextMessage, []byte(msg)); err != nil {
			t.Fatal(err)
		}
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if got := exchange("ping"); got != "pong" {
		t.Fatalf("ping -> %q", got)
	}
	if got := exchange(`{"id":5}`); got != `{"ack":5}` {
		t.Fatalf("json -> %q", got)
	}
	// An unmatched message gets no reply; the following ping proves the loop continued.
	if err := conn.WriteMessage(websocket.TextMessage, []byte("unmatched")); err != nil {
		t.Fatal(err)
	}
	if got := exchange("ping"); got != "pong" {
		t.Fatalf("after unmatched -> %q", got)
	}

	_, _, hits := wsStatus(t)
	if len(hits) != 4 || hits[2].Matched || hits[2].Incoming != "unmatched" || hits[1].RuleID != "r2" || hits[1].Response != `{"ack":5}` {
		t.Fatalf("hits = %+v", hits)
	}
	if rec := wsCall(t, http.MethodPost, "/ws/mock/hits/clear", ""); rec.Code != 200 {
		t.Fatalf("clear = %d", rec.Code)
	}
	if _, _, hits := wsStatus(t); len(hits) != 0 {
		t.Fatalf("hits after clear = %d", len(hits))
	}

	if rec := wsCall(t, http.MethodPost, "/ws/mock/stop", ""); rec.Code != 200 {
		t.Fatalf("stop = %d", rec.Code)
	}
	if running, _, _ := wsStatus(t); running {
		t.Fatal("still running after stop")
	}
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("client connection survived stop")
	}

	// A plain HTTP request (no upgrade) to the WS endpoint is rejected by the upgrader.
	plain := httptest.NewRecorder()
	wsMockWSHandler(plain, httptest.NewRequest(http.MethodGet, "/", nil))
	if plain.Code != http.StatusBadRequest {
		t.Errorf("non-upgrade request = %d", plain.Code)
	}
}

func TestWsMockHandlersRejectWrongMethods(t *testing.T) {
	for _, path := range []string{"/ws/mock/start", "/ws/mock/stop", "/ws/mock/hits/clear"} {
		if rec := wsCall(t, http.MethodGet, path, ""); rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("GET %s = %d", path, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	wsMockRulesSaveHandler(rec, httptest.NewRequest(http.MethodGet, "/ws/mock/rules", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET rules save = %d", rec.Code)
	}
}
