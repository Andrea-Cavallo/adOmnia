package kafka

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/IBM/sarama"
	"github.com/xdg-go/scram"
)

type covAdmin struct {
	sarama.ClusterAdmin
	logDirs map[int32][]sarama.DescribeLogDirsResponseDirMetadata
	logErr  error
	topics  []string
	topErr  error
	desc    []*sarama.TopicMetadata
}

func (a *covAdmin) DescribeLogDirs(ids []int32) (map[int32][]sarama.DescribeLogDirsResponseDirMetadata, error) {
	if a.logErr != nil {
		return nil, a.logErr
	}
	return a.logDirs, nil
}
func (a *covAdmin) ListTopics() (map[string]sarama.TopicDetail, error) {
	if a.topErr != nil {
		return nil, a.topErr
	}
	out := map[string]sarama.TopicDetail{}
	for _, name := range a.topics {
		out[name] = sarama.TopicDetail{NumPartitions: 1}
	}
	return out, nil
}
func (a *covAdmin) DescribeTopics(topics []string) ([]*sarama.TopicMetadata, error) {
	if a.topErr != nil {
		return nil, a.topErr
	}
	return a.desc, nil
}
func (a *covAdmin) DescribeCluster() ([]*sarama.Broker, int32, error) {
	return nil, 0, errors.New("cluster fail")
}
func (a *covAdmin) ListOffsets(req map[string]map[int32]int64, options *sarama.ListOffsetsOptions) (map[string]map[int32]*sarama.OffsetResult, error) {
	return map[string]map[int32]*sarama.OffsetResult{}, nil
}
func (a *covAdmin) Close() error { return nil }

