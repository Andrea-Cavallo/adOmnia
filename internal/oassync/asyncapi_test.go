package oassync

import (
	"errors"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// asyncAPIDoc adapts the channel and message shapes of the ordersAsyncAPI
// fixture to local refs only, so the helpers can be tested hermetically.
const asyncAPIDoc = `asyncapi: 3.0.0
info:
  title: Order events
  version: 1.0.0
servers:
  main:
    host: localhost:9092
    protocol: kafka
  backup:
    host: localhost:9093
    protocol: Kafka
  metrics:
    host: localhost:9094
    protocol: mqtt
channels:
  users:
    address: users.{region}
    messages:
      created:
        name: UserCreated
        payload:
          schemaFormat: application/vnd.apache.avro;version=1.9.0
          schema: '{"type":"record","name":"User","fields":[{"name":"name","type":"string"}]}'
  shipments:
    address: shipments
    messages:
      sent:
        name: Shipment
        payload:
          schemaFormat: application/vnd.google.protobuf;version=3
          schema:
            type: object
            properties:
              id:
                type: integer
  bound:
    address: ignored-address
    bindings:
      kafka:
        topic: bound-topic
    messages:
      noticed:
        messageId: BoundNoticed
        schemaFormat: application/vnd.apache.avro
        payload: '{"type":"record","name":"Bound","fields":[]}'
operations:
  onUser:
    action: send
    channel:
      $ref: '#/channels/users'
  onShipment:
    action: receive
    channel:
      $ref: '#/channels/shipments'
`

const asyncAPIV2Doc = `asyncapi: 2.6.0
servers:
  main:
    protocol: kafka
channels:
  orders:
    publish:
      message:
        payload:
          type: object
    subscribe:
      message:
        payload:
          type: object
  audit:
    publish:
      message:
        payload:
          type: object
`

func mustParseNode(t *testing.T, doc string) *yaml.Node {
	t.Helper()
	root, err := ParseSpecNode([]byte(doc))
	if err != nil {
		t.Fatalf("ParseSpecNode: %v", err)
	}
	return root
}

func TestSpecKindDetectsDocuments(t *testing.T) {
	cases := []struct {
		name string
		doc  string
		want string
	}{
		{"openapi", "openapi: 3.0.3\npaths: {}\n", "openapi"},
		{"swagger", "swagger: \"2.0\"\n", "swagger"},
		{"asyncapi", asyncAPIDoc, "asyncapi"},
		{"bom prefixed", "\ufeffasyncapi: 3.0.0\n", "asyncapi"},
		{"plain mapping", "info:\n  title: x\n", ""},
		{"scalar document", "just text\n", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SpecKind(mustParseNode(t, tc.doc)); got != tc.want {
				t.Fatalf("SpecKind = %q, want %q", got, tc.want)
			}
		})
	}
	if _, err := ParseSpecNode([]byte("")); err == nil || !strings.Contains(err.Error(), "the file is empty") {
		t.Fatalf("empty document error = %v", err)
	}
	if _, err := ParseSpecNode([]byte("a\x00b")); err == nil || !strings.Contains(err.Error(), "could not read it as JSON or YAML") {
		t.Fatalf("invalid document error = %v", err)
	}
}

func TestOutlineAsyncAPINodeCountsOperationsAndProtocols(t *testing.T) {
	operations, protocols := OutlineAsyncAPINode(mustParseNode(t, asyncAPIDoc))
	if operations != 2 {
		t.Fatalf("operations = %d, want 2 (the operations map entries)", operations)
	}
	if strings.Join(protocols, ",") != "kafka,mqtt" {
		t.Fatalf("protocols = %v, want [kafka mqtt] (lower-cased, de-duplicated, sorted)", protocols)
	}

	operations, protocols = OutlineAsyncAPINode(mustParseNode(t, asyncAPIV2Doc))
	if operations != 3 {
		t.Fatalf("v2 operations = %d, want 3 (publish+subscribe of orders, publish of audit)", operations)
	}
	if strings.Join(protocols, ",") != "kafka" {
		t.Fatalf("v2 protocols = %v", protocols)
	}

	modern := mustParseNode(t, "asyncapi: 3.0.0\nchannels:\n  a:\n    address: a\n  b:\n    address: b\n")
	operations, protocols = OutlineAsyncAPINode(modern)
	if operations != 2 || len(protocols) != 0 {
		t.Fatalf("v3 without operations map = %d, %v; want 2 channels, no protocols", operations, protocols)
	}
}

