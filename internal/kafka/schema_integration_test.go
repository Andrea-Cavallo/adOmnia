package kafka

import (
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/kafkaschema"
	"github.com/IBM/sarama"
	"github.com/twmb/franz-go/pkg/sr"
	"github.com/twmb/franz-go/pkg/sr/srfake"
)

func registerTestSchema(t *testing.T, fake *srfake.Registry, subject, schema string) int {
	t.Helper()
	id, _, err := fake.RegisterSchema(subject, sr.Schema{Schema: schema, Type: sr.TypeAvro})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func confluentTestFrame(t *testing.T, id int, payload ...byte) []byte {
	t.Helper()
	framed, err := new(sr.ConfluentHeader).AppendEncode(nil, id, nil)
	if err != nil {
		t.Fatal(err)
	}
	return append(framed, payload...)
}

func TestSchemaRegistrySubjectAndDescribeRoutes(t *testing.T) {
	fake := srfake.New()
	t.Cleanup(fake.Close)
	id := registerTestSchema(t, fake, "orders-value", `{"type":"record","name":"Order","fields":[{"name":"id","type":"long"}]}`)
	registerTestSchema(t, fake, "orders-key", `"string"`)

	body := fmt.Sprintf(`{"config":{"schemaRegistry":{"url":%q}}}`, fake.URL())
	code, out := call(t, kafkaSchemaSubjectsHandler, body)
	if code != http.StatusOK || out["ok"] != true {
		t.Fatalf("subjects: %d %v", code, out)
	}
	subjects := out["subjects"].([]any)
	if len(subjects) != 2 || subjects[0] != "orders-key" || subjects[1] != "orders-value" {
		t.Fatalf("subjects = %v", subjects)
	}

	describe := fmt.Sprintf(`{"config":{"schemaRegistry":{"url":%q}},"subject":"orders-value"}`, fake.URL())
	code, out = call(t, kafkaSchemaDescribeHandler, describe)
	if code != http.StatusOK {
		t.Fatalf("describe: %d %v", code, out)
	}
	details := out["details"].(map[string]any)
	if details["id"] != float64(id) || details["type"] != "AVRO" || details["version"] != float64(1) {
		t.Fatalf("details = %v", details)
	}
	code, out = call(t, kafkaSchemaDescribeHandler, body)
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out["error"]), "subject or topic") {
		t.Fatalf("missing subject: %d %v", code, out)
	}

	mux := http.NewServeMux()
	RegisterHandlers(mux)
	for _, path := range []string{"/kafka/schema-subjects", "/kafka/schema-describe"} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: status %d, want 405", path, w.Code)
		}
	}
}

func TestSchemaRegistryCredentialsAreRedacted(t *testing.T) {
	const password = "registry-secret"
	cfg := &SchemaRegistryConfig{URL: "http://user:urlandsecret@example.test", User: "key", Password: password}
	basic := base64.StdEncoding.EncodeToString([]byte("key:" + password))
	err := errors.New("failed key " + password + " " + basic + " urlandsecret")
	text := redactRegistryError(err, cfg)
	for _, secret := range []string{password, basic, "urlandsecret", "key"} {
		if strings.Contains(text, secret) {
			t.Fatalf("redacted error contains %q: %s", secret, text)
		}
	}

	fake := srfake.New(srfake.WithAuth("Basic " + base64.StdEncoding.EncodeToString([]byte("key:correct"))))
	t.Cleanup(fake.Close)
	body := fmt.Sprintf(`{"config":{"schemaRegistry":{"url":%q,"auth":"basic","user":"key","password":%q}}}`, fake.URL(), password)
	code, out := call(t, kafkaSchemaSubjectsHandler, body)
	if code != http.StatusBadGateway || strings.Contains(fmt.Sprint(out), password) {
		t.Fatalf("auth error leaked or had wrong status: %d %v", code, out)
	}
}

