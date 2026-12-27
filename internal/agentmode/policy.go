package agentmode

import (
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"strings"
)

const (
	modeAsk                 = "ask"
	modeAuto                = "auto"
	maxAllowedHosts         = 50
	maxBudgetTokens   int64 = 1_000_000_000
	maxBudgetRequests       = 100_000
)

func normalizeMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case modeAsk:
		return modeAsk
	case modeAuto:
		return modeAuto
	default:
		return ""
	}
}

// neverAutoOperation is one input to approval, not a complete permission decision.
func neverAutoOperation(operation string) bool {
	switch operation {
	case "git_push", "authorize_oauth2", "start_load_test", "clear_cookie_jar":
		return true
	default:
		return false
	}
}

func normalizeHost(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	if index := strings.Index(value, "://"); index >= 0 {
		value = value[index+3:]
	}
	if index := strings.IndexAny(value, "/?#"); index >= 0 {
		value = value[:index]
	}
	if index := strings.LastIndex(value, "@"); index >= 0 {
		value = value[index+1:]
	}
	if host, _, err := net.SplitHostPort(value); err == nil {
		value = host
	}
	value = strings.Trim(value, "[]")
	if value == "" || value == "*" || value == "*." || strings.ContainsAny(value, " \t\r\n{}") {
		return ""
	}
	if strings.Contains(value[1:], "*") || (strings.HasPrefix(value, "*") && !strings.HasPrefix(value, "*.")) {
		return ""
	}
	return value
}

func normalizeHostAllowlist(hosts []string) []string {
	var normalized []string
	seen := map[string]bool{}
	for _, raw := range hosts {
		parts := strings.FieldsFunc(raw, func(r rune) bool {
			return r == ',' || r == '\n' || r == '\r' || r == ' ' || r == '\t'
		})
		for _, part := range parts {
			host := normalizeHost(part)
			if host == "" || seen[host] {
				continue
			}
			seen[host] = true
			normalized = append(normalized, host)
			if len(normalized) == maxAllowedHosts {
				return normalized
			}
		}
	}
	return normalized
}

func hostAllowed(rawHost string, allowlist []string) bool {
	host := normalizeHost(rawHost)
	if host == "" {
		return false
	}
	for _, rawPattern := range allowlist {
		pattern := normalizeHost(rawPattern)
		if pattern == "" {
			continue
		}
		if strings.HasPrefix(pattern, "*.") {
			if strings.HasSuffix(host, pattern[1:]) || host == pattern[2:] {
				return true
			}
			continue
		}
		if host == pattern {
			return true
		}
	}
	return false
}

// runDestination contains effective call-over-session values, never unresolved templates.
// sandboxEnvironment must be true only after protected-environment checks have passed.
type runDestination struct {
	environment        string
	urls               []string
	resolved           bool
	sandboxEnvironment bool
}

