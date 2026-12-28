package adomniacli

import (
	"bytes"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/kafka"
)

// Kafka from an agent: the same handlers the Kafka panel calls (s.mux), so a message produced
// here is built exactly like one sent from the app.

func mcpKafkaTools() []mcpTool {
	str := func(description string) map[string]any {
		return map[string]any{"type": "string", "description": description}
	}
	integer := func(description string) map[string]any {
		return map[string]any{"type": "integer", "description": description}
	}
	connection := map[string]any{
		"brokers":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Bootstrap brokers, e.g. [\"localhost:9092\"]."},
		"tls":                map[string]any{"type": "boolean", "description": "Connect with TLS."},
		"caFile":             str("TLS: PEM file of the cluster CA (absolute, or relative to the MCP workspace). Empty uses the system roots."),
		"certFile":           str("mTLS: PEM file of the client certificate (needs keyFile)."),
		"keyFile":            str("mTLS: PEM file of the client private key."),
		"insecureSkipVerify": map[string]any{"type": "boolean", "description": "TLS without verifying the broker certificate (local test clusters only)."},
		"sasl":               map[string]any{"type": "object", "description": "SASL: {enabled, mechanism (PLAIN, SCRAM-SHA-256, SCRAM-SHA-512), username, password}."},
		"clientId":           str("Optional Kafka client id."),
	}
	with := func(extra map[string]any, required ...string) map[string]any {
		props := maps.Clone(connection)
		maps.Copy(props, extra)
		return map[string]any{"type": "object", "properties": props, "required": append([]string{"brokers"}, required...)}
	}
	message := map[string]any{
		"topic":   str("Topic name."),
		"key":     str("Message key (optional)."),
		"value":   map[string]any{"description": "Payload: a string, or any JSON value (object, array…) sent as compact JSON."},
		"headers": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "Record headers, e.g. {\"content-type\": \"application/json\", \"traceparent\": \"…\"}."},
	}
	readOnly := map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": true}
	network := map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false, "openWorldHint": true}
	produce := with(message, "topic", "value")
	produce["properties"].(map[string]any)["partition"] = integer("Partition (default: the partitioner chooses from the key).")
	loadProps := map[string]any{"concurrency": integer("Parallel producers (1–200, default 10)."), "totalMsgs": integer("Messages to send (default 1000; ignored with durationS)."), "durationS": integer("Send for this many seconds instead of a count."), "rampUpMs": integer("Ramp the producers up over this many ms."), "varyField": str("JSON field of the payload made unique per message (e.g. \"id\").")}
	maps.Copy(loadProps, message)
	return append([]mcpTool{
		{"kafka_topics", "List Kafka topics", "List the topics of a Kafka cluster.", with(nil), readOnly},
		{"kafka_produce", "Produce a Kafka message", "Requires --write. Send one record to a topic, with key, headers and a JSON or text payload, as the Kafka panel does. Returns partition and offset.", produce, network},
		{"kafka_browse", "Read Kafka messages", "Read the records of a topic from the oldest (or, with follow, only the ones that arrive in the next seconds), filtered by key, value or header; use it to check what was produced.", with(map[string]any{
			"topic": str("Topic name."), "maxMsgs": integer("Records to return (1–500, default 50)."), "partition": integer("Only this partition."), "follow": map[string]any{"type": "boolean", "description": "Skip what is already in the topic and wait up to maxWait seconds for new records."}, "maxWait": integer("Seconds to wait for records (1–30, default 5)."),
			"keyContains": str("Only records whose key contains this."), "valueContains": str("Only records whose value contains this."), "headerKey": str("Only records with this header."), "headerValue": str("…with this header value."),
		}, "topic"), readOnly},
		{"kafka_load_test", "Load test a Kafka topic", "Requires --write. Produce many records with N parallel producers and return successes, failures, p50/p95/p99 send latency, throughput and per-second timeline.", with(loadProps, "topic", "value"), network},
	}, mcpBrokerTools(connection)...)
}

func kafkaTool(name string) bool { return strings.HasPrefix(name, "kafka_") }