func TestKafkaCovExtraTLSAndScramAndConfig(t *testing.T) {
	certFile, keyFile := writePEM(t, t.TempDir())
	// Invalid CA PEM.
	badCA := filepath.Join(t.TempDir(), "bad.pem")
	_ = os.WriteFile(badCA, []byte("not pem"), 0o600)
	if _, err := (TLSFiles{CAFile: badCA}).tlsConfig(); err == nil || !strings.Contains(err.Error(), "no PEM") {
		t.Fatalf("bad CA err = %v", err)
	}
	if _, err := (TLSFiles{CAFile: filepath.Join(t.TempDir(), "missing.pem")}).tlsConfig(); err == nil || !strings.Contains(err.Error(), "read CA file") {
		t.Fatalf("missing CA err = %v", err)
	}
	// Both cert and key present but invalid pair.
	if _, err := (TLSFiles{CertFile: certFile, KeyFile: badCA}).tlsConfig(); err == nil || !strings.Contains(err.Error(), "load client certificate") {
		t.Fatalf("bad key pair err = %v", err)
	}
	// Only key present fails like only cert.
	if _, err := (TLSFiles{KeyFile: keyFile}).tlsConfig(); err == nil || !strings.Contains(err.Error(), "both") {
		t.Fatalf("only key err = %v", err)
	}
	// InsecureSkipVerify only gives a config.
	if cfg, err := (TLSFiles{InsecureSkipVerify: true}).tlsConfig(); err != nil || cfg == nil || !cfg.InsecureSkipVerify {
		t.Fatalf("insecure config = %+v %v", cfg, err)
	}
	if _, err := (failingDialer{err: errors.New("broken")}).Dial("tcp", "x"); err == nil || err.Error() != "broken" {
		t.Fatalf("failingDialer = %v", err)
	}
	// TestConnection success filters internal topics.
	broker := fakeCluster(t, nil)
	brokers, topics, err := TestConnection(KafkaBrokerConfig{Brokers: []string{broker.Addr()}})
	if err != nil || brokers != 1 {
		t.Fatalf("TestConnection = %d %v %v", brokers, topics, err)
	}
	for _, topic := range topics {
		if strings.HasPrefix(topic, "__") {
			t.Fatalf("internal topic leaked: %v", topics)
		}
	}
	if _, _, err := TestConnection(KafkaBrokerConfig{Brokers: []string{"127.0.0.1:1"}}); err == nil {
		t.Fatal("unreachable TestConnection succeeded")
	}

	// newSaramaConfig options.
	sc := newSaramaConfig(KafkaBrokerConfig{ClientID: "custom"})
	if sc.ClientID != "custom" {
		t.Fatalf("client id = %q", sc.ClientID)
	}
	if sc := newSaramaConfig(KafkaBrokerConfig{}); sc.ClientID != "adomnia" {
		t.Fatalf("default client id = %q", sc.ClientID)
	}
	for mechanism, want := range map[string]sarama.SASLMechanism{
		"SCRAM-SHA-256": sarama.SASLTypeSCRAMSHA256,
		"SCRAM-SHA-512": sarama.SASLTypeSCRAMSHA512,
		"PLAIN":         sarama.SASLTypePlaintext,
		"":              sarama.SASLTypePlaintext,
	} {
		cfg := newSaramaConfig(KafkaBrokerConfig{SASL: &SASL{Enabled: true, Username: "u", Password: "p", Mechanism: mechanism}})
		if !cfg.Net.SASL.Enable || cfg.Net.SASL.User != "u" || cfg.Net.SASL.Mechanism != want {
			t.Errorf("mechanism %q => %+v", mechanism, cfg.Net.SASL)
		}
		if cfg.Net.SASL.SCRAMClientGeneratorFunc != nil {
			client := cfg.Net.SASL.SCRAMClientGeneratorFunc()
			if client == nil {
				t.Errorf("nil SCRAM client for %q", mechanism)
			}
		}
	}
	// TLS error puts failing dialer in place.
	cfg := newSaramaConfig(KafkaBrokerConfig{TLS: true, CAFile: badCA})
	if !cfg.Net.Proxy.Enable || cfg.Net.Proxy.Dialer == nil || cfg.Net.TLS.Config != nil {
		t.Fatalf("tls error config = %+v", cfg.Net)
	}
	if _, err := cfg.Net.Proxy.Dialer.Dial("tcp", "x"); err == nil || !strings.Contains(err.Error(), "no PEM") {
		t.Fatalf("failing dialer error = %v", err)
	}
	cfg = newSaramaConfig(KafkaBrokerConfig{TLS: true, InsecureSkipVerify: true})
	if cfg.Net.TLS.Config == nil || !cfg.Net.TLS.Config.InsecureSkipVerify {
		t.Fatalf("tls valid config = %+v", cfg.Net.TLS)
	}

	// XDGSCRAMClient methods.
	for _, gen := range []scram.HashGeneratorFcn{SHA256, SHA512} {
		client := &XDGSCRAMClient{HashGeneratorFcn: gen}
		if err := client.Begin("user", "pass", ""); err != nil {
			t.Fatal(err)
		}
		if client.Done() {
			t.Fatal("conversation should not be done after Begin")
		}
		response, err := client.Step("")
		if err != nil || response == "" {
			t.Fatalf("Step = %q %v", response, err)
		}
		if client.Done() {
			t.Fatal("conversation should not be done after first step")
		}
	}
}

