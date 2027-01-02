package kafka

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/kafkaschema"
	"github.com/IBM/sarama"
	"github.com/twmb/franz-go/pkg/sr"
	"github.com/twmb/franz-go/pkg/sr/srfake"
)

// nilContext is the nil context the guards under test must reject; a literal nil trips SA1012.
var nilContext context.Context

func TestCovKafkaMessagePreservesNilAndBinaryHeaders(t *testing.T) {
	key := []byte{0xff, 0}
	value := []byte{0, 0xff}
	headerKey := []byte{0xfe, 1}
	headerValue := []byte{0xff, 2}
	msg := &sarama.ConsumerMessage{
		Key: key, Value: value,
		Headers: []*sarama.RecordHeader{
			nil,
			{},
			{Key: headerKey, Value: headerValue},
		},
	}
	wantKeyBase64 := base64.StdEncoding.EncodeToString(key)
	wantValueBase64 := base64.StdEncoding.EncodeToString(value)
	wantHeaderText := base64.StdEncoding.EncodeToString(headerValue)

	record := newKafkaMessage(msg)
	if len(record.HeadersBinary) != 2 {
		t.Fatalf("binary headers = %+v, want two non-nil headers", record.HeadersBinary)
	}
	if record.HeadersBinary[0].Key != nil || record.HeadersBinary[0].Value != nil {
		t.Fatalf("nil header bytes changed: %+v", record.HeadersBinary[0])
	}
	if !bytes.Equal(record.HeadersBinary[1].Key, headerKey) || !bytes.Equal(record.HeadersBinary[1].Value, headerValue) {
		t.Fatalf("binary header = %+v", record.HeadersBinary[1])
	}
	if got := record.Headers["\uFFFD\x01"]; got != wantHeaderText {
		t.Fatalf("display header = %q, want %q", got, wantHeaderText)
	}
	wantSize := len(key) + len(value) + len(headerKey) + len(headerValue)
	if record.Size != wantSize {
		t.Fatalf("size = %d, want %d", record.Size, wantSize)
	}

	key[0], value[0], headerKey[0], headerValue[0] = 'A', 'B', 'C', 'D'
	if record.KeyBase64 != wantKeyBase64 || record.ValueBase64 != wantValueBase64 {
		t.Fatal("record base64 changed after the source buffers were mutated")
	}
	if bytes.Equal(record.HeadersBinary[1].Key, headerKey) || bytes.Equal(record.HeadersBinary[1].Value, headerValue) {
		t.Fatal("binary headers alias the source buffers")
	}
}

func TestCovKafkaMessageSchemaHintThreshold(t *testing.T) {
	plausible := confluentTestFrame(t, 42)
	record := newKafkaMessage(&sarama.ConsumerMessage{Value: plausible})
	if !strings.Contains(record.SchemaIssue, "schema ID 42") {
		t.Fatalf("schema hint = %q", record.SchemaIssue)
	}
	if record.ValueBase64 != base64.StdEncoding.EncodeToString(plausible) {
		t.Fatal("schema hint discarded the original frame")
	}

	implausible := confluentTestFrame(t, kafkaPlausibleMaxID+1)
	record = newKafkaMessage(&sarama.ConsumerMessage{Value: implausible})
	if record.SchemaIssue != "" {
		t.Fatalf("implausible schema ID produced a hint: %q", record.SchemaIssue)
	}
}

func TestCovKafkaSchemaHeaderAndSubjectSelection(t *testing.T) {
	headers := []*sarama.RecordHeader{
		nil,
		{Key: []byte("other"), Value: []byte{9}},
		{Key: []byte(kafkaschema.ValueHeader), Value: []byte{1}},
		{Key: []byte(kafkaschema.ValueHeader), Value: []byte{2}},
	}
	if got := kafkaSchemaHeader(headers, kafkaschema.ValueHeader); !bytes.Equal(got, []byte{1}) {
		t.Fatalf("schema header = %v, want the first match", got)
	}
	if got := kafkaSchemaHeader(headers, kafkaschema.KeyHeader); got != nil {
		t.Fatalf("missing schema header = %v", got)
	}

	decoder := &schemaDecoder{topic: "fallback", valueSubject: "value-override", keySubject: "key-override"}
	msg := &sarama.ConsumerMessage{Topic: "actual"}
	if got := decoder.subject(msg, false); got != "value-override" {
		t.Fatalf("value override = %q", got)
	}
	if got := decoder.subject(msg, true); got != "key-override" {
		t.Fatalf("key override = %q", got)
	}

	decoder.valueSubject, decoder.keySubject = "", ""
	for _, test := range []struct {
		name string
		msg  *sarama.ConsumerMessage
		key  bool
		want string
	}{
		{name: "message topic value", msg: msg, want: "actual-value"},
		{name: "message topic key", msg: msg, key: true, want: "actual-key"},
		{name: "nil message fallback", want: "fallback-value"},
		{name: "empty message topic fallback", msg: &sarama.ConsumerMessage{}, key: true, want: "fallback-key"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := decoder.subject(test.msg, test.key); got != test.want {
				t.Fatalf("subject = %q, want %q", got, test.want)
			}
		})
	}
}

