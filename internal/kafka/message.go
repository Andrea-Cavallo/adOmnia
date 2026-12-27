package kafka

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Andrea-Cavallo/adOmnia/internal/kafkaschema"
	"github.com/IBM/sarama"
)

const kafkaPlausibleMaxID = 10_000_000

func cloneBytes(data []byte) []byte {
	if data == nil {
		return nil
	}
	cloned := make([]byte, len(data))
	copy(cloned, data)
	return cloned
}

// kafkaBytes keeps the legacy display string useful for text and uses base64 for
// invalid UTF-8. The separate base64 fields on KafkaMessage always retain the bytes.
func kafkaBytes(data []byte) (string, string) {
	if data == nil {
		return "", ""
	}
	if utf8.Valid(data) {
		return string(data), ""
	}
	encoded := base64.StdEncoding.EncodeToString(data)
	return encoded, "base64"
}

func rawBase64(data []byte) string {
	if data == nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(data)
}

func newKafkaMessage(msg *sarama.ConsumerMessage) KafkaMessage {
	key, keyEncoding := kafkaBytes(msg.Key)
	value, valueEncoding := kafkaBytes(msg.Value)
	headers := make(map[string]string, len(msg.Headers))
	binaryHeaders := make([]KafkaBinaryHeader, 0, len(msg.Headers))
	size := len(msg.Key) + len(msg.Value)
	for _, header := range msg.Headers {
		if header == nil {
			continue
		}
		text, _ := kafkaBytes(header.Value)
		headers[strings.ToValidUTF8(string(header.Key), "\uFFFD")] = text
		binaryHeaders = append(binaryHeaders, KafkaBinaryHeader{Key: cloneBytes(header.Key), Value: cloneBytes(header.Value)})
		size += len(header.Key) + len(header.Value)
	}
	record := KafkaMessage{
		Key: key, Value: value, Partition: msg.Partition, Offset: msg.Offset,
		Timestamp: msg.Timestamp.UTC().Format(time.RFC3339), Headers: headers,
		Size: size, KeyBase64: rawBase64(msg.Key), ValueBase64: rawBase64(msg.Value),
		KeyEncoding: keyEncoding, Encoding: valueEncoding,
	}
	if len(binaryHeaders) > 0 {
		record.HeadersBinary = binaryHeaders
	}
	if id, ok := kafkaschema.ConfluentSchemaID(msg.Value); ok && id <= kafkaPlausibleMaxID {
		record.SchemaIssue = fmt.Sprintf("this looks like schema ID %d; add a Schema Registry in Settings to decode it", id)
	}
	return record
}

func kafkaSchemaHeader(headers []*sarama.RecordHeader, name string) []byte {
	for _, header := range headers {
		if header != nil && string(header.Key) == name {
			return header.Value
		}
	}
	return nil
}

// schemaDecoder applies one request's registry and subject overrides to records.
type schemaDecoder struct {
	registry     *kafkaschema.Registry
	config       *SchemaRegistryConfig
	topic        string
	valueSubject string
	keySubject   string
}

func newSchemaDecoder(cfg KafkaBrokerConfig, topic, valueSubject, keySubject string) (*schemaDecoder, func(), error) {
	registry, cleanup, err := newSchemaRegistry(cfg)
	if err != nil {
		return nil, func() {}, err
	}
	return &schemaDecoder{registry: registry, config: cfg.SchemaRegistry, topic: topic, valueSubject: valueSubject, keySubject: keySubject}, cleanup, nil
}

func (d *schemaDecoder) subject(msg *sarama.ConsumerMessage, key bool) string {
	subject := d.valueSubject
	if key {
		subject = d.keySubject
	}
	if subject != "" {
		return subject
	}
	topic := d.topic
	if msg != nil && msg.Topic != "" {
		topic = msg.Topic
	}
	return topic + schemaSubjectSuffix(key)
}

// decode adds schema metadata and decoded display strings without discarding the
// original wire bytes. Decode failures are record-local so one bad record does not
// terminate a consume or browse operation.
func (d *schemaDecoder) decode(ctx context.Context, msg *sarama.ConsumerMessage) KafkaMessage {
	record := newKafkaMessage(msg)
	if d == nil || d.registry == nil || ctx == nil {
		return record
	}
	record.SchemaIssue = ""
	d.decodePart(ctx, msg, &record, true)
	d.decodePart(ctx, msg, &record, false)
	return record
}

func (d *schemaDecoder) decodePart(ctx context.Context, msg *sarama.ConsumerMessage, record *KafkaMessage, key bool) {
	data, headerName := msg.Value, kafkaschema.ValueHeader
	if key {
		data, headerName = msg.Key, kafkaschema.KeyHeader
	}
	if data == nil {
		return
	}
	result, handled, err := d.registry.DecodePayload(ctx, data, kafkaSchemaHeader(msg.Headers, headerName), d.subject(msg, key))
	if !handled {
		return
	}
	info := result.Info
	if key {
		record.KeySchema = &info
	} else {
		record.ValueSchema = &info
	}
	if err != nil {
		issue := redactRegistryError(err, d.config)
		if key {
			record.KeyIssue = issue
			record.Key, record.KeyEncoding = rawBase64(data), "base64"
		} else {
			record.SchemaIssue = issue
			record.Value, record.Encoding, record.Validation = rawBase64(data), "base64", "Not decoded"
		}
		return
	}
	text := string(result.JSON)
	if key {
		record.Key, record.KeyEncoding, record.KeyIssue = text, "", result.Mismatch
		return
	}
	record.Value, record.Encoding = text, ""
	record.Validation = "Valid"
	if result.Mismatch != "" {
		record.Validation, record.SchemaIssue = "Invalid", result.Mismatch
	}
}
