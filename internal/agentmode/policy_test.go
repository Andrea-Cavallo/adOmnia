package agentmode

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestNeverAutoOperations(t *testing.T) {
	for _, operation := range []string{"git_push", "authorize_oauth2", "start_load_test", "clear_cookie_jar"} {
		if !neverAutoOperation(operation) {
			t.Errorf("%s can bypass explicit approval", operation)
		}
	}
	for _, operation := range []string{"read", "run_request", "send_request", ""} {
		if neverAutoOperation(operation) {
			t.Errorf("%s was added to the never-auto set", operation)
		}
	}
}

func TestHostAllowlistNormalizationAndMatching(t *testing.T) {
	hosts := normalizeHostAllowlist([]string{
		"http://LocalHost:8080/x", "*.staging.example.com, 127.0.0.1", "[::1]:3000",
		"*", "a*b", "{{baseUrl}}", "localhost",
	})
	if strings.Join(hosts, ",") != "localhost,*.staging.example.com,127.0.0.1,::1" {
		t.Fatalf("normalized hosts = %v", hosts)
	}
	for host, want := range map[string]bool{
		"localhost": true, "https://localhost:443/path": true,
		"api.staging.example.com": true, "staging.example.com": true,
		"evilstaging.example.com": false, "example.com": false, "::1": true, "": false,
	} {
		if got := hostAllowed(host, hosts); got != want {
			t.Errorf("hostAllowed(%q) = %v, want %v", host, got, want)
		}
	}
	raw := make([]string, 60)
	for index := range raw {
		raw[index] = fmt.Sprintf("host-%d.example", index)
	}
	capped := normalizeHostAllowlist(raw)
	if len(capped) != maxAllowedHosts || capped[0] != "host-0.example" || capped[maxAllowedHosts-1] != "host-49.example" {
		t.Fatalf("host cap = %d, %v", len(capped), capped)
	}
}

