package cookiesync

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

const testExtensionOrigin = "chrome-extension://adomnia-test"

func TestPairingWaitsForApprovalAndIssuesToken(t *testing.T) {
	bridge := newTestBridge(t, nil, nil, nil, "example.com")
	status, body, _ := bridge.request(t, http.MethodPost, "/pair", testExtensionOrigin, map[string]any{
		"browser": "Chrome\n", "extensionId": "abc123",
	}, "")
	requireStatusOK(t, status, body)
	if body["status"] != "pending" {
		t.Fatalf("pairing response = %v", body)
	}
	requestID, _ := body["requestId"].(string)
	code, _ := body["code"].(string)
	if !strings.HasPrefix(requestID, "pair-") || len(requestID) < 20 {
		t.Fatalf("request id = %q", requestID)
	}
	if !regexp.MustCompile(`^\d{6}$`).MatchString(code) {
		t.Fatalf("approval code = %q", code)
	}
	pending := bridge.service.Status(t.Context()).Pending
	if pending.ID != requestID || pending.Code != code || pending.Browser != "Chrome" {
		t.Fatalf("pending prompt = %+v", pending)
	}

	status, duplicate, _ := bridge.request(t, http.MethodPost, "/pair", testExtensionOrigin, map[string]any{"browser": "Firefox"}, "")
	if status != http.StatusConflict || duplicate["requestId"] != nil {
		t.Fatalf("duplicate pairing = %d %v", status, duplicate)
	}
	_, guessed, _ := bridge.request(t, http.MethodGet, "/pair?requestId=pair-1", testExtensionOrigin, nil, "")
	if guessed["status"] != "expired" {
		t.Fatalf("guessed request = %v", guessed)
	}
	_, waiting, _ := bridge.request(t, http.MethodGet, "/pair?requestId="+requestID, testExtensionOrigin, nil, "")
	if waiting["status"] != "pending" {
		t.Fatalf("waiting response = %v", waiting)
	}
	if _, leaked := waiting["token"]; leaked {
		t.Fatal("token arrived before approval")
	}

	bridge.service.ApprovePairing(requestID)
	_, approved, _ := bridge.request(t, http.MethodGet, "/pair?requestId="+requestID, testExtensionOrigin, nil, "")
	if approved["status"] != "approved" || approved["token"] != testPairingToken {
		t.Fatalf("approved response = %v", approved)
	}
	after := bridge.service.Status(t.Context())
	if !after.Paired || after.Pending.ID != "" {
		t.Fatalf("status after approval = %+v", after)
	}

	_, discovery, _ := bridge.request(t, http.MethodGet, "/discover", testExtensionOrigin, nil, "")
	if discovery["app"] != "adomnia" || discovery["version"] != "2.4.1" || discovery["port"] != float64(bridge.status.Port) {
		t.Fatalf("discovery = %v", discovery)
	}
}

func TestPairingDenialCooldownAndApprovalTTL(t *testing.T) {
	clock := newFakeClock()
	bridge := newTestBridge(t, nil, nil, clock.Now, "example.com")
	_, first, _ := bridge.request(t, http.MethodPost, "/pair", testExtensionOrigin, map[string]any{"browser": "Chrome"}, "")
	requestID, _ := first["requestId"].(string)
	bridge.service.DenyPairing(requestID)
	_, denied, _ := bridge.request(t, http.MethodGet, "/pair?requestId="+requestID, testExtensionOrigin, nil, "")
	if denied["status"] != "denied" {
		t.Fatalf("denied response = %v", denied)
	}
	status, retry, _ := bridge.request(t, http.MethodPost, "/pair", testExtensionOrigin, map[string]any{"browser": "Chrome"}, "")
	if status != http.StatusTooManyRequests || retry["retryAfter"] == float64(0) {
		t.Fatalf("cooldown response = %d %v", status, retry)
	}

	clock.Advance(pairingCooldown + time.Second)
	_, second, _ := bridge.request(t, http.MethodPost, "/pair", testExtensionOrigin, map[string]any{"browser": "Chrome"}, "")
	secondID, _ := second["requestId"].(string)
	if secondID == "" {
		t.Fatalf("pairing after cooldown = %v", second)
	}
	clock.Advance(pairingTTL + time.Second)
	expired := bridge.service.ApprovePairing(secondID)
	if !strings.Contains(expired.Error, "expired") {
		t.Fatalf("expired approval status = %+v", expired)
	}
	_, answer, _ := bridge.request(t, http.MethodGet, "/pair?requestId="+secondID, testExtensionOrigin, nil, "")
	if answer["status"] != "expired" || bridge.service.Status(t.Context()).Paired {
		t.Fatalf("expired pairing answer = %v, status = %+v", answer, bridge.service.Status(t.Context()))
	}
}

