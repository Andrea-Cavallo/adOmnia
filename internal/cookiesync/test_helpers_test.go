package cookiesync

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

const testPairingToken = "test-pairing-token-0123456789"

type fakeStore struct {
	mu                   sync.Mutex
	preferences          Preferences
	token                string
	savedToken           string
	saveTokenCalls       int
	savePreferencesCalls int
	loadPreferencesError error
	loadTokenError       error
	savePreferencesError error
	saveTokenError       error
}

func (s *fakeStore) LoadPreferences(context.Context) (Preferences, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loadPreferencesError != nil {
		return Preferences{}, s.loadPreferencesError
	}
	return Preferences{Enabled: s.preferences.Enabled, Port: s.preferences.Port, Domains: cloneStrings(s.preferences.Domains)}, nil
}

func (s *fakeStore) SavePreferences(_ context.Context, preferences Preferences) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.savePreferencesCalls++
	if s.savePreferencesError != nil {
		return s.savePreferencesError
	}
	s.preferences = Preferences{Enabled: preferences.Enabled, Port: preferences.Port, Domains: cloneStrings(preferences.Domains)}
	return nil
}

func (s *fakeStore) LoadToken(context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loadTokenError != nil {
		return "", s.loadTokenError
	}
	return s.token, nil
}

func (s *fakeStore) SaveToken(_ context.Context, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saveTokenCalls++
	if s.saveTokenError != nil {
		return s.saveTokenError
	}
	s.token = token
	s.savedToken = token
	return nil
}

func (s *fakeStore) snapshot() (Preferences, string, int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Preferences{Enabled: s.preferences.Enabled, Port: s.preferences.Port, Domains: cloneStrings(s.preferences.Domains)}, s.savedToken, s.saveTokenCalls, s.savePreferencesCalls
}

type fakeCookieStore struct {
	mu            sync.Mutex
	workspaces    map[string]map[string]Cookie
	replaceErr    error
	changeErr     error
	replaceCalls  int
	changeCalls   int
	lastScope     []string
	lastWorkspace string
}

func newFakeCookieStore() *fakeCookieStore {
	return &fakeCookieStore{workspaces: make(map[string]map[string]Cookie)}
}

func cookieKey(cookie Cookie) string {
	return strings.Join([]string{cookie.Domain, cookie.Path, cookie.Name}, "\x1f")
}

func (s *fakeCookieStore) ReplaceCookies(_ context.Context, workspaceID string, domains []string, cookies []Cookie) (SyncResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.replaceCalls++
	s.lastScope = cloneStrings(domains)
	s.lastWorkspace = workspaceID
	if s.replaceErr != nil {
		return SyncResult{}, s.replaceErr
	}
	if s.workspaces == nil {
		s.workspaces = make(map[string]map[string]Cookie)
	}
	jar := s.workspaces[workspaceID]
	if jar == nil {
		jar = make(map[string]Cookie)
		s.workspaces[workspaceID] = jar
	}
	previous := make(map[string]Cookie)
	for key, existing := range jar {
		if DomainAllowed(existing.Domain, domains) {
			previous[key] = existing
			delete(jar, key)
		}
	}
	now := time.Now().UnixMilli()
	accepted := 0
	for _, cookie := range cookies {
		if !DomainAllowed(cookie.Domain, domains) {
			continue
		}
		if !cookie.Session && cookie.ExpiresAt > 0 && time.UnixMilli(cookie.ExpiresAt).Before(time.Now()) {
			continue
		}
		key := cookieKey(cookie)
		if earlier, ok := previous[key]; ok {
			cookie.CreatedAt = earlier.CreatedAt
			delete(previous, key)
		}
		if cookie.CreatedAt == 0 {
			cookie.CreatedAt = now
		}
		cookie.UpdatedAt = now
		jar[key] = cookie
		accepted++
	}
	return SyncResult{Accepted: accepted, Removed: len(previous)}, nil
}

func (s *fakeCookieStore) ApplyCookieChange(_ context.Context, change CookieChange) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changeCalls++
	s.lastScope = cloneStrings(change.Domains)
	s.lastWorkspace = change.WorkspaceID
	if s.changeErr != nil {
		return false, s.changeErr
	}
	if !DomainAllowed(change.Cookie.Domain, change.Domains) {
		return false, nil
	}
	jar := s.workspaces[change.WorkspaceID]
	if jar == nil {
		jar = make(map[string]Cookie)
		s.workspaces[change.WorkspaceID] = jar
	}
	key := cookieKey(change.Cookie)
	existing, exists := jar[key]
	if change.Removed {
		if !exists || existing.HostOnly != change.Cookie.HostOnly {
			return false, nil
		}
		delete(jar, key)
		return true, nil
	}
	if exists {
		change.Cookie.CreatedAt = existing.CreatedAt
	}
	if change.Cookie.CreatedAt == 0 {
		change.Cookie.CreatedAt = time.Now().UnixMilli()
	}
	change.Cookie.UpdatedAt = time.Now().UnixMilli()
	jar[key] = change.Cookie
	return true, nil
}

