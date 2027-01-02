package kafka

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/netroute"
	"github.com/IBM/sarama"
)

func TestCovKafkaSaramaConfigUsesActiveRoute(t *testing.T) {
	netroute.UseLocal()
	t.Cleanup(netroute.UseLocal)
	routeErr := errors.New("cov route dial")
	netroute.Use("cov-kafka-route", func(context.Context, string, string) (net.Conn, error) {
		return nil, routeErr
	})

	cfg := newSaramaConfig(KafkaBrokerConfig{})
	if !cfg.Net.Proxy.Enable || cfg.Net.Proxy.Dialer == nil {
		t.Fatalf("active route was not configured: %+v", cfg.Net.Proxy)
	}
	if _, err := cfg.Net.Proxy.Dialer.Dial("tcp", "broker.test:9092"); !errors.Is(err, routeErr) {
		t.Fatalf("dial error = %v, want the route error", err)
	}
}

func TestCovKafkaSCRAMHashesAndValidation(t *testing.T) {
	if got := SHA256(); got.Size() != 32 {
		t.Fatalf("SHA-256 size = %d", got.Size())
	}
	if got := SHA512(); got.Size() != 64 {
		t.Fatalf("SHA-512 size = %d", got.Size())
	}

	client := &XDGSCRAMClient{HashGeneratorFcn: SHA256}
	err := client.Begin("user", "secret\x07value", "")
	if err == nil {
		t.Fatal("SCRAM accepted a password rejected by SASLprep")
	}
	if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "value") {
		t.Fatalf("SCRAM validation leaked the password: %v", err)
	}
}

func TestCovKafkaCreateTopicDefaultsAndValidateOnly(t *testing.T) {
	broker := fakeCluster(t, map[string]sarama.MockResponse{
		"CreateTopicsRequest": sarama.NewMockCreateTopicsResponse(t),
	})
	body := fmt.Sprintf(`{"config":%s,"topic":"payments","validateOnly":true,"configs":{"retention.ms":"1000"}}`, configJSON(broker))
	if code, out := call(t, kafkaCreateTopicHandler, body); code != http.StatusOK || out["ok"] != true {
		t.Fatalf("create = %d, %v", code, out)
	}

	var request *sarama.CreateTopicsRequest
	for _, exchange := range broker.History() {
		if req, ok := exchange.Request.(*sarama.CreateTopicsRequest); ok {
			request = req
		}
	}
	if request == nil {
		t.Fatal("no CreateTopicsRequest reached the fake broker")
	}
	detail := request.TopicDetails["payments"]
	if !request.ValidateOnly || detail == nil || detail.NumPartitions != 1 || detail.ReplicationFactor != 1 {
		t.Fatalf("create request = %+v, detail = %+v", request, detail)
	}
	if value := detail.ConfigEntries["retention.ms"]; value == nil || *value != "1000" {
		t.Fatalf("retention.ms = %v", value)
	}
}

func TestCovKafkaCreateTopicReportsBrokerRejection(t *testing.T) {
	broker := fakeCluster(t, map[string]sarama.MockResponse{
		"CreateTopicsRequest": sarama.NewMockCreateTopicsResponse(t),
	})
	body := fmt.Sprintf(`{"config":%s,"topic":"_payments"}`, configJSON(broker))
	if code, out := call(t, kafkaCreateTopicHandler, body); code != http.StatusBadGateway || !strings.Contains(fmt.Sprint(out["error"]), "create topic failed") {
		t.Fatalf("create rejection = %d, %v", code, out)
	}
}

