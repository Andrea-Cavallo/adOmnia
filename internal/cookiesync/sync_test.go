package cookiesync

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestSnapshotReplacesOnlyTheClaimedScope(t *testing.T) {
	bridge := newTestBridge(t, nil, nil, nil, "example.com", "other.test")
	conn := bridge.connect(t)
	sendSocketMessage(t, conn, map[string]any{
		"type": "snapshot", "domains": []string{"other.test"},
		"cookies": []map[string]any{browserCookie("keep", "other.test")},
	})
	readSocketType(t, conn, "synced")

	sendSocketMessage(t, conn, map[string]any{
		"type": "snapshot", "domains": []string{"example.com"},
		"cookies": []map[string]any{
			browserCookie("sid", ".example.com"),
			browserCookie("csrf", "app.example.com"),
			browserCookie("tracker", "ads.example.net"),
		},
	})
	synced := readSocketType(t, conn, "synced")
	if synced["accepted"] != float64(2) || synced["skipped"] != float64(1) {
		t.Fatalf("snapshot result = %v", synced)
	}
	if got := bridge.cookies.cookies("ws-1"); len(got) != 3 {
		t.Fatalf("cookies after first snapshot = %+v", got)
	}

	sendSocketMessage(t, conn, map[string]any{
		"type": "snapshot", "domains": []string{"example.com"},
		"cookies": []map[string]any{browserCookie("csrf", "app.example.com")},
	})
	reconciled := readSocketType(t, conn, "synced")
	if reconciled["removed"] != float64(1) {
		t.Fatalf("reconciled result = %v", reconciled)
	}
	cookies := bridge.cookies.cookies("ws-1")
	if len(cookies) != 2 || cookies[0].Name != "csrf" && cookies[1].Name != "csrf" {
		t.Fatalf("scoped reconciliation removed the wrong cookies: %+v", cookies)
	}
	for _, cookie := range cookies {
		if cookie.Name == "sid" {
			t.Fatalf("stale example.com cookie survived: %+v", cookies)
		}
		if cookie.Name == "keep" && cookie.Domain != "other.test" {
			t.Fatalf("other.domain cookie changed: %+v", cookie)
		}
	}
}

func TestChangeUpdatesAndClearsOneCookie(t *testing.T) {
	bridge := newTestBridge(t, nil, nil, nil, "example.com")
	conn := bridge.connect(t)
	sendSocketMessage(t, conn, map[string]any{"type": "change", "cookie": browserCookie("sid", ".example.com")})
	added := readSocketType(t, conn, "synced")
	if added["accepted"] != float64(1) {
		t.Fatalf("add result = %v", added)
	}
	first := bridge.cookies.cookies("ws-1")
	if len(first) != 1 || first[0].Value != "sid-value" {
		t.Fatalf("stored cookie = %+v", first)
	}

	updatedCookie := browserCookie("sid", ".example.com")
	updatedCookie["value"] = "two"
	sendSocketMessage(t, conn, map[string]any{"type": "change", "cookie": updatedCookie})
	readSocketType(t, conn, "synced")
	second := bridge.cookies.cookies("ws-1")
	if len(second) != 1 || second[0].Value != "two" || second[0].CreatedAt != first[0].CreatedAt {
		t.Fatalf("updated cookie = %+v, first = %+v", second, first)
	}

	sendSocketMessage(t, conn, map[string]any{
		"type": "change", "removed": true, "cause": "explicit", "cookie": browserCookie("sid", ".example.com"),
	})
	cleared := readSocketType(t, conn, "synced")
	if cleared["removed"] != float64(1) || len(bridge.cookies.cookies("ws-1")) != 0 {
		t.Fatalf("clear result = %v, cookies = %+v", cleared, bridge.cookies.cookies("ws-1"))
	}

	sendSocketMessage(t, conn, map[string]any{"type": "change", "cookie": browserCookie("tracker", "ads.example.net")})
	skipped := readSocketType(t, conn, "skipped")
	if skipped["domain"] != "ads.example.net" || len(bridge.cookies.cookies("ws-1")) != 0 {
		t.Fatalf("outside allowlist result = %v", skipped)
	}
}