func TestKafkaCovExtraBrowseHelpers(t *testing.T) {
	if !containsFold("Hello World", "world") || containsFold("abc", "abcd") || !containsFold("abc", "") {
		t.Fatal("containsFold mismatch")
	}
	if containsLower("abc", "z") || !containsLower("AbC", "bC") || !containsLower("a", "A") {
		t.Fatal("containsLower mismatch")
	}
	if lowerRune('A') != 'a' || lowerRune('a') != 'a' || lowerRune('1') != '1' {
		t.Fatal("lowerRune mismatch")
	}
	if maxInt64(1, 2) != 2 || maxInt64(3, 2) != 3 {
		t.Fatal("maxInt64 mismatch")
	}
	msg := kafkaMessageFromSarama(&sarama.ConsumerMessage{
		Key: []byte("k"), Value: []byte("v"), Partition: 2, Offset: 7,
		Timestamp: time.Unix(100, 0), Headers: []*sarama.RecordHeader{{Key: []byte("h"), Value: []byte("x")}},
	})
	if msg.Key != "k" || msg.Headers["h"] != "x" || msg.Size != 4 || msg.Partition != 2 || msg.Offset != 7 || msg.Timestamp == "" {
		t.Fatalf("message = %+v", msg)
	}

	broker := fakeCluster(t, map[string]sarama.MockResponse{
		"OffsetRequest": sarama.NewMockOffsetResponse(t).
			SetOffset(testTopic, 0, sarama.OffsetNewest, 10).
			SetOffset(testTopic, 0, sarama.OffsetOldest, 2).
			SetOffset(testTopic, 0, 12345, 7),
	})
	client, err := sarama.NewClient([]string{broker.Addr()}, newSaramaConfig(KafkaBrokerConfig{}))
	if err != nil {
		t.Fatal(err)
	}
	offset := int64(4)
	ts := int64(12345)
	if got := browseStartOffset(client, KafkaBrowseRequest{Topic: testTopic}, 0); got != sarama.OffsetOldest {
		t.Fatalf("oldest offset = %d", got)
	}
	if got := browseStartOffset(client, KafkaBrowseRequest{Topic: testTopic, Tail: true}, 0); got != sarama.OffsetNewest {
		t.Fatalf("newest offset = %d", got)
	}
	if got := browseStartOffset(client, KafkaBrowseRequest{Topic: testTopic, Offset: &offset}, 0); got != 4 {
		t.Fatalf("explicit offset = %d", got)
	}
	if got := browseStartOffset(client, KafkaBrowseRequest{Topic: testTopic, TimestampMs: &ts}, 0); got != 7 {
		t.Fatalf("timestamp offset = %d", got)
	}
	// Browse with no matching partitions returns empty.
	consumer, err := sarama.NewConsumerFromClient(client)
	if err != nil {
		t.Fatal(err)
	}
	defer consumer.Close()
	if messages := browsePartitions(context.Background(), client, consumer, KafkaBrowseRequest{Topic: testTopic, MaxMsgs: 5, MaxWait: 1}, nil); len(messages) != 0 {
		t.Fatalf("no partitions messages = %+v", messages)
	}
	// Closed client GetOffset error falls back to default.
	_ = client.Close()
	if got := browseStartOffset(client, KafkaBrowseRequest{Topic: testTopic, TimestampMs: &ts, Offset: &offset}, 0); got != 4 {
		t.Fatalf("fallback after close = %d", got)
	}

	// Browse handler unreachable broker.
	closed := sarama.NewMockBroker(t, 1)
	addr := closed.Addr()
	closed.Close()
	code, _ := call(t, kafkaBrowseMessagesHandler, fmt.Sprintf(`{"config":{"brokers":[%q]},"topic":%q}`, addr, testTopic))
	if code != http.StatusBadGateway {
		t.Fatalf("browse closed = %d", code)
	}
}