func TestStatusMintsStableTokenAndMigratesLegacyToken(t *testing.T) {
	store := &fakeStore{}
	service := NewService(Dependencies{Store: store})
	first := service.Status(t.Context())
	if first.Running || first.Enabled || first.PairingCode != "" {
		t.Fatalf("fresh status = %+v", first)
	}
	_, saved, calls, preferenceCalls := store.snapshot()
	if len(saved) < 16 || calls != 1 || preferenceCalls != 1 {
		t.Fatalf("saved token = %q, token calls = %d, preference calls = %d", saved, calls, preferenceCalls)
	}
	second := service.Status(t.Context())
	_, savedAgain, callsAgain, preferenceCallsAgain := store.snapshot()
	if savedAgain != saved || callsAgain != calls || preferenceCallsAgain != preferenceCalls || second.PairingCode != "" {
		t.Fatalf("token was not stable: %q then %q, calls %d then %d", saved, savedAgain, calls, callsAgain)
	}

	legacy := &fakeStore{token: "legacy-plaintext-bridge-token"}
	legacyService := NewService(Dependencies{Store: legacy})
	legacyService.Status(t.Context())
	_, migrated, migrations, _ := legacy.snapshot()
	if migrated != "legacy-plaintext-bridge-token" || migrations != 1 {
		t.Fatalf("legacy token migration = %q, calls = %d", migrated, migrations)
	}
}

func TestPreferencesSurviveRestartAndStopIsRemembered(t *testing.T) {
	store := &fakeStore{token: testPairingToken}
	first := NewService(Dependencies{Store: store, Version: "2.4.1"})
	started := first.Start(t.Context(), Config{
		Port: freeLoopbackPort(t), WorkspaceID: "ws-1",
		Domains: []string{"https://Example.com/orders", "https://API.Example.com/v1/orders", "localhost:5173"},
	})
	if started.Error != "" {
		t.Fatalf("start = %+v", started)
	}
	if strings.Join(started.Domains, ",") != "api.example.com,example.com,localhost" {
		t.Fatalf("normalized domains = %v", started.Domains)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := first.Close(ctx); err != nil {
		t.Fatalf("close first service: %v", err)
	}

	second := NewService(Dependencies{Store: store})
	restored := second.Status(t.Context())
	if !restored.Enabled || restored.Running || strings.Join(restored.Domains, ",") != "api.example.com,example.com,localhost" {
		t.Fatalf("restored status = %+v", restored)
	}
	stopped := second.Stop(t.Context())
	if stopped.Enabled || stopped.Running {
		t.Fatalf("stopped status = %+v", stopped)
	}
	preferences, _, _, _ := store.snapshot()
	if preferences.Enabled {
		t.Fatalf("stop was not persisted: %+v", preferences)
	}
	_ = second.Close(context.Background())
}

func TestStartRejectsPrivilegedPort(t *testing.T) {
	store := &fakeStore{token: testPairingToken}
	service := NewService(Dependencies{Store: store})
	status := service.Start(t.Context(), Config{Port: 80, Domains: []string{"example.com"}})
	if status.Running || !strings.Contains(status.Error, "out of range") {
		t.Fatalf("privileged port status = %+v", status)
	}
	preferences, _, _, _ := store.snapshot()
	if preferences.Enabled {
		t.Fatalf("failed start was not persisted as disabled: %+v", preferences)
	}
	_ = service.Close(context.Background())
}
