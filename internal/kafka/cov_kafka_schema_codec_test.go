package kafka

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/kafkaschema"
	"github.com/twmb/franz-go/pkg/sr/srfake"
)

func TestCovKafkaRegistryTypeMappings(t *testing.T) {
	for _, test := range []struct {
		format string
		want   string
		ok     bool
	}{
		{format: "avro", want: "AVRO", ok: true},
		{format: "protobuf", want: "PROTOBUF", ok: true},
		{format: "jsonschema", want: "JSON", ok: true},
		{format: "text", ok: false},
		{format: "", ok: false},
	} {
		t.Run(test.format, func(t *testing.T) {
			got, ok := kafkaRegistryType(test.format)
			if got != test.want || ok != test.ok {
				t.Fatalf("kafkaRegistryType(%q) = %q, %v; want %q, %v", test.format, got, ok, test.want, test.ok)
			}
		})
	}
}

func TestCovKafkaFieldBytesPlainWireFormats(t *testing.T) {
	tests := []struct {
		name    string
		field   kafkaField
		want    string
		wantNil bool
	}{
		{name: "default text", field: kafkaField{text: "hello", name: "value"}, want: "hello"},
		{name: "normalized text format", field: kafkaField{text: "hello", format: " TEXT ", name: "value"}, want: "hello"},
		{name: "JSON text", field: kafkaField{text: `{"id":1}`, format: " json ", name: "value"}, want: `{"id":1}`},
		{name: "base64 text", field: kafkaField{text: " AP8= ", format: "base64", name: "key"}, want: "\x00\xff"},
		{name: "raw base64 override", field: kafkaField{text: "ignored", base64: " AAH/ ", format: "text", name: "value"}, want: "\x00\x01\xff"},
		{name: "hex text", field: kafkaField{text: " 00ff10 ", format: "hex", name: "value"}, want: "\x00\xff\x10"},
		{name: "value tombstone", field: kafkaField{text: "ignored", format: " TOMBSTONE ", name: "value"}, wantNil: true},
	}
	var decoder *schemaDecoder
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := decoder.fieldBytes(t.Context(), test.field)
			if err != nil {
				t.Fatal(err)
			}
			if test.wantNil {
				if got != nil {
					t.Fatalf("bytes = %x, want nil", got)
				}
				return
			}
			if string(got) != test.want {
				t.Fatalf("bytes = %x, want %x", got, test.want)
			}
		})
	}
}

func TestCovKafkaFieldBytesRejectsInvalidWireFormats(t *testing.T) {
	tests := []struct {
		name  string
		field kafkaField
		want  string
	}{
		{name: "unknown format", field: kafkaField{format: "yaml", name: "value"}, want: `unknown Kafka value format "yaml"`},
		{name: "registry format with raw bytes", field: kafkaField{format: "avro", base64: "AA==", name: "value"}, want: "cannot combine base64 bytes with a registry format"},
		{name: "tombstone with raw bytes", field: kafkaField{format: "tombstone", base64: "AA==", name: "value"}, want: "tombstone cannot be combined"},
		{name: "invalid raw base64", field: kafkaField{base64: "%%%", name: "key"}, want: "invalid base64 key"},
		{name: "invalid base64 text", field: kafkaField{text: "%%%", format: "base64", name: "key"}, want: "invalid base64 key"},
		{name: "invalid hex", field: kafkaField{text: "xyz", format: "hex", name: "value"}, want: "invalid hex value"},
		{name: "key tombstone", field: kafkaField{format: "tombstone", name: "key"}, want: "only valid for the message value"},
		{name: "registry format without registry", field: kafkaField{format: "jsonschema", name: "key"}, want: "add a Schema Registry"},
	}
	var decoder *schemaDecoder
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := decoder.fieldBytes(t.Context(), test.field)
			if err == nil || !strings.Contains(err.Error(), test.want) || got != nil {
				t.Fatalf("bytes = %x, err = %v; want error containing %q", got, err, test.want)
			}
		})
	}
}

func TestCovKafkaFieldBytesRegistryContextValidation(t *testing.T) {
	fake := srfake.New()
	t.Cleanup(fake.Close)
	registerTestSchema(t, fake, "orders-value", `{"type":"record","name":"Order","fields":[{"name":"id","type":"long"}]}`)
	decoder, cleanup, err := newSchemaDecoder(KafkaBrokerConfig{
		Topic: testTopic, SchemaRegistry: &SchemaRegistryConfig{URL: fake.URL()},
	}, testTopic, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	field := kafkaField{
		text: `{"id":1}`, format: "avro", name: "value",
		selection: kafkaschema.Selection{Subject: "orders-value"},
	}

	if got, err := decoder.fieldBytes(nilContext, field); err == nil || !strings.Contains(err.Error(), "context is required") || got != nil {
		t.Fatalf("nil context = %x, %v", got, err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := decoder.fieldBytes(ctx, field); !errors.Is(err, context.Canceled) || got != nil {
		t.Fatalf("canceled context = %x, %v", got, err)
	}
}

func TestCovKafkaProducerMessageTombstoneAndExplicitEmptyKey(t *testing.T) {
	t.Run("tombstone omits the value and keeps the partition", func(t *testing.T) {
		partition := int32(3)
		msg, err := newKafkaProducerMessage(t.Context(), KafkaProduceRequest{
			Config: KafkaBrokerConfig{Topic: testTopic}, Format: " TombStone ", Partition: &partition,
		})
		if err != nil {
			t.Fatal(err)
		}
		if msg.Topic != testTopic || msg.Value != nil || msg.Key != nil || msg.Partition != partition {
			t.Fatalf("message = %+v", msg)
		}
	})

	t.Run("key format requests an explicitly empty key", func(t *testing.T) {
		msg, err := newKafkaProducerMessage(t.Context(), KafkaProduceRequest{
			Config: KafkaBrokerConfig{Topic: testTopic}, Value: "v", KeyFormat: "text",
		})
		if err != nil {
			t.Fatal(err)
		}
		if msg.Key == nil {
			t.Fatal("an explicitly formatted empty key must not become an absent key")
		}
		key, err := msg.Key.Encode()
		if err != nil {
			t.Fatal(err)
		}
		if len(key) != 0 {
			t.Fatalf("key = %x, want empty", key)
		}
	})
}

func TestCovKafkaProducerMessageRejectsKeyAndRegistryConfigErrors(t *testing.T) {
	t.Run("invalid key bytes", func(t *testing.T) {
		msg, err := newKafkaProducerMessage(t.Context(), KafkaProduceRequest{
			Config: KafkaBrokerConfig{Topic: testTopic}, Value: "v", Key: "xyz", KeyFormat: "hex",
		})
		if err == nil || !strings.Contains(err.Error(), "invalid hex key") || msg != nil {
			t.Fatalf("message = %v, err = %v", msg, err)
		}
	})

	t.Run("invalid registry TLS config", func(t *testing.T) {
		missingCA := filepath.Join(t.TempDir(), "missing-ca.pem")
		msg, err := newKafkaProducerMessage(t.Context(), KafkaProduceRequest{
			Config: KafkaBrokerConfig{Topic: testTopic, SchemaRegistry: &SchemaRegistryConfig{
				URL: "http://registry.test", CAFile: missingCA,
			}},
			Value: "v",
		})
		if err == nil || !strings.Contains(err.Error(), "read CA file") || msg != nil {
			t.Fatalf("message = %v, err = %v", msg, err)
		}
	})
}