func TestCovKafkaUpdateTopicProtocolRequests(t *testing.T) {
	broker := fakeCluster(t, map[string]sarama.MockResponse{
		"CreatePartitionsRequest":        sarama.NewMockCreatePartitionsResponse(t),
		"IncrementalAlterConfigsRequest": sarama.NewMockIncrementalAlterConfigsResponse(t),
	})
	body := fmt.Sprintf(`{"config":%s,"topic":%q,"partitions":4,"validateOnly":true,"configs":{"retention.ms":"5000"},"deleteConfigs":["cleanup.policy"]}`, configJSON(broker), testTopic)
	if code, out := call(t, kafkaUpdateTopicHandler, body); code != http.StatusOK || out["ok"] != true {
		t.Fatalf("update = %d, %v", code, out)
	}

	var partitions *sarama.CreatePartitionsRequest
	var alter *sarama.IncrementalAlterConfigsRequest
	for _, exchange := range broker.History() {
		switch req := exchange.Request.(type) {
		case *sarama.CreatePartitionsRequest:
			partitions = req
		case *sarama.IncrementalAlterConfigsRequest:
			alter = req
		}
	}
	if partitions == nil || !partitions.ValidateOnly || partitions.TopicPartitions[testTopic].Count != 4 {
		t.Fatalf("partition request = %+v", partitions)
	}
	if alter == nil || !alter.ValidateOnly || len(alter.Resources) != 1 {
		t.Fatalf("alter request = %+v", alter)
	}
	resource := alter.Resources[0]
	if resource.Type != sarama.TopicResource || resource.Name != testTopic {
		t.Fatalf("alter resource = %+v", resource)
	}
	set := resource.ConfigEntries["retention.ms"]
	if set.Operation != sarama.IncrementalAlterConfigsOperationSet || set.Value == nil || *set.Value != "5000" {
		t.Fatalf("set entry = %+v", set)
	}
	deleteEntry := resource.ConfigEntries["cleanup.policy"]
	if deleteEntry.Operation != sarama.IncrementalAlterConfigsOperationDelete || deleteEntry.Value != nil {
		t.Fatalf("delete entry = %+v", deleteEntry)
	}
}

func TestCovKafkaUpdateTopicWithoutChangesSendsNoAdminRequest(t *testing.T) {
	broker := fakeCluster(t, nil)
	body := fmt.Sprintf(`{"config":%s,"topic":%q}`, configJSON(broker), testTopic)
	if code, out := call(t, kafkaUpdateTopicHandler, body); code != http.StatusOK || out["ok"] != true {
		t.Fatalf("no-op update = %d, %v", code, out)
	}
	for _, exchange := range broker.History() {
		switch exchange.Request.(type) {
		case *sarama.CreatePartitionsRequest, *sarama.IncrementalAlterConfigsRequest:
			t.Fatalf("no-op update sent %T", exchange.Request)
		}
	}
}

func TestCovKafkaUpdateTopicReportsPartitionRejection(t *testing.T) {
	broker := fakeCluster(t, map[string]sarama.MockResponse{
		"CreatePartitionsRequest": sarama.NewMockCreatePartitionsResponse(t),
	})
	body := fmt.Sprintf(`{"config":%s,"topic":"_orders","partitions":2}`, configJSON(broker))
	if code, out := call(t, kafkaUpdateTopicHandler, body); code != http.StatusBadGateway || !strings.Contains(fmt.Sprint(out["error"]), "create partitions failed") {
		t.Fatalf("partition rejection = %d, %v", code, out)
	}
}

func TestCovKafkaUpdateTopicReportsConfigRejection(t *testing.T) {
	broker := fakeCluster(t, map[string]sarama.MockResponse{
		"IncrementalAlterConfigsRequest": sarama.NewMockIncrementalAlterConfigsResponseWithErrorCode(t),
	})
	body := fmt.Sprintf(`{"config":%s,"topic":%q,"configs":{"retention.ms":"bad"}}`, configJSON(broker), testTopic)
	if code, out := call(t, kafkaUpdateTopicHandler, body); code != http.StatusBadGateway || !strings.Contains(fmt.Sprint(out["error"]), "update topic configs failed") {
		t.Fatalf("config rejection = %d, %v", code, out)
	}
}