func TestCovKafkaDecoderLeavesUnframedRecordsAlone(t *testing.T) {
	fake := srfake.New()
	t.Cleanup(fake.Close)
	decoder, cleanup, err := newSchemaDecoder(KafkaBrokerConfig{
		Topic: testTopic, SchemaRegistry: &SchemaRegistryConfig{URL: fake.URL()},
	}, testTopic, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	msg := &sarama.ConsumerMessage{Topic: testTopic, Key: []byte("plain-key"), Value: []byte(`{"id":1}`)}
	assertPlain := func(record KafkaMessage) {
		t.Helper()
		if record.Key != "plain-key" || record.Value != `{"id":1}` || record.Validation != "" || record.SchemaIssue != "" {
			t.Fatalf("plain record changed: %+v", record)
		}
		if record.KeySchema != nil || record.ValueSchema != nil {
			t.Fatalf("plain record gained schema metadata: %+v", record)
		}
	}

	assertPlain(decoder.decode(t.Context(), msg))
	assertPlain(decoder.decode(nilContext, msg))
	var nilDecoder *schemaDecoder
	assertPlain(nilDecoder.decode(t.Context(), msg))
}

func TestCovKafkaDecoderKeyFailureKeepsRawBytes(t *testing.T) {
	fake := srfake.New()
	t.Cleanup(fake.Close)
	decoder, cleanup, err := newSchemaDecoder(KafkaBrokerConfig{
		Topic: testTopic, SchemaRegistry: &SchemaRegistryConfig{URL: fake.URL()},
	}, testTopic, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	framedKey := confluentTestFrame(t, 987654, 1)
	record := decoder.decode(t.Context(), &sarama.ConsumerMessage{
		Topic: testTopic, Key: framedKey, Value: []byte("plain-value"),
	})
	wantKey := base64.StdEncoding.EncodeToString(framedKey)
	if record.Key != wantKey || record.KeyBase64 != wantKey || record.KeyEncoding != "base64" {
		t.Fatalf("raw key was not preserved: %+v", record)
	}
	if !strings.Contains(record.KeyIssue, "987654") {
		t.Fatalf("key issue = %q", record.KeyIssue)
	}
	if record.Value != "plain-value" || record.Validation != "" {
		t.Fatalf("key failure affected the value: %+v", record)
	}
}

func TestCovKafkaDecoderReportsJSONSchemaMismatch(t *testing.T) {
	fake := srfake.New()
	t.Cleanup(fake.Close)
	id, _, err := fake.RegisterSchema("orders-value", sr.Schema{
		Schema: `{"type":"object","required":["id"],"properties":{"id":{"type":"integer"}}}`,
		Type:   sr.TypeJSON,
	})
	if err != nil {
		t.Fatal(err)
	}
	decoder, cleanup, err := newSchemaDecoder(KafkaBrokerConfig{
		Topic: testTopic, SchemaRegistry: &SchemaRegistryConfig{URL: fake.URL()},
	}, testTopic, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()

	badFrame := confluentTestFrame(t, id, []byte(`{ "other": true }`)...)
	record := decoder.decode(t.Context(), &sarama.ConsumerMessage{Topic: testTopic, Value: badFrame})
	if record.Validation != "Invalid" || record.Value != `{"other":true}` || record.Encoding != "" {
		t.Fatalf("mismatched record = %+v", record)
	}
	if !strings.Contains(record.SchemaIssue, "missing property 'id'") {
		t.Fatalf("schema issue = %q", record.SchemaIssue)
	}
	if record.ValueSchema == nil || record.ValueSchema.Type != "JSON" || record.ValueSchema.ID != id {
		t.Fatalf("schema metadata = %+v", record.ValueSchema)
	}
	if record.ValueBase64 != base64.StdEncoding.EncodeToString(badFrame) {
		t.Fatal("mismatched record lost its original wire bytes")
	}

	goodFrame := confluentTestFrame(t, id, []byte(`{"id":7}`)...)
	record = decoder.decode(t.Context(), &sarama.ConsumerMessage{Topic: testTopic, Value: goodFrame})
	if record.Validation != "Valid" || record.Value != `{"id":7}` || record.SchemaIssue != "" {
		t.Fatalf("valid record = %+v", record)
	}
}
