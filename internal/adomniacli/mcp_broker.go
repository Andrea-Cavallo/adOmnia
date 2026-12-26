package adomniacli

import (
	"bytes"
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/kafka"
)

// Broker Studio from an agent: test a cluster, create its topics, then prepare the connection (with the
// message format of every topic) in the open app, and save it when the user says so.

func mcpBrokerTools(connection map[string]any) []mcpTool {
	str := func(description string) map[string]any {
		return map[string]any{"type": "string", "description": description}
	}
	integer := func(description string) map[string]any {
		return map[string]any{"type": "integer", "description": description}
	}
	topic := map[string]any{"type": "object", "properties": map[string]any{
		"name":              str("Topic name."),
		"partitions":        integer("Partitions (default 1)."),
		"replicationFactor": integer("Replication factor (default 1)."),
		"configs":           map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "Topic configs, e.g. {\"retention.ms\": \"86400000\", \"cleanup.policy\": \"compact\"}."},
		"format": map[string]any{"type": "object", "description": "Message format shown in Broker Studio → Produce for this topic: {key, headers: {name: value}, value (JSON object/array or text, may use {{variables}}), contentType}.", "properties": map[string]any{
			"key": str("Example key."), "headers": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}}, "value": map[string]any{"description": "Example body: any JSON value or a string."}, "contentType": str("application/json (default), text/plain, application/xml…"),
		}},
	}, "required": []string{"name"}}
	topics := map[string]any{"type": "array", "items": topic, "description": "The topics with their format."}
	withConnection := func(extra map[string]any, required ...string) map[string]any {
		props := maps.Clone(connection)
		maps.Copy(props, extra)
		return map[string]any{"type": "object", "properties": props, "required": append([]string{"brokers"}, required...)}
	}
	network := map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": true}
	readOnly := map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": true}
	app := map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}
	draft := withConnection(map[string]any{"name": str("Connection name shown in Broker Studio, e.g. \"Payments · staging\"."), "topics": topics}, "name")
	return []mcpTool{
		{"kafka_test_connection", "Test a Kafka connection", "Connect with brokers, TLS (PEM files) and SASL and return the brokers and topics seen, or the exact connection error.", withConnection(nil), readOnly},
		{"kafka_create_topics", "Create Kafka topics", "Create several topics with partitions, replication factor and configs. A topic that already exists is reported as existing, not as an error.", withConnection(map[string]any{"topics": topics}, "topics"), network},
		{"broker_prepare", "Prepare a Broker Studio connection", "Show a Kafka connection in the open adOmnia app, Broker Studio, filled in and NOT saved: brokers, TLS PEM file paths, SASL, and the topics with their message format (Produce gets a template per topic). The user reviews it; call broker_save when they ask to save. Passwords should be {{variables}} or typed by the user in the app.", draft, app},
		{"broker_save", "Save a Broker Studio connection", "Save the Kafka connection (same arguments as broker_prepare) as a Broker Studio profile in the open adOmnia app, with its topics and formats; passwords go to the Vault like a connection saved by hand. Only when the user asked to save.", draft, app},
	}
}

func brokerTool(name string) bool { return name == "broker_prepare" || name == "broker_save" }

type mcpBrokerTopic struct {
	Name              string            `json:"name"`
	Partitions        int32             `json:"partitions"`
	ReplicationFactor int16             `json:"replicationFactor"`
	Configs           map[string]string `json:"configs,omitempty"`
	Format            *struct {
		Key         string            `json:"key,omitempty"`
		Headers     map[string]string `json:"headers,omitempty"`
		Value       jsonv1.RawMessage `json:"value,omitempty"`
		ContentType string            `json:"contentType,omitempty"`
	} `json:"format,omitempty"`
}

type mcpBrokerArgs struct {
	mcpKafkaArgs
	Name   string           `json:"name"`
	Topics []mcpBrokerTopic `json:"topics"`
}

// absoluteTLSFiles resolves relative PEM paths against the MCP workspace: the app reads them later from
// another working directory.
func (s *mcpServer) absoluteTLSFiles(files kafka.TLSFiles) kafka.TLSFiles {
	resolve := func(path string) string {
		path = strings.TrimSpace(path)
		if path == "" || filepath.IsAbs(path) {
			return path
		}
		if s.workspace != "" {
			return filepath.Join(s.workspace, path)
		}
		if absolute, err := filepath.Abs(path); err == nil {
			return absolute
		}
		return path
	}
	files.CAFile, files.CertFile, files.KeyFile = resolve(files.CAFile), resolve(files.CertFile), resolve(files.KeyFile)
	return files
}

