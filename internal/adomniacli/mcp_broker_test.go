package adomniacli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/kafka"
)

func TestMCPBrokerToolsAreRegisteredWithSchemas(t *testing.T) {
	tools := mcpBrokerTools(map[string]any{"brokers": map[string]any{"type": "array"}})
	if len(tools) != 4 {
		t.Fatalf("broker tools = %d", len(tools))
	}
	byName := map[string]mcpTool{}
	for _, tool := range tools {
		byName[tool.Name] = tool
		if tool.Title == "" || tool.InputSchema["type"] != "object" || tool.Annotations == nil {
			t.Errorf("incomplete broker tool %s", tool.Name)
		}
		if !mcpKnownTool(tool.Name) {
			t.Errorf("%s is not in mcpTools()", tool.Name)
		}
	}
	if byName["kafka_test_connection"].Annotations["readOnlyHint"] != true {
		t.Fatal("kafka_test_connection must be read-only")
	}
	if byName["kafka_create_topics"].Annotations["openWorldHint"] != true {
		t.Fatal("kafka_create_topics talks to the network")
	}
	if !brokerTool("broker_prepare") || !brokerTool("broker_save") || brokerTool("kafka_topics") {
		t.Fatal("brokerTool")
	}
}

func TestPrettyJSONAndAbsoluteTLSFiles(t *testing.T) {
	if prettyJSON(`{"b":1,"a":2}`) != "{\n  \"b\": 1,\n  \"a\": 2\n}" {
		t.Fatalf("prettyJSON = %q", prettyJSON(`{"b":1,"a":2}`))
	}
	if prettyJSON("not-json") != "not-json" {
		t.Fatal("invalid JSON must be returned unchanged")
	}

	workspace := t.TempDir()
	server := &mcpServer{workspace: workspace}
	absoluteCert := filepath.Join(t.TempDir(), "cert.pem")
	resolved := server.absoluteTLSFiles(kafka.TLSFiles{CAFile: "certs/ca.pem", CertFile: absoluteCert})
	if resolved.CAFile != filepath.Join(workspace, "certs/ca.pem") {
		t.Fatalf("relative CA = %q", resolved.CAFile)
	}
	if resolved.CertFile != absoluteCert {
		t.Fatalf("absolute cert = %q", resolved.CertFile)
	}
	if server.absoluteTLSFiles(kafka.TLSFiles{}).CAFile != "" {
		t.Fatal("empty path must stay empty")
	}
}

func TestMCPBrokerToolArgumentErrors(t *testing.T) {
	server := &mcpServer{}
	if _, err := server.callBrokerTool("broker_prepare", []byte(`{`)); err == nil || !strings.Contains(err.Error(), "invalid arguments") {
		t.Fatalf("invalid JSON = %v", err)
	}
	if _, err := server.callBrokerTool("broker_prepare", []byte(`{"name":"local"}`)); err == nil || !strings.Contains(err.Error(), "name and brokers") {
		t.Fatalf("missing brokers = %v", err)
	}
	if _, err := server.callBrokerTool("broker_save", []byte(`{"brokers":["localhost:9092"]}`)); err == nil || !strings.Contains(err.Error(), "name and brokers") {
		t.Fatalf("missing name = %v", err)
	}
	if _, err := server.kafkaCreateTopics(kafka.KafkaBrokerConfig{Brokers: []string{"127.0.0.1:1"}}, []byte(`{"brokers":["127.0.0.1:1"]}`)); err == nil || !strings.Contains(err.Error(), "topics are required") {
		t.Fatalf("missing topics = %v", err)
	}
	if _, err := server.kafkaCreateTopics(kafka.KafkaBrokerConfig{Brokers: []string{"127.0.0.1:1"}}, []byte(`{`)); err == nil || !strings.Contains(err.Error(), "invalid arguments") {
		t.Fatalf("invalid create args = %v", err)
	}
}

func TestKafkaTestConnectionReportsFailure(t *testing.T) {
	_, err := kafkaTestConnection(kafka.KafkaBrokerConfig{Brokers: []string{"127.0.0.1:1"}})
	if err == nil || !strings.Contains(err.Error(), "connection failed") {
		t.Fatalf("expected connection failure, got %v", err)
	}
}

func TestMCPBrokerPrepareRequiresTheOpenApp(t *testing.T) {
	previous := appOpen
	appOpen = func() bool { return false }
	t.Cleanup(func() { appOpen = previous })

	text, isErr := callMCPTool(t, "", "broker_prepare", map[string]any{
		"name": "Payments", "brokers": []string{"127.0.0.1:1"},
		"topics": []map[string]any{{"name": "orders", "format": map[string]any{"value": map[string]any{"id": 1}}}},
	})
	if !isErr {
		t.Fatalf("broker_prepare without the app must fail: %s", text)
	}
}

func TestAbsoluteTLSFilesFallsBackToWorkingDirectory(t *testing.T) {
	server := &mcpServer{}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	resolved := server.absoluteTLSFiles(kafka.TLSFiles{KeyFile: "client.key"})
	if resolved.KeyFile != filepath.Join(cwd, "client.key") && resolved.KeyFile != "client.key" {
		t.Fatalf("cwd fallback = %q", resolved.KeyFile)
	}
}