type mcpKafkaArgs struct {
	Brokers []string `json:"brokers"`
	TLS     bool     `json:"tls"`
	kafka.TLSFiles
	SASL          *kafka.SASL       `json:"sasl"`
	ClientID      string            `json:"clientId"`
	Topic         string            `json:"topic"`
	Key           string            `json:"key"`
	Value         jsonv1.RawMessage `json:"value"`
	Headers       map[string]string `json:"headers"`
	Partition     *int32            `json:"partition"`
	MaxMsgs       int               `json:"maxMsgs"`
	Follow        bool              `json:"follow"`
	MaxWait       int               `json:"maxWait"`
	KeyContains   string            `json:"keyContains"`
	ValueContains string            `json:"valueContains"`
	HeaderKey     string            `json:"headerKey"`
	HeaderValue   string            `json:"headerValue"`
	Concurrency   int               `json:"concurrency"`
	TotalMsgs     int               `json:"totalMsgs"`
	DurationS     int               `json:"durationS"`
	RampUpMs      int               `json:"rampUpMs"`
	VaryField     string            `json:"varyField"`
}

// kafkaPayload keeps a string payload as is and sends any other JSON value compactly.
func kafkaPayload(raw jsonv1.RawMessage) (string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return "", errors.New("value is required")
	}
	var text string
	if strings.HasPrefix(trimmed, `"`) {
		if err := json.Unmarshal(raw, &text); err != nil {
			return "", fmt.Errorf("invalid value: %w", err)
		}
		return text, nil
	}
	var buf bytes.Buffer
	if err := jsonv1.Compact(&buf, raw); err != nil {
		return "", fmt.Errorf("invalid value: %w", err)
	}
	return buf.String(), nil
}

func (s *mcpServer) callKafkaTool(name string, raw jsonv1.RawMessage) (string, error) {
	var args mcpKafkaArgs
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &args); err != nil {
			return "", fmt.Errorf("invalid arguments: %w", err)
		}
	}
	if len(args.Brokers) == 0 {
		return "", errors.New("brokers are required, e.g. [\"localhost:9092\"]")
	}
	cfg := kafka.KafkaBrokerConfig{Brokers: args.Brokers, Topic: args.Topic, TLS: args.TLS, TLSFiles: s.absoluteTLSFiles(args.TLSFiles), SASL: args.SASL, ClientID: args.ClientID}
	if cfg.CAFile != "" || cfg.CertFile != "" {
		cfg.TLS = true
	}
	switch name {
	case "kafka_test_connection":
		return kafkaTestConnection(cfg)
	case "kafka_create_topics":
		return s.kafkaCreateTopics(cfg, raw)
	}
	var path string
	var body any
	switch name {
	case "kafka_topics":
		path, body = "/kafka/topics", cfg
	case "kafka_produce", "kafka_load_test":
		if args.Topic == "" {
			return "", errors.New("topic is required")
		}
		value, err := kafkaPayload(args.Value)
		if err != nil {
			return "", err
		}
		if name == "kafka_produce" {
			path, body = "/kafka/produce", kafka.KafkaProduceRequest{Config: cfg, Key: args.Key, Value: value, Headers: args.Headers, Partition: args.Partition}
		} else {
			concurrency := min(max(args.Concurrency, 1), 200)
			if args.Concurrency == 0 {
				concurrency = 10
			}
			total := args.TotalMsgs
			if total <= 0 && args.DurationS <= 0 {
				total = 1000
			}
			path, body = "/kafka/loadtest", kafka.KafkaLoadTestRequest{Config: cfg, Key: args.Key, Value: value, Headers: args.Headers, Concurrency: concurrency, TotalMsgs: total, DurationS: args.DurationS, RampUpMs: args.RampUpMs, VaryField: args.VaryField}
		}
	case "kafka_browse":
		if args.Topic == "" {
			return "", errors.New("topic is required")
		}
		path, body = "/kafka/browse", kafka.KafkaBrowseRequest{Config: cfg, Topic: args.Topic, Partition: args.Partition, MaxMsgs: args.MaxMsgs, MaxWait: args.MaxWait, Tail: args.Follow, KeyContains: args.KeyContains, ValueContains: args.ValueContains, HeaderKey: args.HeaderKey, HeaderValue: args.HeaderValue}
	default:
		return "", fmt.Errorf("unknown tool %q", name)
	}
	data, err := jsonutil.Marshal(body)
	if err != nil {
		return "", err
	}
	return s.mock(http.MethodPost, path, data)
}
