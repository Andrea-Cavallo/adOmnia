package kafka

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/IBM/sarama"
)

const testTopic = "orders"

// fakeCluster is a one-broker Kafka cluster that answers the admin, produce and fetch calls
// the panel makes. Each test adds only the responses it needs on top of the base ones.
func fakeCluster(t *testing.T, extra map[string]sarama.MockResponse) *sarama.MockBroker {
	t.Helper()
	broker := sarama.NewMockBroker(t, 1)
	t.Cleanup(broker.Close)
	handlers := map[string]sarama.MockResponse{
		"ApiVersionsRequest": allApiVersions(t),
		"MetadataRequest": sarama.NewMockMetadataResponse(t).
			SetBroker(broker.Addr(), 1).
			SetController(1).
			SetLeader(testTopic, 0, 1).
			SetLeader(testTopic, 1, 1).
			SetLeader("__consumer_offsets", 0, 1),
		"FindCoordinatorRequest": sarama.NewMockFindCoordinatorResponse(t).
			SetCoordinator(sarama.CoordinatorGroup, "billing", broker),
		"DescribeLogDirsRequest": sarama.NewMockDescribeLogDirsResponse(t).
			SetLogDirs("/data", map[string]int{testTopic: 2}),
	}
	maps.Copy(handlers, extra)
	broker.SetHandlerByMap(handlers)
	return broker
}

// allApiVersions advertises the API keys the client may use, so sarama keeps the versions it
// derives from the configured Kafka version. DescribeCluster is left out on purpose: the admin
// then falls back to metadata, which the mock answers. CreateTopics stops at v4 because the
// mock cannot encode the v5 topic results, IncrementalAlterConfigs at v0 for the same reason.
func allApiVersions(t *testing.T) *sarama.MockApiVersionsResponse {
	const (
		lastApiKey         = 70
		maxVersion         = 20
		createTopicsKey    = 19
		createTopicsMax    = 4
		describeClusterKey = 60
		alterConfigsKey    = 44
	)
	keys := make([]sarama.ApiVersionsResponseKey, 0, lastApiKey+1)
	for key := int16(0); key <= lastApiKey; key++ {
		switch key {
		case describeClusterKey:
			continue
		case alterConfigsKey:
			keys = append(keys, sarama.ApiVersionsResponseKey{ApiKey: key, MaxVersion: 0})
		case createTopicsKey:
			keys = append(keys, sarama.ApiVersionsResponseKey{ApiKey: key, MaxVersion: createTopicsMax})
		default:
			keys = append(keys, sarama.ApiVersionsResponseKey{ApiKey: key, MaxVersion: maxVersion})
		}
	}
	return sarama.NewMockApiVersionsResponse(t).SetApiKeys(keys)
}

// call posts body to handler and decodes the JSON reply.
func call(t *testing.T, handler http.HandlerFunc, body string) (int, map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	handler(w, httptest.NewRequest(http.MethodPost, "/kafka", strings.NewReader(body)))
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("response is not JSON (%d): %s", w.Code, w.Body.String())
	}
	return w.Code, out
}

func configJSON(broker *sarama.MockBroker) string {
	return fmt.Sprintf(`{"brokers":[%q],"topic":%q}`, broker.Addr(), testTopic)
}

func TestHandlersRejectBadRequests(t *testing.T) {
	handlers := map[string]http.HandlerFunc{
		"produce":         kafkaProduceHandler,
		"bulk-produce":    kafkaBulkProduceHandler,
		"loadtest":        kafkaLoadTestHandler,
		"consume":         kafkaConsumeHandler,
		"topics":          kafkaTopicsHandler,
		"cluster":         kafkaClusterOverviewHandler,
		"topic-detail":    kafkaTopicDetailHandler,
		"topic-create":    kafkaCreateTopicHandler,
		"topic-update":    kafkaUpdateTopicHandler,
		"topic-delete":    kafkaDeleteTopicHandler,
		"consumer-groups": kafkaConsumerGroupsHandler,
		"reset-offset":    kafkaResetOffsetHandler,
		"browse":          kafkaBrowseMessagesHandler,
	}
	for name, handler := range handlers {
		t.Run(name, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler(w, httptest.NewRequest(http.MethodGet, "/kafka", nil))
			if w.Code != http.StatusMethodNotAllowed {
				t.Errorf("GET: status %d, want 405", w.Code)
			}
			if code, _ := call(t, handler, "{not json"); code != http.StatusBadRequest {
				t.Errorf("bad JSON: status %d, want 400", code)
			}
			if code, _ := call(t, handler, `{"config":{"brokers":[]}}`); code != http.StatusBadRequest {
				t.Errorf("missing brokers: status %d, want 400", code)
			}
		})
	}
}

