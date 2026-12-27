package kafkaschema

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Selection identifies a schema subject and version, plus an optional Protobuf message.
type Selection struct {
	Subject string
	Version string
	Message string
}

// Details describes a schema, its versions and messages, and an optional example.
type Details struct {
	Type     string   `json:"type"`
	ID       int      `json:"id"`
	Version  int      `json:"version"`
	Versions []int    `json:"versions"`
	Messages []string `json:"messages"`
	Example  string   `json:"example"`
	Schema   string   `json:"schema,omitempty"`
}

var typeNames = map[string]string{"AVRO": "Avro", "PROTOBUF": "Protobuf", "JSON": "JSON Schema"}

func (r *Registry) selected(ctx context.Context, selection Selection) (*loadedSchema, Info, error) {
	version := -1
	if text := strings.TrimSpace(selection.Version); text != "" && text != "latest" {
		parsed, err := strconv.Atoi(text)
		if err != nil || parsed < 1 {
			return nil, Info{}, errors.New("the schema version must be a number or latest")
		}
		version = parsed
	}
	found, err := r.client.SchemaByVersion(ctx, selection.Subject, version)
	if err != nil {
		if ctx.Err() != nil {
			return nil, Info{}, ctx.Err()
		}
		if notFound(err) {
			if version > 0 {
				return nil, Info{}, fmt.Errorf("the Schema Registry has no version %d of %s", version, selection.Subject)
			}
			return nil, Info{}, fmt.Errorf("the Schema Registry has no subject %s", selection.Subject)
		}
		return nil, Info{}, describe(err)
	}
	loaded, err := r.schema(ctx, found.ID, "")
	if err != nil {
		return nil, Info{}, err
	}
	info := loaded.info
	info.Subject, info.Version = found.Subject, found.Version
	return loaded, info, nil
}

// EncodePayload validates text against the selected schema and returns a Confluent-framed payload.
func (r *Registry) EncodePayload(ctx context.Context, wantType, text string, selection Selection) ([]byte, Info, error) {
	loaded, info, err := r.selected(ctx, selection)
	if err != nil {
		return nil, info, err
	}
	if info.Type != wantType {
		return nil, info, fmt.Errorf("%s is a schema of type %s, not %s; change the format", info.Subject, typeNames[info.Type], typeNames[wantType])
	}
	value, err := loaded.encode(text, strings.TrimSpace(selection.Message))
	if err != nil {
		return nil, info, fmt.Errorf("does not match %s version %d: %w", info.Subject, info.Version, err)
	}
	info.Message = value.message
	framed, err := confluent.AppendEncode(nil, info.ID, value.index)
	return append(framed, value.payload...), info, err
}

// DescribeSchema returns schema metadata, available versions, message names, and an example when supported.
func (r *Registry) DescribeSchema(ctx context.Context, selection Selection) (Details, error) {
	loaded, info, err := r.selected(ctx, selection)
	if err != nil {
		return Details{}, err
	}
	details := Details{Type: info.Type, ID: info.ID, Version: info.Version, Versions: []int{info.Version}, Messages: loaded.messages}
	if versions, err := r.client.SubjectVersions(ctx, selection.Subject); err == nil {
		slices.Sort(versions)
		details.Versions = versions
	}
	if loaded.example == nil {
		details.Schema = loaded.source
		return details, nil
	}
	details.Example, err = loaded.example(strings.TrimSpace(selection.Message))
	return details, err
}