func TestKafkaCovExtraProduceConsumeAndHandlersUnreachable(t *testing.T) {
	closed := sarama.NewMockBroker(t, 1)
	addr := closed.Addr()
	closed.Close()
	cfg := fmt.Sprintf(`"config":{"brokers":[%q],"topic":%q}`, addr, testTopic)
	bodies := map[string]string{
		"produce":         `{` + cfg + `,"value":"v"}`,
		"bulk":            `{` + cfg + `,"value":"v"}`,
		"loadtest":        `{` + cfg + `,"value":"v"}`,
		"consume":         `{` + cfg + `}`,
		"topics":          `{"brokers":[` + fmt.Sprintf("%q", addr) + `]}`,
		"cluster":         `{` + cfg + `}`,
		"topic-detail":    `{` + cfg + `,"topic":"orders"}`,
		"topic-create":    `{` + cfg + `,"topic":"orders"}`,
		"topic-update":    `{` + cfg + `,"topic":"orders"}`,
		"topic-delete":    `{` + cfg + `,"topic":"orders"}`,
		"consumer-groups": `{` + cfg + `}`,
		"reset-offset":    `{` + cfg + `,"group":"g","topic":"orders"}`,
		"browse":          `{` + cfg + `,"topic":"orders"}`,
	}
	handlers := map[string]http.HandlerFunc{
		"produce": kafkaProduceHandler, "bulk": kafkaBulkProduceHandler, "loadtest": kafkaLoadTestHandler,
		"consume": kafkaConsumeHandler, "topics": kafkaTopicsHandler, "cluster": kafkaClusterOverviewHandler,
		"topic-detail": kafkaTopicDetailHandler, "topic-create": kafkaCreateTopicHandler,
		"topic-update": kafkaUpdateTopicHandler, "topic-delete": kafkaDeleteTopicHandler,
		"consumer-groups": kafkaConsumerGroupsHandler, "reset-offset": kafkaResetOffsetHandler,
		"browse": kafkaBrowseMessagesHandler,
	}
	for name, body := range bodies {
		code, out := call(t, handlers[name], body)
		if code != http.StatusBadGateway {
			t.Errorf("%s closed broker = %d %v", name, code, out)
		}
	}

	// Single-partition broker for deterministic produce error/success.
	single := sarama.NewMockBroker(t, 1)
	t.Cleanup(single.Close)
	single.SetHandlerByMap(map[string]sarama.MockResponse{
		"ApiVersionsRequest": allApiVersions(t),
		"MetadataRequest":    sarama.NewMockMetadataResponse(t).SetBroker(single.Addr(), 1).SetController(1).SetLeader(testTopic, 0, 1),
		"ProduceRequest":     sarama.NewMockProduceResponse(t).SetError(testTopic, 0, sarama.ErrNotLeaderForPartition),
	})
	singleCfg := fmt.Sprintf(`{"brokers":[%q],"topic":%q}`, single.Addr(), testTopic)
	code, out := call(t, kafkaBulkProduceHandler, fmt.Sprintf(`{"config":%s,"key":"k","value":"v","delayMs":1,"headers":{"h":"1"},"count":2}`, singleCfg))
	if code != http.StatusOK || out["count"] != float64(2) || out["failures"] != float64(2) || out["successes"] != float64(0) {
		t.Fatalf("bulk error produce = %d %v", code, out)
	}
	// Bulk count defaults to 10 when <1.
	okSingle := sarama.NewMockBroker(t, 1)
	t.Cleanup(okSingle.Close)
	okSingle.SetHandlerByMap(map[string]sarama.MockResponse{
		"ApiVersionsRequest": allApiVersions(t),
		"MetadataRequest":    sarama.NewMockMetadataResponse(t).SetBroker(okSingle.Addr(), 1).SetController(1).SetLeader(testTopic, 0, 1),
		"ProduceRequest":     sarama.NewMockProduceResponse(t).SetError(testTopic, 0, sarama.ErrNoError),
	})
	okSingleCfg := fmt.Sprintf(`{"brokers":[%q],"topic":%q}`, okSingle.Addr(), testTopic)
	code, out = call(t, kafkaBulkProduceHandler, fmt.Sprintf(`{"config":%s,"value":"v","count":0}`, okSingleCfg))
	if code != http.StatusOK || out["count"] != float64(10) || out["successes"] != float64(10) {
		t.Fatalf("bulk default count = %d %v", code, out)
	}

	// Produce single error response.
	code, out = call(t, kafkaProduceHandler, fmt.Sprintf(`{"config":%s,"value":"v"}`, singleCfg))
	if code != http.StatusBadGateway || !strings.Contains(fmt.Sprint(out["error"]), "produce failed") {
		t.Fatalf("produce error = %d %v", code, out)
	}

	// Loadtest handler success with small TotalMsgs and varyField/key/headers.
	code, out = call(t, kafkaLoadTestHandler, fmt.Sprintf(`{"config":%s,"key":"k","value":"{\"id\":1}","varyField":"id","headers":{"h":"1"},"totalMsgs":2,"concurrency":1,"rampUpMs":-1}`, okSingleCfg))
	if code != http.StatusOK || out["ok"] != true || out["successes"] != float64(2) {
		t.Fatalf("loadtest success = %d %v", code, out)
	}
	// Loadtest handler error responses populate error samples.
	code, out = call(t, kafkaLoadTestHandler, fmt.Sprintf(`{"config":%s,"value":"v","totalMsgs":4,"concurrency":1,"durationS":-1}`, singleCfg))
	if code != http.StatusOK || out["ok"] != false || out["failures"] != float64(4) {
		t.Fatalf("loadtest failure = %d %v", code, out)
	}
	// reserveKafkaMessageIndex boundaries.
	var seq atomic.Int64
	if _, ok := reserveKafkaMessageIndex(&seq, 0); ok {
		t.Fatal("reserve with total 0 succeeded")
	}
	if idx, ok := reserveKafkaMessageIndex(&seq, 1); !ok || idx != 0 {
		t.Fatalf("reserve first = %d %v", idx, ok)
	}
	if _, ok := reserveKafkaMessageIndex(&seq, 1); ok {
		t.Fatal("reserve past total succeeded")
	}
}

