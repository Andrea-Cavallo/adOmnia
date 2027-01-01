package adomniacli

import (
	"strings"
	"testing"
)

func TestRenderMarkdownReport(t *testing.T) {
	summary := RunSummary{
		Collection: "Orders",
		Total:      3, Passed: 1, Failed: 1, Skipped: 1,
		Results: []RequestResult{
			{Name: "List orders", Method: "GET", URL: "{{baseUrl}}/orders?api_key=secret", Status: 200, Duration: 12, Outcome: "passed"},
			{Name: "Create | order", Method: "POST", URL: "{{baseUrl}}/orders", Status: 500, Duration: 30, Outcome: "failed", Message: "expected 201\ngot 500"},
			{Name: "Delete", Method: "DELETE", URL: "{{baseUrl}}/orders/1", Outcome: "skipped"},
		},
	}
	report := renderMarkdownReport(summary, "")
	for _, want := range []string{
		"## API verification: Orders",
		"**1 passed, 1 failed, 1 skipped** of 3 requests, 42 ms in total.",
		"| ✅ | `GET {{baseUrl}}/orders` List orders | 200 | 12 ms |",
		"| ❌ | `POST {{baseUrl}}/orders` Create \\| order | 500 | 30 ms | expected 201 got 500 |",
		"| ⏭️ | `DELETE {{baseUrl}}/orders/1` Delete | - |",
		VerifiedFooter,
	} {
		if !strings.Contains(report, want) {
			t.Errorf("report misses %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, "secret") || strings.Contains(report, "### Dependencies") {
		t.Errorf("report leaks the query string or shows an empty dependency section:\n%s", report)
	}
	if withDeps := renderMarkdownReport(summary, "No known vulnerabilities."); !strings.Contains(withDeps, "### Dependencies\n\nNo known vulnerabilities.") {
		t.Errorf("dependency section missing:\n%s", withDeps)
	}
	if rendered, err := renderSummary(summary, "markdown"); err != nil || string(rendered) != report {
		t.Errorf("--reporter markdown = %q, %v", rendered, err)
	}
}
