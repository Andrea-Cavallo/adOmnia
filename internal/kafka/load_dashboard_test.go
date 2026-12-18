package kafka

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/IBM/sarama"
)

func TestProducerLoadDashboard(t *testing.T) {
	const topic = "dashboard-test"
	broker := sarama.NewMockBroker(t, 1)
	defer broker.Close()
	broker.SetHandlerByMap(map[string]sarama.MockResponse{
		"ApiVersionsRequest": sarama.NewMockApiVersionsResponse(t).SetApiKeys([]sarama.ApiVersionsResponseKey{{ApiKey: 0, MinVersion: 3, MaxVersion: 7}, {ApiKey: 3, MinVersion: 1, MaxVersion: 7}}),
		"MetadataRequest":    sarama.NewMockMetadataResponse(t).SetBroker(broker.Addr(), 1).SetLeader(topic, 0, 1),
		"ProduceRequest":     sarama.NewMockProduceResponse(t).SetVersion(7).SetError(topic, 0, sarama.ErrNoError),
	})
	body := fmt.Sprintf(`{"config":{"brokers":[%q],"topic":%q},"value":"{}","totalMsgs":12,"concurrency":3,"rampUpMs":20}`, broker.Addr(), topic)
	w := httptest.NewRecorder()
	kafkaLoadTestHandler(w, httptest.NewRequest("POST", "/kafka/loadtest", strings.NewReader(body)))
	var result KafkaLoadTestResult
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || !result.OK || result.Successful != 12 || result.TotalMessages != 12 || result.Throughput <= 0 || result.P95Ms < result.P50Ms || len(result.ThroughputTimeline) == 0 {
		t.Fatalf("unexpected result: %s", w.Body.String())
	}
}
