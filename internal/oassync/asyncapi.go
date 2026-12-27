package oassync

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// AsyncAPIPayload is one Avro or Protobuf payload declared by an AsyncAPI
// channel message.
type AsyncAPIPayload struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Source string `json:"source"`
}

// ErrNoAsyncAPIPayload is returned when a channel declares no Avro or Protobuf
// payload that matches the requested kind and message.
var ErrNoAsyncAPIPayload = errors.New("the channel has no Avro or Protobuf payload")

// addressParameter matches an escaped {parameter} inside a quoted channel
// address, so templated addresses can be turned into a topic pattern.
var addressParameter = regexp.MustCompile(`\\\{[^{}]+\\\}`)

// OutlineAsyncAPINode counts the operations of an AsyncAPI document and lists
// the protocols of its servers, lower-cased, de-duplicated and sorted. Documents
// with an operations map count its entries; older 2.x documents count the
// publish/subscribe actions of each channel, newer ones the channels themselves.
func OutlineAsyncAPINode(root *yaml.Node) (operations int, protocols []string) {
	seen := map[string]bool{}
	protocols = []string{}
	eachEntry(root, nodeMapGet(root, "servers"), func(_ string, server *yaml.Node) {
		if protocol := strings.ToLower(nodeScalar(server, "protocol")); protocol != "" && !seen[protocol] {
			seen[protocol] = true
			protocols = append(protocols, protocol)
		}
	})
	sort.Strings(protocols)
	eachEntry(root, nodeMapGet(root, "operations"), func(string, *yaml.Node) { operations++ })
	if operations > 0 {
		return operations, protocols
	}
	modern := !strings.HasPrefix(nodeScalar(root, "asyncapi"), "2")
	eachEntry(root, nodeMapGet(root, "channels"), func(_ string, channel *yaml.Node) {
		if modern {
			operations++
			return
		}
		for _, action := range []string{"publish", "subscribe"} {
			if nodeMapGet(channel, action) != nil {
				operations++
			}
		}
	})
	return operations, protocols
}

// eachEntry visits every value of a mapping node, resolving local refs first;
// entries that do not resolve to a mapping are skipped.
func eachEntry(root, entries *yaml.Node, visit func(string, *yaml.Node)) {
	if entries == nil || entries.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(entries.Content); i += 2 {
		if entry := nodeLocalTarget(root, entries.Content[i+1]); entry != nil && entry.Kind == yaml.MappingNode {
			visit(entries.Content[i].Value, entry)
		}
	}
}

// MatchesAsyncAPIAddress reports whether a channel address matches a concrete
// topic. Templated addresses like users.{region} match one or more non-slash
// characters per parameter; plain addresses only match themselves.
func MatchesAsyncAPIAddress(address, topic string) bool {
	if address == topic {
		return true
	}
	if !strings.Contains(address, "{") {
		return false
	}
	pattern, err := regexp.Compile("^" + addressParameter.ReplaceAllString(regexp.QuoteMeta(address), "[^/]+?") + "$")
	return err == nil && pattern.MatchString(topic)
}

// ClassifyAsyncAPISchema maps an AsyncAPI schemaFormat to "AVRO" or "PROTOBUF",
// "" for anything else.
func ClassifyAsyncAPISchema(format string) string {
	format = strings.ToLower(format)
	switch {
	case strings.Contains(format, "avro"):
		return "AVRO"
	case strings.Contains(format, "protobuf"):
		return "PROTOBUF"
	}
	return ""
}

// FindAsyncAPIChannel returns the channel node that serves topic: first an
// exact match on the channel address or its Kafka binding topic, then a
// templated address match. nil when no channel matches.
func FindAsyncAPIChannel(root *yaml.Node, topic string) *yaml.Node {
	var exact, templated *yaml.Node
	eachEntry(root, nodeMapGet(root, "channels"), func(key string, channel *yaml.Node) {
		address := defaultString(nodeScalar(channel, "address"), key)
		bound := nodeScalar(nodeMapGet(nodeMapGet(channel, "bindings"), "kafka"), "topic")
		switch {
		case exact == nil && (address == topic || bound == topic):
			exact = channel
		case templated == nil && MatchesAsyncAPIAddress(address, topic):
			templated = channel
		}
	})
	if exact != nil {
		return exact
	}
	return templated
}

