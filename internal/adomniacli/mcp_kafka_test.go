package adomniacli

import (
	"os"
	"strings"
	"testing"
	"time"
)

// Against a real broker: ADOMNIA_TEST_KAFKA=localhost:29092 with a topic created beforehand,
// e.g. `rpk topic create orders -p 3`. Skipped otherwise.
func TestMCPKafkaProduceBrowseAndLoadTestOnARealBroker(t *testing.T) {
	broker := os.Getenv("ADOMNIA_TEST_KAFKA")
	if broker == "" {
		t.Skip("set ADOMNIA_TEST_KAFKA=host:port to run against a real broker")
	}
	brokers := []string{broker}
	topic := "orders"
	marker := "mcp-" + time.Now().Format("150405.000000")

	text, isErr := callMCPTool(t, "", "kafka_topics", map[string]any{"brokers": brokers})
	if isErr || !strings.Contains(text, topic) {
		t.Fatalf("topics = %s", text)
	}
	text, isErr = callMCPTool(t, "", "kafka_produce", map[string]any{
		"brokers": brokers, "topic": topic, "key": "order-42",
		"value":   map[string]any{"id": 42, "marker": marker, "items": []string{"book"}},
		"headers": map[string]any{"content-type": "application/json", "x-source": "mcp"},
	})
	if isErr || !strings.Contains(text, `"ok":true`) || !strings.Contains(text, `"offset"`) {
		t.Fatalf("produce = %s", text)
	}
	text, isErr = callMCPTool(t, "", "kafka_browse", map[string]any{"brokers": brokers, "topic": topic, "valueContains": marker, "maxMsgs": 10, "maxWait": 3})
	if isErr || !strings.Contains(text, `order-42`) || !strings.Contains(text, `x-source`) || !strings.Contains(text, `\"items\":[\"book\"]`) {
		t.Fatalf("browse must return the record with its key, headers and compact JSON: %s", text)
	}
	text, isErr = callMCPTool(t, "", "kafka_load_test", map[string]any{"brokers": brokers, "topic": topic, "value": map[string]any{"id": 0, "marker": marker}, "varyField": "id", "concurrency": 5, "totalMsgs": 200})
	if isErr || !strings.Contains(text, `"successes":200`) || !strings.Contains(text, `"failures":0`) {
		t.Fatalf("load test = %s", text)
	}
	t.Log(text[:min(len(text), 400)])
}