func (s *fakeCookieStore) cookies(workspaceID string) []Cookie {
	s.mu.Lock()
	defer s.mu.Unlock()
	jar := s.workspaces[workspaceID]
	out := make([]Cookie, 0, len(jar))
	for _, cookie := range jar {
		out = append(out, cookie)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Domain != out[j].Domain {
			return out[i].Domain < out[j].Domain
		}
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Name < out[j].Name
	})
	return out
}

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Unix(1700000000, 0)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(duration time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(duration)
	c.mu.Unlock()
}

type testBridge struct {
	service *Service
	store   *fakeStore
	cookies *fakeCookieStore
	status  Status
	token   string
}

func freeLoopbackPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve loopback port: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	return port
}

func newTestBridge(t *testing.T, store *fakeStore, cookies *fakeCookieStore, now func() time.Time, domains ...string) *testBridge {
	t.Helper()
	if store == nil {
		store = &fakeStore{token: testPairingToken}
	}
	if cookies == nil {
		cookies = newFakeCookieStore()
	}
	service := NewService(Dependencies{Store: store, Cookies: cookies, Version: "2.4.1", Now: now})
	var status Status
	for range 5 {
		status = service.Start(t.Context(), Config{Port: freeLoopbackPort(t), Domains: domains, WorkspaceID: "ws-1"})
		if status.Error == "" {
			break
		}
	}
	if status.Error != "" {
		t.Fatalf("start cookie sync: %s", status.Error)
	}
	bridge := &testBridge{service: service, store: store, cookies: cookies, status: status, token: store.token}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = service.Close(ctx)
	})
	return bridge
}

func (b *testBridge) request(t *testing.T, method, requestPath, origin string, payload any, host string) (int, map[string]any, []byte) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("encode request: %v", err)
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, b.status.URL+requestPath, body)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if host != "" {
		req.Host = host
	}
	client := &http.Client{Timeout: 4 * time.Second}
	response, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, requestPath, err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, MaxMessageBytes+1))
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	decoded := make(map[string]any)
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("decode response %q: %v", raw, err)
		}
	}
	return response.StatusCode, decoded, raw
}

func (b *testBridge) dial(t *testing.T, token string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	address := fmt.Sprintf("ws://127.0.0.1:%d/ws?token=%s&browser=Chrome&version=1.4.0", b.status.Port, token)
	headers := http.Header{}
	headers.Set("Origin", "chrome-extension://adomnia-test")
	return websocket.DefaultDialer.Dial(address, headers)
}

func (b *testBridge) connect(t *testing.T) *websocket.Conn {
	t.Helper()
	conn, response, err := b.dial(t, b.token)
	if err != nil {
		if response != nil {
			t.Fatalf("dial bridge: %v (HTTP %d)", err, response.StatusCode)
		}
		t.Fatalf("dial bridge: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	hello := readSocketType(t, conn, "hello")
	if hello["app"] != "adomnia" {
		t.Fatalf("unexpected greeting: %v", hello)
	}
	return conn
}

func readSocketMessage(t *testing.T, conn *websocket.Conn) map[string]any {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(4 * time.Second))
	_, payload, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read socket: %v", err)
	}
	decoded := make(map[string]any)
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("decode socket message %q: %v", payload, err)
	}
	return decoded
}

func readSocketType(t *testing.T, conn *websocket.Conn, want string) map[string]any {
	t.Helper()
	for range 10 {
		message := readSocketMessage(t, conn)
		if message["type"] == want {
			return message
		}
	}
	t.Fatalf("never received socket message type %q", want)
	return nil
}

func sendSocketMessage(t *testing.T, conn *websocket.Conn, message any) {
	t.Helper()
	payload, err := json.Marshal(message)
	if err != nil {
		t.Fatalf("encode socket message: %v", err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, payload); err != nil {
		t.Fatalf("write socket message: %v", err)
	}
}

func browserCookie(name, domain string) map[string]any {
	return map[string]any{
		"name": name, "value": name + "-value", "domain": domain, "path": "/",
		"secure": true, "httpOnly": true, "sameSite": "lax", "hostOnly": false,
		"session": false, "expirationDate": float64(time.Now().Add(time.Hour).Unix()),
	}
}

func requireNoSecret(t *testing.T, value any, secrets ...string) {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encode value for redaction check: %v", err)
	}
	for _, secret := range secrets {
		if secret != "" && bytes.Contains(encoded, []byte(secret)) {
			t.Fatalf("sensitive value %q appears in %s", secret, encoded)
		}
	}
}

func requireStatusOK(t *testing.T, status int, body map[string]any) {
	t.Helper()
	if status != http.StatusOK {
		t.Fatalf("HTTP status = %d, body = %v", status, body)
	}
}
