package kafkaschema

import (
	"context"

	"github.com/twmb/franz-go/pkg/sr"
)

const (
	// KeyHeader is the Kafka header that carries a key schema ID or GUID.
	KeyHeader = "__key_schema_id"
	// ValueHeader is the Kafka header that carries a value schema ID or GUID.
	ValueHeader = "__value_schema_id"
)

var confluent sr.ConfluentHeader

type message struct {
	index []byte
	body  []byte
}

func headerIndex(index []byte) []byte {
	if len(index) == 0 {
		return []byte{0}
	}
	return index
}

// ConfluentSchemaID extracts a schema ID from a Confluent frame and reports whether it is valid and positive.
func ConfluentSchemaID(data []byte) (int, bool) {
	id, _, err := confluent.DecodeID(data)
	return id, err == nil && id > 0
}

// DecodePayload decodes data identified by a Kafka header or Confluent payload frame.
// The boolean reports whether either framing form was recognized.
func (r *Registry) DecodePayload(ctx context.Context, data, header []byte, subject string) (Result, bool, error) {
	if len(header) > 0 {
		if guid, index, err := confluent.DecodeGUID(header); err == nil {
			result, err := r.decode(ctx, message{index: headerIndex(index), body: data}, 0, guid, subject)
			return result, true, err
		}
		if id, ok := ConfluentSchemaID(header); ok {
			result, err := r.decode(ctx, message{index: headerIndex(header[5:]), body: data}, id, "", subject)
			return result, true, err
		}
	}
	id, ok := ConfluentSchemaID(data)
	if !ok {
		return Result{}, false, nil
	}
	result, err := r.decode(ctx, message{body: data[5:]}, id, "", subject)
	return result, true, err
}

func (r *Registry) decode(ctx context.Context, payload message, id int, guid, subject string) (Result, error) {
	schema, err := r.schema(ctx, id, guid)
	if err != nil {
		return Result{}, err
	}
	info := schema.infoFor(subject)
	result, err := schema.decode(payload)
	info.Message = result.Info.Message
	result.Info = info
	return result, err
}