func TestHandlersReportAnUnreachableBroker(t *testing.T) {
	broker := sarama.NewMockBroker(t, 1)
	addr := broker.Addr()
	broker.Close()
	cfg := fmt.Sprintf(`{"brokers":[%q],"topic":%q}`, addr, testTopic)
	body := fmt.Sprintf(`{"config":%s,"topic":%q}`, cfg, testTopic)
	code, out := call(t, kafkaTopicDetailHandler, body)
	if code != http.StatusBadGateway || !strings.Contains(fmt.Sprint(out["error"]), "connect failed") {
		t.Fatalf("got %d %v, want 502 connect failed", code, out)
	}
}

func TestTopicsHandlerListsTopicsAndBrokers(t *testing.T) {
	broker := fakeCluster(t, nil)
	code, out := call(t, kafkaTopicsHandler, configJSON(broker))
	if code != http.StatusOK || out["ok"] != true {
		t.Fatalf("got %d %v", code, out)
	}
	topics := fmt.Sprint(out["topics"])
	if !strings.Contains(topics, testTopic) {
		t.Fatalf("topics = %s", topics)
	}
	if brokers := out["brokers"].([]any); len(brokers) != 1 {
		t.Fatalf("brokers = %v", brokers)
	}
}

func TestClusterOverviewSummarisesTheCluster(t *testing.T) {
	broker := fakeCluster(t, map[string]sarama.MockResponse{
		"DescribeConfigsRequest": sarama.NewMockDescribeConfigsResponse(t),
	})
	code, out := call(t, kafkaClusterOverviewHandler, fmt.Sprintf(`{"config":%s}`, configJSON(broker)))
	if code != http.StatusOK {
		t.Fatalf("got %d %v", code, out)
	}
	if out["health"] != "healthy" || out["controllerId"] != float64(1) || out["brokerCount"] != float64(1) {
		t.Fatalf("unexpected overview: %v", out)
	}
	if out["topicCount"] != float64(2) || out["internalTopicCount"] != float64(1) || out["partitionCount"] != float64(3) {
		t.Fatalf("unexpected topic counts: %v", out)
	}
}

func TestTopicDetailReturnsPartitionsOffsetsAndConfigs(t *testing.T) {
	broker := fakeCluster(t, map[string]sarama.MockResponse{
		"OffsetRequest": sarama.NewMockOffsetResponse(t).
			SetOffset(testTopic, 0, sarama.OffsetNewest, 10).
			SetOffset(testTopic, 0, sarama.OffsetOldest, 4).
			SetOffset(testTopic, 1, sarama.OffsetNewest, 3).
			SetOffset(testTopic, 1, sarama.OffsetOldest, 0),
		"DescribeConfigsRequest": sarama.NewMockDescribeConfigsResponse(t),
	})
	body := fmt.Sprintf(`{"config":%s,"topic":%q}`, configJSON(broker), testTopic)
	code, out := call(t, kafkaTopicDetailHandler, body)
	if code != http.StatusOK {
		t.Fatalf("got %d %v", code, out)
	}
	partitions := out["partitions"].([]any)
	if len(partitions) != 2 {
		t.Fatalf("partitions = %v", partitions)
	}
	first := partitions[0].(map[string]any)
	if first["id"] != float64(0) || first["messages"] != float64(6) || first["latestOffset"] != float64(10) {
		t.Fatalf("partition 0 = %v", first)
	}
	if configs := out["configs"].([]any); len(configs) == 0 {
		t.Fatal("expected the topic configuration entries")
	}
}

func TestCreateUpdateAndDeleteTopic(t *testing.T) {
	broker := fakeCluster(t, map[string]sarama.MockResponse{
		"CreateTopicsRequest":            sarama.NewMockCreateTopicsResponse(t),
		"CreatePartitionsRequest":        sarama.NewMockCreatePartitionsResponse(t),
		"IncrementalAlterConfigsRequest": sarama.NewMockIncrementalAlterConfigsResponse(t),
		"DeleteTopicsRequest":            sarama.NewMockDeleteTopicsResponse(t),
	})
	cfg := configJSON(broker)

	create := fmt.Sprintf(`{"config":%s,"topic":"payments","configs":{"retention.ms":"1000"}}`, cfg)
	if code, out := call(t, kafkaCreateTopicHandler, create); code != http.StatusOK || out["topic"] != "payments" {
		t.Fatalf("create: %d %v", code, out)
	}
	update := fmt.Sprintf(`{"config":%s,"topic":%q,"partitions":4,"configs":{"retention.ms":"5000"},"deleteConfigs":["cleanup.policy"]}`, cfg, testTopic)
	if code, out := call(t, kafkaUpdateTopicHandler, update); code != http.StatusOK {
		t.Fatalf("update: %d %v", code, out)
	}
	remove := fmt.Sprintf(`{"config":%s,"topic":"payments"}`, cfg)
	if code, out := call(t, kafkaDeleteTopicHandler, remove); code != http.StatusOK {
		t.Fatalf("delete: %d %v", code, out)
	}
}

