package adomniacli

import (
	"fmt"
	"strings"
)

// VerifiedFooter closes every shareable report; the frontend writes the same line.
const VerifiedFooter = "Verified with [adOmnia](https://github.com/Andrea-Cavallo/adOmnia)"

var outcomeIcon = map[string]string{"passed": "✅", "failed": "❌"}

// renderMarkdownReport is the verification report a developer pastes into a pull request:
// the requests run, their status and time, and, when a scan ran, the vulnerable dependencies.
func renderMarkdownReport(summary RunSummary, dependencies string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## API verification: %s\n\n", markdownCell(summary.Collection))
	var totalMs int64
	for _, result := range summary.Results {
		totalMs += result.Duration
	}
	fmt.Fprintf(&b, "**%d passed, %d failed, %d skipped** of %d requests, %d ms in total.\n\n", summary.Passed, summary.Failed, summary.Skipped, summary.Total, totalMs)
	if len(summary.Results) > 0 {
		b.WriteString("| | Request | Status | Time | Notes |\n|---|---|---|---|---|\n")
		for _, result := range summary.Results {
			icon := outcomeIcon[result.Outcome]
			if icon == "" {
				icon = "⏭️"
			}
			status := "-"
			if result.Status != 0 {
				status = fmt.Sprint(result.Status)
			}
			request := strings.TrimSpace(result.Method + " " + reportPath(result.URL))
			fmt.Fprintf(&b, "| %s | `%s` %s | %s | %d ms | %s |\n", icon, markdownCode(request), markdownCell(result.Name), status, result.Duration, markdownCell(result.Message))
		}
		b.WriteByte('\n')
	}
	if dependencies = strings.TrimSpace(dependencies); dependencies != "" {
		b.WriteString("### Dependencies\n\n")
		b.WriteString(dependencies)
		b.WriteString("\n\n")
	}
	b.WriteString("---\n")
	b.WriteString(VerifiedFooter)
	b.WriteByte('\n')
	return b.String()
}

// reportPath drops the query string: it is where tokens and API keys hide in a URL.
func reportPath(url string) string {
	path, _, _ := strings.Cut(url, "?")
	return path
}

func markdownCode(value string) string {
	return strings.ReplaceAll(markdownCell(value), "`", "'")
}