func TestProducerMessageUsesConfluentWireAndDecodes(t *testing.T) {
	fake := srfake.New()
	t.Cleanup(fake.Close)
	valueID := registerTestSchema(t, fake, "orders-value", `{"type":"record","name":"Order","fields":[{"name":"id","type":"long"}]}`)
	keyID := registerTestSchema(t, fake, "orders-key", `"string"`)
	cfg := KafkaBrokerConfig{Topic: testTopic, SchemaRegistry: &SchemaRegistryConfig{URL: fake.URL()}}
	req := KafkaProduceRequest{
		Config: cfg, Key: "order-1", Value: `{"id":7}`, KeyFormat: "avro", Format: "avro",
		HeadersBinary: []KafkaBinaryHeader{{Key: []byte{0xff, 0}, Value: []byte{0, 0xff}}},
	}
	msg, err := newKafkaProducerMessage(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := msg.Key.(sarama.ByteEncoder); !ok {
		t.Fatalf("key encoder = %T, want sarama.ByteEncoder", msg.Key)
	}
	if _, ok := msg.Value.(sarama.ByteEncoder); !ok {
		t.Fatalf("value encoder = %T, want sarama.ByteEncoder", msg.Value)
	}
	key, err := msg.Key.Encode()
	if err != nil {
		t.Fatal(err)
	}
	value, err := msg.Value.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := kafkaschema.ConfluentSchemaID(key); !ok || id != keyID {
		t.Fatalf("key frame ID = %d, %v; want %d", id, ok, keyID)
	}
	if id, ok := kafkaschema.ConfluentSchemaID(value); !ok || id != valueID {
		t.Fatalf("value frame ID = %d, %v; want %d", id, ok, valueID)
	}

	decoder, cleanup, err := newSchemaDecoder(cfg, testTopic, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	record := decoder.decode(t.Context(), &sarama.ConsumerMessage{Topic: testTopic, Key: key, Value: value})
	if record.Key != `"order-1"` || record.Value != `{"id":7}` {
		t.Fatalf("decoded record = %+v", record)
	}
	if record.KeySchema == nil || record.KeySchema.ID != keyID || record.ValueSchema == nil || record.ValueSchema.ID != valueID {
		t.Fatalf("schema metadata = %+v", record)
	}
	if record.KeyBase64 != base64.StdEncoding.EncodeToString(key) || record.ValueBase64 != base64.StdEncoding.EncodeToString(value) {
		t.Fatal("raw base64 does not retain the Confluent frames")
	}
}

func TestProducerMessagePreservesRawBase64AndBinaryHeaders(t *testing.T) {
	req := KafkaProduceRequest{
		Config: KafkaBrokerConfig{Topic: testTopic}, KeyBase64: "AP8=", ValueBase64: "AAH/",
		Headers:       map[string]string{"legacy": "text"},
		HeadersBinary: []KafkaBinaryHeader{{Key: []byte{0xff}, Value: []byte{0, 0xff}}, {Key: []byte{0xff}, Value: []byte{2}}},
	}
	msg, err := newKafkaProducerMessage(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	key, err := msg.Key.Encode()
	if err != nil {
		t.Fatal(err)
	}
	value, err := msg.Value.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if string(key) != string([]byte{0, 0xff}) || string(value) != string([]byte{0, 1, 0xff}) {
		t.Fatalf("raw bytes = %x %x", key, value)
	}
	if len(msg.Headers) != 3 || string(msg.Headers[1].Key) != string([]byte{0xff}) || string(msg.Headers[2].Value) != string([]byte{2}) {
		t.Fatalf("headers = %+v", msg.Headers)
	}
}

func TestProducerMessageRejectsInvalidFormatCombinations(t *testing.T) {
	for _, req := range []KafkaProduceRequest{
		{Config: KafkaBrokerConfig{Topic: testTopic}, Format: "unknown", ValueBase64: "AA=="},
		{Config: KafkaBrokerConfig{Topic: testTopic}, Format: "tombstone", ValueBase64: "AA=="},
	} {
		if _, err := newKafkaProducerMessage(t.Context(), req); err == nil {
			t.Fatalf("format %q with raw base64 was accepted", req.Format)
		}
	}
}

func TestKafkaMessageKeepsLegacyJSONAndLosslessBinary(t *testing.T) {
	msg := &sarama.ConsumerMessage{
		Key: []byte("key"), Value: []byte{0xff, 0}, Timestamp: time.Unix(100, 0),
		Headers: []*sarama.RecordHeader{
			{Key: []byte("h"), Value: []byte("text")},
			{Key: []byte{0xff}, Value: []byte{0, 0xff}},
			{Key: []byte{0xff}, Value: []byte{2}},
		},
	}
	record := kafkaMessageFromSarama(msg)
	if record.Key != "key" || record.Value != "/wA=" || record.Encoding != "base64" {
		t.Fatalf("legacy display fields = %+v", record)
	}
	if got, _ := base64.StdEncoding.DecodeString(record.ValueBase64); string(got) != string(msg.Value) {
		t.Fatalf("value base64 = %x, want %x", got, msg.Value)
	}
	if len(record.HeadersBinary) != 3 || string(record.HeadersBinary[1].Key) != string([]byte{0xff}) || string(record.HeadersBinary[2].Value) != string([]byte{2}) {
		t.Fatalf("binary headers = %+v", record.HeadersBinary)
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]any
	if err := json.Unmarshal(encoded, &object); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"key", "value", "headers", "keyBase64", "valueBase64", "headersBinary"} {
		if _, ok := object[field]; !ok {
			t.Errorf("JSON field %q missing from %s", field, encoded)
		}
	}
}

func TestRegistryDecodeFailureKeepsRawRecord(t *testing.T) {
	fake := srfake.New()
	t.Cleanup(fake.Close)
	cfg := KafkaBrokerConfig{Topic: testTopic, SchemaRegistry: &SchemaRegistryConfig{URL: fake.URL()}}
	decoder, cleanup, err := newSchemaDecoder(cfg, testTopic, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	framed := confluentTestFrame(t, 999, 1)
	record := decoder.decode(t.Context(), &sarama.ConsumerMessage{Topic: testTopic, Value: framed})
	if record.Validation != "Not decoded" || record.Encoding != "base64" || !strings.Contains(record.SchemaIssue, "999") {
		t.Fatalf("broken record = %+v", record)
	}
	if got, _ := base64.StdEncoding.DecodeString(record.ValueBase64); string(got) != string(framed) {
		t.Fatalf("raw broken value = %x, want %x", got, framed)
	}
}

func TestBrowseDecodesRegistryMessages(t *testing.T) {
	fakeRegistry := srfake.New()
	t.Cleanup(fakeRegistry.Close)
	id := registerTestSchema(t, fakeRegistry, "orders-value", `{"type":"record","name":"Order","fields":[{"name":"id","type":"long"}]}`)
	framed := confluentTestFrame(t, id, 34)
	broker := fakeCluster(t, map[string]sarama.MockResponse{
		"OffsetRequest": sarama.NewMockOffsetResponse(t).
			SetOffset(testTopic, 0, sarama.OffsetOldest, 0).
			SetOffset(testTopic, 0, sarama.OffsetNewest, 1),
		"FetchRequest": sarama.NewMockFetchResponse(t, 1).
			SetMessage(testTopic, 0, 0, sarama.ByteEncoder(framed)).
			SetHighWaterMark(testTopic, 0, 1),
	})
	cfg := fmt.Sprintf(`{"brokers":[%q],"topic":%q,"schemaRegistry":{"url":%q}}`, broker.Addr(), testTopic, fakeRegistry.URL())
	body := fmt.Sprintf(`{"config":%s,"topic":%q,"partition":0,"maxWait":1}`, cfg, testTopic)
	code, out := call(t, kafkaBrowseMessagesHandler, body)
	if code != http.StatusOK {
		t.Fatalf("browse: %d %v", code, out)
	}
	messages := out["messages"].([]any)
	if len(messages) != 1 {
		t.Fatalf("messages = %v", messages)
	}
	record := messages[0].(map[string]any)
	if record["value"] != `{"id":17}` || record["valueBase64"] != base64.StdEncoding.EncodeToString(framed) {
		t.Fatalf("record = %v", record)
	}
}

func TestProduceRejectsInvalidRegistryPayloadBeforeBroker(t *testing.T) {
	fake := srfake.New()
	t.Cleanup(fake.Close)
	registerTestSchema(t, fake, "orders-value", `{"type":"record","name":"Order","fields":[{"name":"id","type":"long"}]}`)
	cfg := fmt.Sprintf(`{"brokers":["127.0.0.1:1"],"topic":%q,"schemaRegistry":{"url":%q}}`, testTopic, fake.URL())
	body := fmt.Sprintf(`{"config":%s,"format":"avro","value":"{\"id\":\"not-a-number\"}"}`, cfg)
	code, out := call(t, kafkaProduceHandler, body)
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out["error"]), "was not sent") || strings.Contains(fmt.Sprint(out["error"]), "connect failed") {
		t.Fatalf("invalid produce: %d %v", code, out)
	}
}

func TestConsumerGroupHandlerDecodesRegistryMessage(t *testing.T) {
	fake := srfake.New()
	t.Cleanup(fake.Close)
	id := registerTestSchema(t, fake, "orders-value", `{"type":"record","name":"Order","fields":[{"name":"id","type":"long"}]}`)
	cfg := KafkaBrokerConfig{Topic: testTopic, SchemaRegistry: &SchemaRegistryConfig{URL: fake.URL()}}
	decoder, cleanup, err := newSchemaDecoder(cfg, testTopic, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	handler := &consumerGroupHandler{maxMsgs: 1, messages: make([]KafkaMessage, 0, 1), done: make(chan struct{}), ctx: t.Context(), decoder: decoder}
	claim := &covClaim{messages: make(chan *sarama.ConsumerMessage, 1)}
	claim.messages <- &sarama.ConsumerMessage{Topic: testTopic, Value: confluentTestFrame(t, id, 34)}
	close(claim.messages)
	session := &covSession{}
	if err := handler.ConsumeClaim(session, claim); err != nil {
		t.Fatal(err)
	}
	messages := handler.getMessages()
	if len(messages) != 1 || messages[0].Value != `{"id":17}` || session.marked != 1 {
		t.Fatalf("messages = %+v, marked = %d", messages, session.marked)
	}
}