func destinationHost(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	scheme, rest, _ := strings.Cut(raw, "://")
	if index := strings.IndexAny(rest, "/?#"); index >= 0 {
		rest = rest[:index]
	}
	if rest == "" || strings.Contains(rest, "{{") || strings.Contains(scheme, "{{") {
		return ""
	}
	parsed, err := url.Parse(scheme + "://" + rest)
	if err != nil {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "" || strings.Contains(host, "{{") || strings.Contains(host, "}}") {
		return ""
	}
	return host
}

func workspaceUsesHost(workspaceHosts []string, host string) bool {
	for _, candidate := range workspaceHosts {
		if strings.EqualFold(normalizeHost(candidate), host) {
			return true
		}
	}
	return false
}

// foreignDestination fails closed when resolution or host identification is incomplete.
func foreignDestination(target runDestination, workspaceHosts []string) (bool, string) {
	if !target.resolved || len(target.urls) == 0 {
		return true, "adOmnia could not resolve the request URL to check its destination."
	}
	checked := map[string]bool{}
	for _, raw := range target.urls {
		host := destinationHost(raw)
		if host == "" {
			return true, "adOmnia could not identify the request destination host."
		}
		if checked[host] {
			continue
		}
		checked[host] = true
		if !workspaceUsesHost(workspaceHosts, host) {
			return true, fmt.Sprintf("Sends a request to %s, which no saved request or effective variable in this workspace uses.", host)
		}
	}
	return false, ""
}

func trustedDestination(target runDestination, allowlist []string) (bool, string) {
	if !target.resolved {
		return false, ""
	}
	if target.environment != "" && target.sandboxEnvironment {
		return true, "Runs in the sandbox environment " + target.environment + "."
	}
	hosts := normalizeHostAllowlist(allowlist)
	if len(hosts) == 0 || len(target.urls) == 0 {
		return false, ""
	}
	for _, raw := range target.urls {
		if !hostAllowed(destinationHost(raw), hosts) {
			return false, ""
		}
	}
	return true, "Sends only to trusted hosts."
}

func normalizeBudget(tokens int64, requests int) (int64, int) {
	if tokens < 0 {
		tokens = 0
	}
	if tokens > maxBudgetTokens {
		tokens = maxBudgetTokens
	}
	if requests < 0 {
		requests = 0
	}
	if requests > maxBudgetRequests {
		requests = maxBudgetRequests
	}
	return tokens, requests
}

type budgetInput struct {
	prior        TokenUsage
	extra        TokenUsage
	tokenLimit   int64
	requestLimit int
	requestsSent int
}

func threadBudgetExceeded(thread Thread) error {
	return budgetError(budgetInput{
		prior:        thread.Usage,
		tokenLimit:   thread.BudgetTokens,
		requestLimit: thread.BudgetRequests,
		requestsSent: thread.RequestsSent,
	})
}

func budgetError(input budgetInput) error {
	if input.tokenLimit < 0 || input.tokenLimit > maxBudgetTokens {
		return errors.New("invalid thread token budget")
	}
	if input.requestLimit < 0 || input.requestLimit > maxBudgetRequests {
		return errors.New("invalid thread request budget")
	}
	if input.requestsSent < 0 {
		return errors.New("invalid sent-request count")
	}
	if input.tokenLimit > 0 {
		prior, err := usageTokens(input.prior)
		if err != nil {
			return err
		}
		extra, err := usageTokens(input.extra)
		if err != nil {
			return err
		}
		used, err := addCount(prior, extra)
		if err != nil {
			return fmt.Errorf("thread token budget: %w", err)
		}
		if used >= input.tokenLimit {
			return fmt.Errorf("thread reached its budget of %d tokens (%d used); raise the budget in thread details to continue", input.tokenLimit, used)
		}
	}
	if input.requestLimit > 0 && input.requestsSent >= input.requestLimit {
		return fmt.Errorf("thread reached its budget of %d sent requests; raise the budget in thread details to continue", input.requestLimit)
	}
	return nil
}

func usageCounts(usage TokenUsage) [5]int64 {
	return [5]int64{usage.Input, usage.Output, usage.CacheRead, usage.CacheWrite, usage.Reasoning}
}

func validateUsage(usage TokenUsage) error {
	names := [...]string{"input", "output", "cache read", "cache write", "reasoning"}
	for index, value := range usageCounts(usage) {
		if value < 0 {
			return fmt.Errorf("usage %s must not be negative", names[index])
		}
	}
	if math.IsNaN(usage.Cost) || math.IsInf(usage.Cost, 0) {
		return errors.New("usage cost must be finite")
	}
	return nil
}

func addCount(left, right int64) (int64, error) {
	if left < 0 || right < 0 {
		return 0, errors.New("counts must not be negative")
	}
	if left > math.MaxInt64-right {
		return 0, errors.New("count overflow")
	}
	return left + right, nil
}

func usageTokens(usage TokenUsage) (int64, error) {
	if err := validateUsage(usage); err != nil {
		return 0, err
	}
	counts := usageCounts(usage)
	total := int64(0)
	for _, value := range counts[:4] {
		var err error
		total, err = addCount(total, value)
		if err != nil {
			return 0, fmt.Errorf("usage token total: %w", err)
		}
	}
	return total, nil
}

func addUsage(left, right TokenUsage) (TokenUsage, error) {
	if err := validateUsage(left); err != nil {
		return TokenUsage{}, err
	}
	if err := validateUsage(right); err != nil {
		return TokenUsage{}, err
	}
	leftCounts := usageCounts(left)
	rightCounts := usageCounts(right)
	var sums [5]int64
	for index := range sums {
		sum, err := addCount(leftCounts[index], rightCounts[index])
		if err != nil {
			return TokenUsage{}, fmt.Errorf("usage total: %w", err)
		}
		sums[index] = sum
	}
	combined := TokenUsage{
		Input: sums[0], Output: sums[1], CacheRead: sums[2], CacheWrite: sums[3], Reasoning: sums[4],
		Cost: left.Cost, CostCurrency: left.CostCurrency,
	}
	if left.CostCurrency == "mixed" || right.CostCurrency == "mixed" ||
		(left.Cost != 0 && right.Cost != 0 && left.CostCurrency != right.CostCurrency) {
		combined.Cost = 0
		combined.CostCurrency = "mixed"
	} else if right.Cost != 0 {
		combined.Cost += right.Cost
		combined.CostCurrency = right.CostCurrency
		if math.IsNaN(combined.Cost) || math.IsInf(combined.Cost, 0) {
			return TokenUsage{}, errors.New("usage cost total must be finite")
		}
	}
	return combined, nil
}
