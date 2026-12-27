package oassync

import (
	"strings"
	"testing"
)

func TestOutlineAsyncAPIReturnsDocumentMetadata(t *testing.T) {
	outline, err := OutlineAsyncAPI(asyncAPIDoc)
	if err != nil {
		t.Fatalf("OutlineAsyncAPI: %v", err)
	}
	if outline.Kind != "asyncapi" || outline.FormatVersion != "3.0.0" || outline.Title != "Order events" || outline.Version != "1.0.0" {
		t.Fatalf("outline metadata = %+v", outline)
	}
	if outline.Operations != 2 || strings.Join(outline.Protocols, ",") != "kafka,mqtt" {
		t.Fatalf("outline operations = %+v", outline)
	}
}

func TestValidateAsyncAPIReportsStructuralIssues(t *testing.T) {
	report, err := ValidateAsyncAPI(`asyncapi: 3.0.0
info:
  version: 1.0.0
servers:
  main:
    host: localhost:9092
channels:
  orders:
    messages: {}
operations:
  broken:
    action: send
    channel:
      $ref: '#/channels/missing'
`)
	if err != nil {
		t.Fatalf("ValidateAsyncAPI: %v", err)
	}
	if report.Valid {
		t.Fatal("invalid document reported as valid")
	}
	for _, path := range []string{"info.title", "servers.main.protocol", "channels.orders.address", "operations.broken.channel"} {
		if !hasAsyncAPIIssue(report.Errors, path) {
			t.Errorf("issues = %+v, missing %s", report.Errors, path)
		}
	}
}

func TestValidateAsyncAPIAcceptsValidDocumentAndRejectsWrongKind(t *testing.T) {
	report, err := ValidateAsyncAPI(asyncAPIDoc)
	if err != nil || !report.Valid || len(report.Errors) != 0 {
		t.Fatalf("valid report = %+v, %v", report, err)
	}
	report, err = ValidateAsyncAPI(`openapi: 3.0.0
info:
  title: Not async
  version: 1.0.0
paths: {}
`)
	if err != nil {
		t.Fatalf("wrong-kind validation returned an operational error: %v", err)
	}
	if report.Valid || !hasAsyncAPIIssue(report.Errors, "asyncapi") {
		t.Fatalf("wrong-kind report = %+v", report)
	}
	if _, err := OutlineAsyncAPI(`openapi: 3.0.0`); err == nil {
		t.Fatal("outline accepted an OpenAPI document")
	}
	if _, err := ValidateAsyncAPI("asyncapi: ["); err == nil || !strings.Contains(err.Error(), "JSON or YAML") {
		t.Fatalf("malformed document error = %v", err)
	}
}

func hasAsyncAPIIssue(issues []AsyncAPIIssue, path string) bool {
	for _, issue := range issues {
		if issue.Path == path {
			return true
		}
	}
	return false
}