func TestCovKafkaResetOffsetToLatest(t *testing.T) {
	broker := fakeCluster(t, map[string]sarama.MockResponse{
		"OffsetRequest": sarama.NewMockOffsetResponse(t).
			SetOffset(testTopic, 0, sarama.OffsetNewest, 12),
		"OffsetCommitRequest": sarama.NewMockOffsetCommitResponse(t),
	})
	body := fmt.Sprintf(`{"config":%s,"group":"billing","topic":%q,"partition":0,"mode":"latest"}`, configJSON(broker), testTopic)
	if code, out := call(t, kafkaResetOffsetHandler, body); code != http.StatusOK || out["offset"] != float64(12) {
		t.Fatalf("latest reset = %d, %v", code, out)
	}
}

func TestCovKafkaResetOffsetToCustomValue(t *testing.T) {
	broker := fakeCluster(t, map[string]sarama.MockResponse{
		"OffsetCommitRequest": sarama.NewMockOffsetCommitResponse(t),
	})
	body := fmt.Sprintf(`{"config":%s,"group":"billing","topic":%q,"partition":0,"mode":"custom","offset":42}`, configJSON(broker), testTopic)
	if code, out := call(t, kafkaResetOffsetHandler, body); code != http.StatusOK || out["offset"] != float64(42) {
		t.Fatalf("custom reset = %d, %v", code, out)
	}
}

func covKafkaMemberAssignment() []byte {
	assignment := binary.BigEndian.AppendUint16(nil, 0)
	assignment = binary.BigEndian.AppendUint32(assignment, 1)
	assignment = binary.BigEndian.AppendUint16(assignment, uint16(len(testTopic)))
	assignment = append(assignment, testTopic...)
	assignment = binary.BigEndian.AppendUint32(assignment, 2)
	assignment = binary.BigEndian.AppendUint32(assignment, 0)
	assignment = binary.BigEndian.AppendUint32(assignment, 1)
	return binary.BigEndian.AppendUint32(assignment, 0)
}

func TestCovKafkaConsumerGroupDecodesMemberAssignment(t *testing.T) {
	broker := fakeCluster(t, map[string]sarama.MockResponse{
		"ListGroupsRequest": sarama.NewMockListGroupsResponse(t).AddGroup("billing", "consumer"),
		"DescribeGroupsRequest": sarama.NewMockDescribeGroupsResponse(t).AddGroupDescription("billing", &sarama.GroupDescription{
			GroupId: "billing", State: "Stable", ProtocolType: "consumer", Protocol: "range",
			Members: map[string]*sarama.GroupMemberDescription{
				"member-1": {
					MemberId: "member-1", ClientId: "client-1", ClientHost: "local",
					MemberAssignment: covKafkaMemberAssignment(),
				},
			},
		}),
		"OffsetFetchRequest": sarama.NewMockOffsetFetchResponse(t),
	})
	body := fmt.Sprintf(`{"config":%s,"group":"billing"}`, configJSON(broker))
	code, out := call(t, kafkaConsumerGroupsHandler, body)
	if code != http.StatusOK {
		t.Fatalf("consumer groups = %d, %v", code, out)
	}
	groups := out["groups"].([]any)
	if len(groups) != 1 {
		t.Fatalf("groups = %v", groups)
	}
	members := groups[0].(map[string]any)["members"].([]any)
	if len(members) != 1 {
		t.Fatalf("members = %v", members)
	}
	member := members[0].(map[string]any)
	if member["memberId"] != "member-1" || member["clientId"] != "client-1" || member["clientHost"] != "local" {
		t.Fatalf("member = %v", member)
	}
	assignments := member["assignments"].(map[string]any)
	partitions := assignments[testTopic].([]any)
	if len(partitions) != 2 || partitions[0] != float64(0) || partitions[1] != float64(1) {
		t.Fatalf("assignments = %v", assignments)
	}
}
