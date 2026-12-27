// Package k6 generates Grafana k6 scripts from storage-independent load-test plans,
// parses k6 output, and discovers and runs k6 through adOmnia process wrappers.
// Generation and parsing are pure. Process owns cancellation, bounded and redacted
// output, restrictive temporary files, and cleanup.
package k6