func TestKafkaCovExtraAdminAndHelpers(t *testing.T) {
	// partitionSizes with DescribeLogDirs error and with dirs.
	admin := &covAdmin{logErr: errors.New("denied")}
	if sizes := partitionSizes(admin, []int32{1}); len(sizes) != 0 {
		t.Fatalf("partitionSizes error = %v", sizes)
	}
	admin = &covAdmin{logDirs: map[int32][]sarama.DescribeLogDirsResponseDirMetadata{
		1: {
			{ErrorCode: sarama.ErrNoError, Topics: []sarama.DescribeLogDirsResponseTopic{
				{Topic: "orders", Partitions: []sarama.DescribeLogDirsResponsePartition{{PartitionID: 0, Size: 10}, {PartitionID: 1, Size: 20}}},
			}},
			{ErrorCode: sarama.ErrNoError, Topics: []sarama.DescribeLogDirsResponseTopic{
				{Topic: "orders", Partitions: []sarama.DescribeLogDirsResponsePartition{{PartitionID: 0, Size: 30}}},
			}},
			{ErrorCode: sarama.ErrInvalidRequest, Topics: []sarama.DescribeLogDirsResponseTopic{
				{Topic: "bad", Partitions: []sarama.DescribeLogDirsResponsePartition{{PartitionID: 0, Size: 999}}},
			}},
		},
	}}
	sizes := partitionSizes(admin, []int32{1})
	if sizes["orders"][0] != 30 || sizes["orders"][1] != 20 || sizes["bad"] != nil {
		t.Fatalf("partitionSizes = %v", sizes)
	}
	if sumSizes(sizes["orders"]) != 50 {
		t.Fatalf("sumSizes = %d", sumSizes(sizes["orders"]))
	}
	if ids := brokerIDs(&covClient{brokers: []*sarama.Broker{}}); len(ids) != 0 {
		t.Fatalf("brokerIDs empty = %v", ids)
	}

	// flattenGroupOffsets with Groups blocks.
	resp := &sarama.OffsetFetchResponse{}
	group := sarama.OffsetFetchResponseGroup{GroupId: "g"}
	group.AddBlock("z-topic", 1, &sarama.OffsetFetchResponseBlock{Offset: 9, Err: sarama.ErrNoError})
	resp.Groups = []sarama.OffsetFetchResponseGroup{group}
	items := flattenGroupOffsets(resp)
	if len(items) != 1 || items[0]["topic"] != "z-topic" || items[0]["offset"] != int64(9) {
		t.Fatalf("flatten group blocks = %+v", items)
	}
	// valueOrEmpty nil/desc.
	if valueOrEmpty(nil, func(d *sarama.GroupDescription) string { return d.Protocol }) != "" {
		t.Fatal("nil desc not empty")
	}
	if valueOrEmpty(&sarama.GroupDescription{Protocol: "range"}, func(d *sarama.GroupDescription) string { return d.Protocol }) != "range" {
		t.Fatal("desc protocol mismatch")
	}

	// Topic detail DescribeConfigs error.
	db := fakeCluster(t, map[string]sarama.MockResponse{
		"OffsetRequest": sarama.NewMockOffsetResponse(t).
			SetOffset(testTopic, 0, sarama.OffsetNewest, 10).
			SetOffset(testTopic, 0, sarama.OffsetOldest, 4).
			SetOffset(testTopic, 1, sarama.OffsetNewest, 3).
			SetOffset(testTopic, 1, sarama.OffsetOldest, 0),
		"DescribeConfigsRequest": sarama.NewMockDescribeConfigsResponseWithErrorCode(t),
	})
	// Missing topic returns 404 from metadata.
	code, out := call(t, kafkaTopicDetailHandler, fmt.Sprintf(`{"config":{"brokers":[%q],"topic":"orders"},"topic":"missing-topic"}`, db.Addr()))
	if code != http.StatusNotFound {
		t.Fatalf("missing topic = %d %v", code, out)
	}
	code, out = call(t, kafkaTopicDetailHandler, fmt.Sprintf(`{"config":%s,"topic":%q}`, configJSON(db), testTopic))
	if code != http.StatusBadGateway || !strings.Contains(fmt.Sprint(out["error"]), "describe topic configs failed") {
		t.Fatalf("describe configs error = %d %v", code, out)
	}
	// Cluster overview with unreachable handled above; exercise healthy with DescribeLogDirs failure tolerated.
	code, out = call(t, kafkaClusterOverviewHandler, fmt.Sprintf(`{"config":%s}`, configJSON(db)))
	if code != http.StatusOK || out["ok"] != true {
		t.Fatalf("cluster overview = %d %v", code, out)
	}
	// Consumer groups with topic filter and empty group list.
	cgb := fakeCluster(t, map[string]sarama.MockResponse{
		"ListGroupsRequest": sarama.NewMockListGroupsResponse(t),
	})
	code, out = call(t, kafkaConsumerGroupsHandler, fmt.Sprintf(`{"config":%s}`, configJSON(cgb)))
	if code != http.StatusOK || len(out["groups"].([]any)) != 0 {
		t.Fatalf("empty consumer groups = %d %v", code, out)
	}
}