// FindAsyncAPIPayloads returns the Avro and Protobuf payloads declared by the
// channel that serves topic: the messages map plus the publish/subscribe
// message actions. Message payloads carry their schema either next to the
// message (schemaFormat + payload) or inside the payload (schemaFormat +
// schema); oneOf lists expand into one payload per option. Scalar payloads keep
// their raw text, mapping payloads are encoded as JSON.
func FindAsyncAPIPayloads(root *yaml.Node, topic string) ([]AsyncAPIPayload, error) {
	channel := FindAsyncAPIChannel(root, topic)
	if channel == nil {
		return nil, fmt.Errorf("the spec has no channel for %s", topic)
	}
	var payloads []AsyncAPIPayload
	seen := map[*yaml.Node]bool{}
	var failure error
	var add func(name string, message *yaml.Node)
	add = func(name string, message *yaml.Node) {
		message = nodeLocalTarget(root, message)
		if message == nil || seen[message] {
			return
		}
		seen[message] = true
		if options := nodeMapGet(message, "oneOf"); options != nil && options.Kind == yaml.SequenceNode {
			for i, option := range options.Content {
				add(fmt.Sprintf("%s %d", name, i+1), option)
			}
			return
		}
		name = defaultString(defaultString(nodeScalar(message, "name"), nodeScalar(message, "messageId")), name)
		payload := nodeLocalTarget(root, nodeMapGet(message, "payload"))
		format := nodeScalar(message, "schemaFormat")
		if inner := nodeMapGet(payload, "schema"); inner != nil && nodeMapGet(payload, "schemaFormat") != nil {
			format, payload = nodeScalar(payload, "schemaFormat"), nodeLocalTarget(root, inner)
		}
		kind := ClassifyAsyncAPISchema(format)
		if kind == "" || payload == nil {
			return
		}
		source := payload.Value
		if payload.Kind != yaml.ScalarNode {
			encoded, err := nodeJSON(payload)
			if err != nil {
				failure = err
				return
			}
			source = string(encoded)
		}
		payloads = append(payloads, AsyncAPIPayload{Name: name, Kind: kind, Source: source})
	}
	eachEntry(root, nodeMapGet(channel, "messages"), func(name string, message *yaml.Node) { add(name, message) })
	for _, action := range []string{"publish", "subscribe"} {
		if message := nodeMapGet(nodeLocalTarget(root, nodeMapGet(channel, action)), "message"); message != nil {
			add(action, message)
		}
	}
	return payloads, failure
}

// FindAsyncAPIPayload picks one payload of the channel that serves topic: the
// message named message when given, otherwise the only payload left after
// filtering by kind ("AVRO" or "PROTOBUF", "" for any). It returns
// ErrNoAsyncAPIPayload when nothing matches and an error naming the choices
// when several payloads match.
func FindAsyncAPIPayload(root *yaml.Node, topic, kind, message string) (AsyncAPIPayload, error) {
	payloads, err := FindAsyncAPIPayloads(root, topic)
	if err != nil {
		return AsyncAPIPayload{}, err
	}
	var matching []AsyncAPIPayload
	var names []string
	for _, payload := range payloads {
		if kind != "" && payload.Kind != kind {
			continue
		}
		if message != "" {
			if payload.Name != message {
				continue
			}
			return payload, nil
		}
		matching = append(matching, payload)
		names = append(names, payload.Name)
	}
	switch len(matching) {
	case 0:
		return AsyncAPIPayload{}, ErrNoAsyncAPIPayload
	case 1:
		return matching[0], nil
	}
	return AsyncAPIPayload{}, fmt.Errorf("%s has several messages; choose %s", topic, strings.Join(names, " or "))
}