func TestSnapshotReportsUnreadableDomainsAndPushesAllowlist(t *testing.T) {
	bridge := newTestBridge(t, nil, nil, nil, "example.com", "shop.example.net")
	conn := bridge.connect(t)
	sendSocketMessage(t, conn, map[string]any{
		"type": "snapshot", "domains": []string{"example.com"},
		"cookies": []map[string]any{browserCookie("sid", "example.com")},
	})
	readSocketType(t, conn, "synced")
	if got := strings.Join(bridge.service.Status(t.Context()).Unreadable, ","); got != "shop.example.net" {
		t.Fatalf("unreadable domains = %q", got)
	}

	bridge.service.SetDomains(t.Context(), []string{"example.com", "shop.example.net", "new.example.com"})
	update := readSocketType(t, conn, "domains")
	domains, ok := update["domains"].([]any)
	if !ok || len(domains) != 3 {
		t.Fatalf("domain broadcast = %v", update)
	}
}

func TestWorkspaceSelectionAppliesToLiveSocket(t *testing.T) {
	bridge := newTestBridge(t, nil, nil, nil, "example.com")
	conn := bridge.connect(t)
	bridge.service.SetWorkspace("ws-2")
	sendSocketMessage(t, conn, map[string]any{"type": "change", "cookie": browserCookie("sid", "example.com")})
	readSocketType(t, conn, "synced")
	if len(bridge.cookies.cookies("ws-2")) != 1 || len(bridge.cookies.cookies("ws-1")) != 0 {
		t.Fatalf("workspace leak: ws1=%+v ws2=%+v", bridge.cookies.cookies("ws-1"), bridge.cookies.cookies("ws-2"))
	}
}

func TestSnapshotCapsAndEmptyClaimDoNotWrite(t *testing.T) {
	bridge := newTestBridge(t, nil, nil, nil, "example.com")
	conn := bridge.connect(t)
	cookies := make([]map[string]any, 0, MaxSnapshotCookies+1)
	for index := 0; index <= MaxSnapshotCookies; index++ {
		cookies = append(cookies, browserCookie(fmt.Sprintf("c%d", index), "example.com"))
	}
	sendSocketMessage(t, conn, map[string]any{"type": "snapshot", "domains": []string{"example.com"}, "cookies": cookies})
	failure := readSocketType(t, conn, "error")
	if !strings.Contains(failure["error"].(string), "too many cookies") {
		t.Fatalf("count cap response = %v", failure)
	}
	if bridge.cookies.replaceCalls != 0 {
		t.Fatalf("oversized snapshot reached the store %d times", bridge.cookies.replaceCalls)
	}

	sendSocketMessage(t, conn, map[string]any{
		"type": "snapshot", "domains": []string{},
		"cookies": []map[string]any{browserCookie("sid", "example.com")},
	})
	empty := readSocketType(t, conn, "synced")
	if empty["accepted"] != float64(0) || empty["skipped"] != float64(1) || bridge.cookies.replaceCalls != 0 {
		t.Fatalf("empty claim result = %v, calls = %d", empty, bridge.cookies.replaceCalls)
	}

	large := browserCookie("large", "example.com")
	large["value"] = strings.Repeat("x", MaxSnapshotBytes)
	sendSocketMessage(t, conn, map[string]any{
		"type": "snapshot", "domains": []string{"example.com"}, "cookies": []map[string]any{large},
	})
	tooLarge := readSocketType(t, conn, "error")
	if !strings.Contains(tooLarge["error"].(string), "too large") || bridge.cookies.replaceCalls != 0 {
		t.Fatalf("byte cap response = %v, calls = %d", tooLarge, bridge.cookies.replaceCalls)
	}
}

func TestCookieValuesAreRedactedFromLogsAndErrors(t *testing.T) {
	cookies := newFakeCookieStore()
	cookies.changeErr = errors.New("store failed with super-secret-value")
	bridge := newTestBridge(t, nil, cookies, nil, "example.com")
	conn := bridge.connect(t)
	cookie := browserCookie("sid", "example.com")
	cookie["value"] = "super-secret-value"
	sendSocketMessage(t, conn, map[string]any{"type": "change", "cookie": cookie})
	failure := readSocketType(t, conn, "error")
	if strings.Contains(failure["error"].(string), "super-secret-value") {
		t.Fatalf("store error leaked a cookie value: %v", failure)
	}
	status := bridge.service.Status(t.Context())
	requireNoSecret(t, status.Log, "super-secret-value")
	requireNoSecret(t, failure, "super-secret-value")
}