func TestModeNormalization(t *testing.T) {
	for input, want := range map[string]string{"Ask": modeAsk, " AUTO ": modeAuto, "writes": "", "unknown": "", "": ""} {
		if got := normalizeMode(input); got != want {
			t.Errorf("normalizeMode(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestDestinationHostExtraction(t *testing.T) {
	for raw, want := range map[string]string{
		"https://Example.COM:8443/a?b#c":  "example.com",
		"localhost:8080/x":                "localhost",
		"http://[::1]:3000/x":             "::1",
		"https://user:pass@example.com/x": "example.com",
		"https://example.com/{{path}}":    "example.com",
		"{{baseUrl}}/x":                   "",
		"https://{{host}}/x":              "",
		"file:///tmp/x":                   "",
		"":                                "",
	} {
		if got := destinationHost(raw); got != want {
			t.Errorf("destinationHost(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestForeignDestinationUsesEffectiveResolvedInputs(t *testing.T) {
	workspaceHosts := []string{"https://known.example/base", "127.0.0.1"}
	for _, test := range []struct {
		name        string
		target      runDestination
		wantForeign bool
	}{
		{name: "unresolved", target: runDestination{}, wantForeign: true},
		{name: "no URLs", target: runDestination{resolved: true}, wantForeign: true},
		{name: "template host", target: runDestination{resolved: true, urls: []string{"{{baseUrl}}/health"}}, wantForeign: true},
		{name: "call override is foreign", target: runDestination{resolved: true, urls: []string{"https://foreign.example/health"}}, wantForeign: true},
		{name: "session value is foreign", target: runDestination{resolved: true, urls: []string{"https://foreign.example/health"}}, wantForeign: true},
		{name: "call override restores known host", target: runDestination{resolved: true, urls: []string{"https://known.example/health"}}, wantForeign: false},
		{name: "all effective hosts are known", target: runDestination{resolved: true, urls: []string{"https://known.example/a", "http://127.0.0.1/b"}}, wantForeign: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			foreign, reason := foreignDestination(test.target, workspaceHosts)
			if foreign != test.wantForeign {
				t.Fatalf("foreign = %v, want %v; reason %q", foreign, test.wantForeign, reason)
			}
			if foreign && reason == "" {
				t.Fatal("foreign result has no explanation")
			}
		})
	}
}

func TestTrustedDestinationChecksEveryEffectiveHost(t *testing.T) {
	target := runDestination{resolved: true, urls: []string{"https://localhost/a", "http://127.0.0.1/b"}}
	if trusted, _ := trustedDestination(target, []string{"localhost", "127.0.0.1"}); !trusted {
		t.Fatal("two explicitly trusted hosts were rejected")
	}
	if trusted, _ := trustedDestination(target, []string{"localhost"}); trusted {
		t.Fatal("one untrusted effective host was ignored")
	}
	sandbox := runDestination{environment: "dev", resolved: true, sandboxEnvironment: true}
	if trusted, reason := trustedDestination(sandbox, nil); !trusted || !strings.Contains(reason, "dev") {
		t.Fatalf("sandbox result = %v, %q", trusted, reason)
	}
	sandbox.sandboxEnvironment = false
	if trusted, _ := trustedDestination(sandbox, nil); trusted {
		t.Fatal("protected environment bypassed the host check")
	}
	sandbox.resolved = false
	sandbox.sandboxEnvironment = true
	if trusted, _ := trustedDestination(sandbox, nil); trusted {
		t.Fatal("unresolved sandbox destination was trusted")
	}
	if trusted, _ := trustedDestination(runDestination{resolved: true, urls: []string{"{{baseUrl}}"}}, []string{"*"}); trusted {
		t.Fatal("unresolved URL matched a wildcard")
	}
}

func TestBudgetNormalizationAndEnforcementInputs(t *testing.T) {
	if tokens, requests := normalizeBudget(-1, -1); tokens != 0 || requests != 0 {
		t.Fatalf("negative budgets = %d, %d", tokens, requests)
	}
	if tokens, requests := normalizeBudget(maxBudgetTokens+1, maxBudgetRequests+1); tokens != maxBudgetTokens || requests != maxBudgetRequests {
		t.Fatalf("clamped budgets = %d, %d", tokens, requests)
	}
	input := budgetInput{prior: TokenUsage{Input: 600}, tokenLimit: 1000, extra: TokenUsage{Output: 50, CacheRead: 300}}
	if err := budgetError(input); err != nil {
		t.Fatalf("950 tokens rejected a 1000-token budget: %v", err)
	}
	input.extra = TokenUsage{Input: 400}
	if err := budgetError(input); err == nil {
		t.Fatal("usage equal to the token budget was accepted")
	}
	if err := threadBudgetExceeded(Thread{BudgetRequests: 3, RequestsSent: 3}); err == nil {
		t.Fatal("sent-request budget was ignored")
	}
	if err := threadBudgetExceeded(Thread{BudgetRequests: 3, RequestsSent: 2}); err != nil {
		t.Fatalf("request budget rejected early: %v", err)
	}
	if err := threadBudgetExceeded(Thread{Usage: TokenUsage{Reasoning: 5000}, BudgetTokens: 1000}); err != nil {
		t.Fatalf("reasoning changed the legacy token contract: %v", err)
	}
	if err := budgetError(budgetInput{tokenLimit: 1000, prior: TokenUsage{Input: -1}}); err == nil {
		t.Fatal("negative usage was accepted")
	}
	if err := budgetError(budgetInput{tokenLimit: maxBudgetTokens, prior: TokenUsage{Input: math.MaxInt64, Output: 1}}); err == nil || !strings.Contains(err.Error(), "overflow") {
		t.Fatalf("usage overflow error = %v", err)
	}
}

func TestAddUsagePreservesTotalsAndCostCurrency(t *testing.T) {
	combined, err := addUsage(
		TokenUsage{Input: 1, Cost: 1, CostCurrency: "USD"},
		TokenUsage{Output: 2, Reasoning: 3, Cost: 2, CostCurrency: "USD"},
	)
	if err != nil || combined.Input != 1 || combined.Output != 2 || combined.Reasoning != 3 || combined.Cost != 3 || combined.CostCurrency != "USD" {
		t.Fatalf("combined usage = %+v, %v", combined, err)
	}
	mixed, err := addUsage(
		TokenUsage{Cost: 1, CostCurrency: "USD"},
		TokenUsage{Cost: 2, CostCurrency: "EUR"},
	)
	if err != nil || mixed.Cost != 0 || mixed.CostCurrency != "mixed" {
		t.Fatalf("mixed cost usage = %+v, %v", mixed, err)
	}
	if _, err := addUsage(TokenUsage{Input: math.MaxInt64}, TokenUsage{Input: 1}); err == nil {
		t.Fatal("usage addition overflow was accepted")
	}
}