func TestMatchesAsyncAPIAddress(t *testing.T) {
	cases := []struct {
		address string
		topic   string
		want    bool
	}{
		{"users.{region}", "users.eu", true},
		{"users.{region}", "users.eu.west", true},
		{"users.{region}", "users", false},
		{"users.{region}", "other.eu", false},
		{"a.{x}.{y}", "a.1.2", true},
		{"shipments", "shipments", true},
		{"shipments", "other", false},
		{"", "x", false},
	}
	for _, tc := range cases {
		if got := MatchesAsyncAPIAddress(tc.address, tc.topic); got != tc.want {
			t.Errorf("MatchesAsyncAPIAddress(%q, %q) = %v, want %v", tc.address, tc.topic, got, tc.want)
		}
	}
}

func TestClassifyAsyncAPISchema(t *testing.T) {
	cases := []struct {
		format string
		want   string
	}{
		{"application/vnd.apache.avro;version=1.9.0", "AVRO"},
		{"application/vnd.google.protobuf;version=3", "PROTOBUF"},
		{"AVRO", "AVRO"},
		{"application/json", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := ClassifyAsyncAPISchema(tc.format); got != tc.want {
			t.Errorf("ClassifyAsyncAPISchema(%q) = %q, want %q", tc.format, got, tc.want)
		}
	}
}

func TestFindAsyncAPIChannel(t *testing.T) {
	root := mustParseNode(t, asyncAPIDoc)
	cases := []struct {
		topic       string
		wantAddress string
	}{
		{"shipments", "shipments"},
		{"users.eu", "users.{region}"},
		{"bound-topic", "ignored-address"},
	}
	for _, tc := range cases {
		channel := FindAsyncAPIChannel(root, tc.topic)
		if channel == nil {
			t.Errorf("no channel for %q", tc.topic)
			continue
		}
		if got := nodeScalar(channel, "address"); got != tc.wantAddress {
			t.Errorf("channel for %q has address %q, want %q", tc.topic, got, tc.wantAddress)
		}
	}
	if channel := FindAsyncAPIChannel(root, "missing"); channel != nil {
		t.Fatalf("channel for a missing topic = %v", channel)
	}

	// An exact address wins over a templated one that also matches.
	exact := mustParseNode(t, "asyncapi: 3.0.0\nchannels:\n  templated:\n    address: users.{region}\n  exact:\n    address: users.eu\n")
	if channel := FindAsyncAPIChannel(exact, "users.eu"); channel == nil || nodeScalar(channel, "address") != "users.eu" {
		t.Fatalf("exact match did not win: %v", channel)
	}
}

func TestFindAsyncAPIPayloads(t *testing.T) {
	root := mustParseNode(t, asyncAPIDoc)

	payloads, err := FindAsyncAPIPayloads(root, "users.eu")
	if err != nil {
		t.Fatalf("users.eu: %v", err)
	}
	if len(payloads) != 1 || payloads[0].Name != "UserCreated" || payloads[0].Kind != "AVRO" ||
		payloads[0].Source != `{"type":"record","name":"User","fields":[{"name":"name","type":"string"}]}` {
		t.Fatalf("users.eu payloads = %+v", payloads)
	}

	payloads, err = FindAsyncAPIPayloads(root, "shipments")
	if err != nil {
		t.Fatalf("shipments: %v", err)
	}
	if len(payloads) != 1 || payloads[0].Name != "Shipment" || payloads[0].Kind != "PROTOBUF" ||
		payloads[0].Source != `{"type":"object","properties":{"id":{"type":"integer"}}}` {
		t.Fatalf("shipments payloads = %+v", payloads)
	}

	// Message-level schemaFormat with a scalar payload, named by messageId.
	payloads, err = FindAsyncAPIPayloads(root, "bound-topic")
	if err != nil {
		t.Fatalf("bound-topic: %v", err)
	}
	if len(payloads) != 1 || payloads[0].Name != "BoundNoticed" || payloads[0].Kind != "AVRO" {
		t.Fatalf("bound-topic payloads = %+v", payloads)
	}

	if _, err := FindAsyncAPIPayloads(root, "missing"); err == nil || !strings.Contains(err.Error(), "the spec has no channel for missing") {
		t.Fatalf("missing topic error = %v", err)
	}
}

func TestFindAsyncAPIPayloadsExpandsOneOfAndActions(t *testing.T) {
	oneOf := mustParseNode(t, `asyncapi: 3.0.0
channels:
  multi:
    address: multi
    messages:
      combined:
        oneOf:
          - schemaFormat: application/vnd.apache.avro
            payload: '{"type":"record","name":"First","fields":[]}'
          - schemaFormat: application/vnd.google.protobuf
            payload: '{"type":"message"}'
`)
	payloads, err := FindAsyncAPIPayloads(oneOf, "multi")
	if err != nil {
		t.Fatalf("oneOf: %v", err)
	}
	if len(payloads) != 2 || payloads[0].Name != "combined 1" || payloads[0].Kind != "AVRO" || payloads[1].Name != "combined 2" || payloads[1].Kind != "PROTOBUF" {
		t.Fatalf("oneOf payloads = %+v", payloads)
	}

	actions := mustParseNode(t, `asyncapi: 2.6.0
channels:
  events:
    address: events
    publish:
      message:
        name: Published
        schemaFormat: application/vnd.apache.avro
        payload: '{"type":"record","name":"P","fields":[]}'
    subscribe:
      message:
        name: Subscribed
        schemaFormat: application/vnd.google.protobuf
        payload: '{"type":"message"}'
`)
	payloads, err = FindAsyncAPIPayloads(actions, "events")
	if err != nil {
		t.Fatalf("actions: %v", err)
	}
	if len(payloads) != 2 || payloads[0].Name != "Published" || payloads[1].Name != "Subscribed" {
		t.Fatalf("action payloads = %+v", payloads)
	}
}

func TestFindAsyncAPIPayload(t *testing.T) {
	root := mustParseNode(t, asyncAPIDoc)

	payload, err := FindAsyncAPIPayload(root, "users.eu", "", "UserCreated")
	if err != nil || payload.Kind != "AVRO" {
		t.Fatalf("by name = %+v, %v", payload, err)
	}
	payload, err = FindAsyncAPIPayload(root, "users.eu", "AVRO", "")
	if err != nil || payload.Name != "UserCreated" {
		t.Fatalf("by kind = %+v, %v", payload, err)
	}
	if _, err := FindAsyncAPIPayload(root, "users.eu", "PROTOBUF", ""); !errors.Is(err, ErrNoAsyncAPIPayload) {
		t.Fatalf("kind without match = %v, want ErrNoAsyncAPIPayload", err)
	}
	if _, err := FindAsyncAPIPayload(root, "missing", "", ""); err == nil || !strings.Contains(err.Error(), "no channel") {
		t.Fatalf("missing topic = %v", err)
	}

	oneOf := mustParseNode(t, `asyncapi: 3.0.0
channels:
  multi:
    address: multi
    messages:
      combined:
        oneOf:
          - schemaFormat: application/vnd.apache.avro
            payload: '{"type":"record","name":"First","fields":[]}'
          - schemaFormat: application/vnd.google.protobuf
            payload: '{"type":"message"}'
`)
	if _, err := FindAsyncAPIPayload(oneOf, "multi", "", ""); err == nil || !strings.Contains(err.Error(), "multi has several messages; choose combined 1 or combined 2") {
		t.Fatalf("ambiguous = %v", err)
	}
	payload, err = FindAsyncAPIPayload(oneOf, "multi", "AVRO", "")
	if err != nil || payload.Name != "combined 1" {
		t.Fatalf("kind disambiguates = %+v, %v", payload, err)
	}
}
