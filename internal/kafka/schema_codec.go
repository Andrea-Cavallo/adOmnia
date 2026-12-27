package kafka

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/kafkaschema"
	"github.com/IBM/sarama"
)

func kafkaRegistryType(format string) (string, bool) {
	switch format {
	case "avro":
		return "AVRO", true
	case "protobuf":
		return "PROTOBUF", true
	case "jsonschema":
		return "JSON", true
	default:
		return "", false
	}
}

type kafkaField struct {
	text      string
	format    string
	base64    string
	name      string
	selection kafkaschema.Selection
}

type redactedRegistryError struct {
	message string
	cause   error
}

func (e *redactedRegistryError) Error() string { return e.message }
func (e *redactedRegistryError) Unwrap() error { return e.cause }

func redactedError(err error, cfg *SchemaRegistryConfig) error {
	if err == nil {
		return nil
	}
	return &redactedRegistryError{message: redactRegistryError(err, cfg), cause: err}
}

func makeSchemaSelection(topic, subject, version, message string, key bool) kafkaschema.Selection {
	subject = strings.TrimSpace(subject)
	if topic = strings.TrimSpace(topic); subject == "" && topic != "" {
		subject = topic + schemaSubjectSuffix(key)
	}
	return kafkaschema.Selection{Subject: subject, Version: version, Message: message}
}

func knownPlainFormat(format string) bool {
	switch format {
	case "", "text", "json", "base64", "hex", "tombstone":
		return true
	default:
		return false
	}
}

func decodeBase64Field(value, name string) ([]byte, error) {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil {
		return nil, fmt.Errorf("invalid base64 %s: %w", name, err)
	}
	return decoded, nil
}

// fieldBytes converts one legacy text field or its additive raw-base64 form to
// the exact bytes placed on the wire. Registry formats return Confluent frames.
func (d *schemaDecoder) fieldBytes(ctx context.Context, field kafkaField) ([]byte, error) {
	format := strings.ToLower(strings.TrimSpace(field.format))
	kind, registryFormat := kafkaRegistryType(format)
	if !registryFormat && !knownPlainFormat(format) {
		return nil, fmt.Errorf("unknown Kafka %s format %q", field.name, field.format)
	}
	if field.base64 != "" {
		if registryFormat {
			return nil, fmt.Errorf("the message %s cannot combine base64 bytes with a registry format", field.name)
		}
		if format == "tombstone" {
			return nil, errors.New("a tombstone cannot be combined with base64 bytes")
		}
		return decodeBase64Field(field.base64, field.name)
	}
	switch format {
	case "", "text", "json":
		return []byte(field.text), nil
	case "base64":
		return decodeBase64Field(field.text, field.name)
	case "hex":
		decoded, err := hex.DecodeString(strings.TrimSpace(field.text))
		if err != nil {
			return nil, fmt.Errorf("invalid hex %s: %w", field.name, err)
		}
		return decoded, nil
	case "tombstone":
		if field.name != "value" {
			return nil, errors.New("a tombstone is only valid for the message value")
		}
		return nil, nil
	}
	if d == nil || d.registry == nil {
		return nil, fmt.Errorf("add a Schema Registry in Settings to send the message %s in this format", field.name)
	}
	if ctx == nil {
		return nil, errors.New("a context is required for Schema Registry encoding")
	}
	encoded, _, err := d.registry.EncodePayload(ctx, kind, field.text, field.selection)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("the message %s was not sent: %w", field.name, redactedError(err, d.config))
	}
	return encoded, nil
}

// newKafkaProducerMessage builds a Sarama message without opening a broker
// connection, which keeps registry encoding independently testable.
func newKafkaProducerMessage(ctx context.Context, req KafkaProduceRequest) (*sarama.ProducerMessage, error) {
	decoder, cleanup, err := newSchemaDecoder(req.Config, req.Config.Topic, req.SchemaSubject, req.KeySchemaSubject)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	value, err := decoder.fieldBytes(ctx, kafkaField{
		text: req.Value, format: req.Format, base64: req.ValueBase64, name: "value",
		selection: makeSchemaSelection(req.Config.Topic, req.SchemaSubject, req.SchemaVersion, req.SchemaMessage, false),
	})
	if err != nil {
		return nil, err
	}
	msg := &sarama.ProducerMessage{Topic: req.Config.Topic}
	if !strings.EqualFold(strings.TrimSpace(req.Format), "tombstone") {
		msg.Value = sarama.ByteEncoder(value)
	}
	keyRequested := req.Key != "" || req.KeyBase64 != "" || strings.TrimSpace(req.KeyFormat) != ""
	if keyRequested {
		key, err := decoder.fieldBytes(ctx, kafkaField{
			text: req.Key, format: req.KeyFormat, base64: req.KeyBase64, name: "key",
			selection: makeSchemaSelection(req.Config.Topic, req.KeySchemaSubject, req.KeySchemaVersion, req.KeySchemaMessage, true),
		})
		if err != nil {
			return nil, err
		}
		msg.Key = sarama.ByteEncoder(key)
	}
	for key, value := range req.Headers {
		msg.Headers = append(msg.Headers, sarama.RecordHeader{Key: []byte(key), Value: []byte(value)})
	}
	for _, header := range req.HeadersBinary {
		msg.Headers = append(msg.Headers, sarama.RecordHeader{Key: cloneBytes(header.Key), Value: cloneBytes(header.Value)})
	}
	if req.Partition != nil {
		msg.Partition = *req.Partition
	}
	return msg, nil
}