func TestDeleteTopicReportsBrokerError(t *testing.T) {
	broker := fakeCluster(t, map[string]sarama.MockResponse{
		"DeleteTopicsRequest": sarama.NewMockDeleteTopicsResponse(t).SetError(sarama.ErrTopicAuthorizationFailed),
	})
	body := fmt.Sprintf(`{"config":%s,"topic":%q}`, configJSON(broker), testTopic)
	if code, out := call(t, kafkaDeleteTopicHandler, body); code != http.StatusBadGateway {
		t.Fatalf("got %d %v, want 502", code, out)
	}
}

func TestConsumerGroupsReportLag(t *testing.T) {
	broker := fakeCluster(t, map[string]sarama.MockResponse{
		"ListGroupsRequest": sarama.NewMockListGroupsResponse(t).AddGroup("billing", "consumer"),
		"DescribeGroupsRequest": sarama.NewMockDescribeGroupsResponse(t).AddGroupDescription("billing", &sarama.GroupDescription{
			GroupId: "billing", State: "Stable", Protocol: "range",
		}),
		"OffsetFetchRequest": sarama.NewMockOffsetFetchResponse(t).
			SetOffset("billing", testTopic, 0, 7, "", sarama.ErrNoError),
		"OffsetRequest": sarama.NewMockOffsetResponse(t).
			SetOffset(testTopic, 0, sarama.OffsetNewest, 10),
	})
	body := fmt.Sprintf(`{"config":%s,"topic":%q}`, configJSON(broker), testTopic)
	code, out := call(t, kafkaConsumerGroupsHandler, body)
	if code != http.StatusOK {
		t.Fatalf("got %d %v", code, out)
	}
	groups := out["groups"].([]any)
	if len(groups) != 1 {
		t.Fatalf("groups = %v", groups)
	}
	group := groups[0].(map[string]any)
	if group["groupId"] != "billing" || group["state"] != "Stable" || group["protocol"] != "range" || group["totalLag"] != float64(3) {
		t.Fatalf("group = %v", group)
	}
}

func TestResetOffsetToEarliest(t *testing.T) {
	broker := fakeCluster(t, map[string]sarama.MockResponse{
		"OffsetRequest":       sarama.NewMockOffsetResponse(t).SetOffset(testTopic, 0, sarama.OffsetOldest, 2),
		"OffsetCommitRequest": sarama.NewMockOffsetCommitResponse(t),
	})
	body := fmt.Sprintf(`{"config":%s,"group":"billing","topic":%q,"partition":0,"mode":"earliest"}`, configJSON(broker), testTopic)
	code, out := call(t, kafkaResetOffsetHandler, body)
	if code != http.StatusOK || out["offset"] != float64(2) {
		t.Fatalf("got %d %v", code, out)
	}
	missing := fmt.Sprintf(`{"config":%s,"topic":%q}`, configJSON(broker), testTopic)
	if code, _ := call(t, kafkaResetOffsetHandler, missing); code != http.StatusBadRequest {
		t.Fatalf("a reset without a group must be rejected, got %d", code)
	}
}

func TestProduceSendsOneMessage(t *testing.T) {
	broker := fakeCluster(t, map[string]sarama.MockResponse{
		"ProduceRequest": sarama.NewMockProduceResponse(t).SetError(testTopic, 0, sarama.ErrNoError),
	})
	body := fmt.Sprintf(`{"config":%s,"key":"k1","value":"{}","headers":{"trace":"1"},"partition":0}`, configJSON(broker))
	code, out := call(t, kafkaProduceHandler, body)
	if code != http.StatusOK || out["ok"] != true || out["topic"] != testTopic {
		t.Fatalf("got %d %v", code, out)
	}
}

func TestBulkProduceVariesTheChosenField(t *testing.T) {
	broker := fakeCluster(t, map[string]sarama.MockResponse{
		"ProduceRequest": sarama.NewMockProduceResponse(t).
			SetError(testTopic, 0, sarama.ErrNoError).
			SetError(testTopic, 1, sarama.ErrNoError),
	})
	body := fmt.Sprintf(`{"config":%s,"key":"k","value":"{\"id\":1}","count":5,"varyField":"id"}`, configJSON(broker))
	code, out := call(t, kafkaBulkProduceHandler, body)
	if code != http.StatusOK || out["ok"] != true {
		t.Fatalf("got %d %v", code, out)
	}
}