// helper types to satisfy sarama.Client for brokerIDs without a real connection.
type covClient struct {
	sarama.Client
	brokers []*sarama.Broker
}

func (c *covClient) Brokers() []*sarama.Broker { return c.brokers }

func TestKafkaCovExtraObserveBranches(t *testing.T) {
	if _, err := MarkTopics([]string{"127.0.0.1:1"}, []string{testTopic}); err == nil {
		t.Fatal("MarkTopics unreachable succeeded")
	}
	if _, _, err := MessagesSince(context.Background(), []string{"127.0.0.1:1"}, TopicMarks{testTopic: {0: 1}}, 1); err == nil {
		t.Fatal("MessagesSince unreachable succeeded")
	}
	// wanted <= 0 and limit 0 branches with mock broker.
	broker := sarama.NewMockBroker(t, 1)
	t.Cleanup(broker.Close)
	keys := make([]sarama.ApiVersionsResponseKey, 0, 71)
	for key := range int16(71) {
		keys = append(keys, sarama.ApiVersionsResponseKey{ApiKey: key, MaxVersion: 20})
	}
	metadata := sarama.NewMockMetadataResponse(t).SetBroker(broker.Addr(), broker.BrokerID()).SetLeader(testTopic, 0, broker.BrokerID())
	broker.SetHandlerByMap(map[string]sarama.MockResponse{
		"ApiVersionsRequest": sarama.NewMockApiVersionsResponse(t).SetApiKeys(keys),
		"MetadataRequest":    metadata,
		"OffsetRequest": sarama.NewMockOffsetResponse(t).
			SetOffset(testTopic, 0, sarama.OffsetNewest, 5).
			SetOffset(testTopic, 0, sarama.OffsetOldest, 0),
	})
	msgs, dropped, err := MessagesSince(context.Background(), []string{broker.Addr()}, TopicMarks{testTopic: {0: 5}}, 10)
	if err != nil || len(msgs) != 0 || dropped != 0 {
		t.Fatalf("no new messages = %v %d %v", msgs, dropped, err)
	}
	// limit 0 drops every new message without consuming.
	broker.SetHandlerByMap(map[string]sarama.MockResponse{
		"ApiVersionsRequest": sarama.NewMockApiVersionsResponse(t).SetApiKeys(keys),
		"MetadataRequest":    metadata,
		"OffsetRequest": sarama.NewMockOffsetResponse(t).
			SetOffset(testTopic, 0, sarama.OffsetNewest, 7).
			SetOffset(testTopic, 0, sarama.OffsetOldest, 0),
	})
	msgs, dropped, err = MessagesSince(context.Background(), []string{broker.Addr()}, TopicMarks{testTopic: {0: 5}}, 0)
	if err != nil || len(msgs) != 0 || dropped != 2 {
		t.Fatalf("limit zero = %v %d %v", msgs, dropped, err)
	}
	// GetOffset error for a partition without offset config: mock calls t.Errorf; avoid.
	_ = filepath.Separator
}