func kafkaTestConnection(cfg kafka.KafkaBrokerConfig) (string, error) {
	brokers, topics, err := kafka.TestConnection(cfg)
	if err != nil {
		return "", fmt.Errorf("connection failed: %w", err)
	}
	return jsonText(map[string]any{"ok": true, "brokers": brokers, "topics": topics})
}

func (s *mcpServer) kafkaCreateTopics(cfg kafka.KafkaBrokerConfig, raw jsonv1.RawMessage) (string, error) {
	var args mcpBrokerArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if len(args.Topics) == 0 {
		return "", errors.New("topics are required")
	}
	results := make([]map[string]any, 0, len(args.Topics))
	for _, topic := range args.Topics {
		body, err := jsonutil.Marshal(kafka.KafkaTopicAdminRequest{Config: cfg, Topic: topic.Name, Partitions: topic.Partitions, ReplicationFactor: topic.ReplicationFactor, Configs: topic.Configs})
		if err != nil {
			return "", err
		}
		_, err = s.mock(http.MethodPost, "/kafka/topic-create", body)
		switch {
		case err == nil:
			results = append(results, map[string]any{"topic": topic.Name, "status": "created"})
		case strings.Contains(strings.ToLower(err.Error()), "already exists"):
			results = append(results, map[string]any{"topic": topic.Name, "status": "exists"})
		default:
			results = append(results, map[string]any{"topic": topic.Name, "status": "failed", "error": err.Error()})
		}
	}
	return jsonText(map[string]any{"topics": results})
}

// callBrokerTool sends the connection to the open app: the renderer fills Broker Studio and, for
// broker_save, stores it through the same path (and Vault) as a connection saved by hand.
func (s *mcpServer) callBrokerTool(name string, raw jsonv1.RawMessage) (string, error) {
	var args mcpBrokerArgs
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &args); err != nil {
			return "", fmt.Errorf("invalid arguments: %w", err)
		}
	}
	if strings.TrimSpace(args.Name) == "" || len(args.Brokers) == 0 {
		return "", errors.New("name and brokers are required")
	}
	if name == "broker_save" {
		// SECURITY(F-ea8219c60e): broker_save persists the connection in the desktop
		// app (and its Vault), so it needs the explicit --write opt-in like the other
		// write tools. broker_prepare only fills a draft and stays ungated.
		if err := s.requireWrite(); err != nil {
			return "", err
		}
	}
	files := s.absoluteTLSFiles(args.TLSFiles)
	config := map[string]any{
		"brokers": strings.Join(args.Brokers, ","), "clientId": args.ClientID,
		"tls": args.TLS || files.CAFile != "" || files.CertFile != "", "caFile": files.CAFile, "certFile": files.CertFile, "keyFile": files.KeyFile, "insecureSkipVerify": files.InsecureSkipVerify,
	}
	if args.SASL != nil && args.SASL.Enabled {
		config["saslEnabled"], config["saslMechanism"], config["saslUsername"], config["saslPassword"] = true, args.SASL.Mechanism, args.SASL.Username, args.SASL.Password
	}
	topics := make([]map[string]any, 0, len(args.Topics))
	for _, topic := range args.Topics {
		entry := map[string]any{"name": topic.Name}
		if topic.Format != nil {
			value := ""
			if len(topic.Format.Value) > 0 {
				if value, _ = kafkaPayload(topic.Format.Value); value != "" && strings.HasPrefix(strings.TrimSpace(value), "{") {
					value = prettyJSON(value)
				}
			}
			entry["key"], entry["headers"], entry["value"], entry["contentType"] = topic.Format.Key, topic.Format.Headers, value, topic.Format.ContentType
		}
		topics = append(topics, entry)
	}
	if len(topics) > 0 {
		config["topic"] = topics[0]["name"]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	result, err := appCall(ctx, "broker_draft", map[string]any{"name": args.Name, "protocol": "kafka", "config": config, "topics": topics, "save": name == "broker_save"})
	if err != nil {
		return "", err
	}
	return jsonText(result)
}

// prettyJSON indents a JSON body for the Produce editor, keeping the agent's key order.
func prettyJSON(text string) string {
	var out bytes.Buffer
	if jsonv1.Indent(&out, []byte(text), "", "  ") != nil {
		return text
	}
	return out.String()
}