func TestBrowseReturnsMatchingMessages(t *testing.T) {
	broker := fakeCluster(t, map[string]sarama.MockResponse{
		"OffsetRequest": sarama.NewMockOffsetResponse(t).
			SetOffset(testTopic, 0, sarama.OffsetOldest, 0).
			SetOffset(testTopic, 0, sarama.OffsetNewest, 3),
		"FetchRequest": sarama.NewMockFetchResponse(t, 1).
			SetMessageWithKey(testTopic, 0, 0, sarama.StringEncoder("order-1"), sarama.StringEncoder(`{"status":"PAID"}`)).
			SetMessageWithKey(testTopic, 0, 1, sarama.StringEncoder("order-2"), sarama.StringEncoder(`{"status":"open"}`)).
			SetMessageWithKey(testTopic, 0, 2, sarama.StringEncoder("order-3"), sarama.StringEncoder(`{"status":"paid"}`)).
			SetHighWaterMark(testTopic, 0, 3),
	})
	body := fmt.Sprintf(`{"config":%s,"topic":%q,"partition":0,"valueContains":"paid","maxWait":3}`, configJSON(broker), testTopic)
	code, out := call(t, kafkaBrowseMessagesHandler, body)
	if code != http.StatusOK {
		t.Fatalf("got %d %v", code, out)
	}
	messages := out["messages"].([]any)
	if len(messages) != 2 {
		t.Fatalf("expected the two paid orders, got %v", messages)
	}
	if key := messages[0].(map[string]any)["key"]; key != "order-1" {
		t.Fatalf("messages must be sorted by offset, first key = %v", key)
	}
}

func TestKafkaMessageMatchesFilters(t *testing.T) {
	msg := KafkaMessage{Key: "Order-42", Value: `{"Status":"PAID"}`, Headers: map[string]string{"tenant": "ACME"}}
	cases := []struct {
		name string
		req  KafkaBrowseRequest
		want bool
	}{
		{"no filter", KafkaBrowseRequest{}, true},
		{"key case-insensitive", KafkaBrowseRequest{KeyContains: "order-4"}, true},
		{"key mismatch", KafkaBrowseRequest{KeyContains: "invoice"}, false},
		{"value case-insensitive", KafkaBrowseRequest{ValueContains: "paid"}, true},
		{"value longer than message", KafkaBrowseRequest{ValueContains: strings.Repeat("x", 100)}, false},
		{"header present", KafkaBrowseRequest{HeaderKey: "tenant"}, true},
		{"header value", KafkaBrowseRequest{HeaderKey: "tenant", HeaderValue: "acme"}, true},
		{"header value mismatch", KafkaBrowseRequest{HeaderKey: "tenant", HeaderValue: "globex"}, false},
		{"header missing", KafkaBrowseRequest{HeaderKey: "region"}, false},
	}
	for _, tc := range cases {
		if got := kafkaMessageMatches(msg, tc.req); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestVaryJSONField(t *testing.T) {
	cases := []struct {
		in, field, want string
	}{
		{`{"id":"order"}`, "id", `"id":"order-3"`},
		{`{"id":10}`, "id", `"id":13`},
		{`{"id":true}`, "id", `"id":"true-3"`},
		{`{"other":1}`, "id", `"id":"item-3"`},
	}
	for _, tc := range cases {
		if got := varyJsonField(tc.in, tc.field, 3); !strings.Contains(got, tc.want) {
			t.Errorf("varyJsonField(%s) = %s, want it to contain %s", tc.in, got, tc.want)
		}
	}
	if got := varyJsonField("not json", "id", 1); got != "not json" {
		t.Errorf("invalid JSON must pass through unchanged, got %s", got)
	}
}

func TestFlattenGroupOffsetsSortsByTopicAndPartition(t *testing.T) {
	if items := flattenGroupOffsets(nil); len(items) != 0 {
		t.Fatalf("nil response = %v", items)
	}
	resp := &sarama.OffsetFetchResponse{}
	resp.AddBlock("b-topic", 1, &sarama.OffsetFetchResponseBlock{Offset: 5})
	resp.AddBlock("a-topic", 2, &sarama.OffsetFetchResponseBlock{Offset: 7})
	resp.AddBlock("a-topic", 0, &sarama.OffsetFetchResponseBlock{Offset: 1})
	items := flattenGroupOffsets(resp)
	var order []string
	for _, item := range items {
		order = append(order, fmt.Sprintf("%s/%d", item["topic"], item["partition"]))
	}
	if got := strings.Join(order, ","); got != "a-topic/0,a-topic/2,b-topic/1" {
		t.Fatalf("order = %s", got)
	}
}

func TestRegisterHandlersMountsEveryEndpoint(t *testing.T) {
	mux := http.NewServeMux()
	RegisterHandlers(mux)
	for _, path := range []string{"/kafka/produce", "/kafka/topics", "/kafka/browse", "/kafka/reset-offset"} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: status %d, want the handler's 405", path, w.Code)
		}
	}
}
