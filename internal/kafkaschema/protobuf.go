package kafkaschema

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/bufbuild/protocompile"
	"github.com/bufbuild/protocompile/linker"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

var protobufExampleless = map[protoreflect.FullName]bool{"google.protobuf.Any": true, "google.protobuf.Value": true}

const rootProto = "adomnia-registry-schema.proto"

var bundledProtos = map[string]string{
	"confluent/meta.proto": `syntax = "proto3";
package confluent;
import "google/protobuf/descriptor.proto";
message Meta {
  string doc = 1;
  map<string, string> params = 2;
  repeated string tags = 3;
}
extend google.protobuf.FileOptions { Meta file_meta = 1088; }
extend google.protobuf.MessageOptions { Meta message_meta = 1088; }
extend google.protobuf.FieldOptions { Meta field_meta = 1088; }
extend google.protobuf.EnumOptions { Meta enum_meta = 1088; }
extend google.protobuf.EnumValueOptions { Meta enum_value_meta = 1088; }
`,
	"confluent/type/decimal.proto": `syntax = "proto3";
package confluent.type;
message Decimal {
  bytes value = 1;
  uint32 precision = 2;
  int32 scale = 3;
}
`,
}

func protobufCodec(ctx context.Context, schema string, refs []reference) (codec, error) {
	files := map[string]string{}
	maps.Copy(files, bundledProtos)
	for _, ref := range refs {
		files[ref.name] = ref.schema
	}
	files[rootProto] = schema
	return compileProtobuf(ctx, protocompile.SourceAccessorFromMap(files), rootProto)
}

func compileProtobuf(ctx context.Context, open func(string) (io.ReadCloser, error), root string) (codec, error) {
	compiler := protocompile.Compiler{Resolver: protocompile.WithStandardImports(&protocompile.SourceResolver{Accessor: open})}
	compiled, err := compiler.Compile(ctx, root)
	if err != nil {
		return codec{}, err
	}
	file := compiled[0]
	resolver := linker.ResolverFromFile(file)
	options := protojson.MarshalOptions{Resolver: resolver, EmitDefaultValues: true}
	decodeMessage := func(descriptor protoreflect.MessageDescriptor, body []byte) (Result, error) {
		result := Result{Info: Info{Message: string(descriptor.FullName())}}
		value := dynamicpb.NewMessage(descriptor)
		if err := (proto.UnmarshalOptions{Resolver: resolver}).Unmarshal(body, value); err != nil {
			return result, fmt.Errorf("the message does not match %s: %w", descriptor.FullName(), protobufError(err))
		}
		encoded, err := options.Marshal(value)
		if err != nil {
			return result, protobufError(err)
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, encoded); err != nil {
			return result, err
		}
		result.JSON = compact.Bytes()
		if unknown := unknownFields(value.GetUnknown()); unknown != "" {
			result.Mismatch = fmt.Sprintf("%s has no field %s", descriptor.FullName(), unknown)
		}
		return result, nil
	}
	decode := func(payload message) (Result, error) {
		body := payload.body
		var index []int
		var err error
		if payload.index != nil {
			index, _, err = confluent.DecodeIndex(payload.index, 32)
		} else {
			index, body, err = confluent.DecodeIndex(body, 32)
		}
		if err != nil {
			return Result{}, errors.New("the message has no valid Protobuf message index")
		}
		descriptor, err := messageAt(file, index)
		if err != nil {
			return Result{}, err
		}
		return decodeMessage(descriptor, body)
	}
	decodeAs := func(body []byte, name string) (Result, error) {
		descriptor, err := messageNamed(file, name)
		if err != nil {
			return Result{}, err
		}
		return decodeMessage(descriptor, body)
	}
	encode := func(text, name string) (encoded, error) {
		descriptor, err := messageNamed(file, name)
		if err != nil {
			return encoded{}, err
		}
		value := dynamicpb.NewMessage(descriptor)
		if err := (protojson.UnmarshalOptions{Resolver: resolver}).Unmarshal([]byte(text), value); err != nil {
			return encoded{}, protobufError(err)
		}
		payload, err := proto.MarshalOptions{Deterministic: true}.Marshal(value)
		if err != nil {
			return encoded{}, protobufError(err)
		}
		return encoded{index: messageIndex(descriptor), payload: payload, message: string(descriptor.FullName())}, nil
	}
	example := func(name string) (string, error) {
		descriptor, err := messageNamed(file, name)
		if err != nil {
			return "", err
		}
		value := dynamicpb.NewMessage(descriptor)
		fillProtobufExample(value, map[protoreflect.FullName]bool{})
		text, err := options.Marshal(value)
		return string(text), err
	}
	return codec{decode: decode, decodeAs: decodeAs, encode: encode, example: example, messages: messageNames(file.Messages()), topLevel: file.Messages().Len()}, nil
}

func protobufError(err error) error {
	text := strings.ReplaceAll(err.Error(), "\u00a0", " ")
	return errors.New(strings.TrimSpace(strings.TrimPrefix(text, "proto:")))
}

func unknownFields(raw []byte) string {
	var numbers []string
	for len(raw) > 0 && len(numbers) < 5 {
		number, _, size := protowire.ConsumeField(raw)
		if size < 0 {
			break
		}
		if text := strconv.Itoa(int(number)); !slices.Contains(numbers, text) {
			numbers = append(numbers, text)
		}
		raw = raw[size:]
	}
	return strings.Join(numbers, ", ")
}

func messageNames(messages protoreflect.MessageDescriptors) []string {
	var names []string
	for i := range messages.Len() {
		if message := messages.Get(i); !message.IsMapEntry() {
			names = append(append(names, string(message.FullName())), messageNames(message.Messages())...)
		}
	}
	return names
}

func messageIndex(descriptor protoreflect.MessageDescriptor) []int {
	index := []int{descriptor.Index()}
	if parent, ok := descriptor.Parent().(protoreflect.MessageDescriptor); ok {
		return append(messageIndex(parent), index...)
	}
	return index
}

func messageNamed(file protoreflect.FileDescriptor, name string) (protoreflect.MessageDescriptor, error) {
	if name == "" {
		return messageAt(file, []int{0})
	}
	names := messageNames(file.Messages())
	for _, candidate := range names {
		if candidate != name && candidate != string(file.Package())+"."+name {
			continue
		}
		messages := file.Messages()
		var found protoreflect.MessageDescriptor
		path := strings.TrimPrefix(strings.TrimPrefix(candidate, string(file.Package())), ".")
		for part := range strings.SplitSeq(path, ".") {
			found = messages.ByName(protoreflect.Name(part))
			messages = found.Messages()
		}
		return found, nil
	}
	return nil, fmt.Errorf("the schema has no message %s; it has %s", name, strings.Join(names, ", "))
}

func fillProtobufExample(value protoreflect.Message, open map[protoreflect.FullName]bool) {
	name := value.Descriptor().FullName()
	if strings.HasPrefix(string(name), "google.protobuf.") {
		return
	}
	open[name] = true
	defer delete(open, name)
	fields := value.Descriptor().Fields()
	for i := range fields.Len() {
		field := fields.Get(i)
		if oneof := field.ContainingOneof(); oneof != nil && oneof.Fields().Get(0) != field {
			continue
		}
		element := field
		if field.IsMap() {
			element = field.MapValue()
		}
		if element.Message() != nil && (open[element.Message().FullName()] || protobufExampleless[element.Message().FullName()]) {
			continue
		}
		switch {
		case field.IsMap():
			entries := value.Mutable(field).Map()
			entry := entries.NewValue()
			if element.Message() != nil {
				fillProtobufExample(entry.Message(), open)
			}
			entries.Set(field.MapKey().Default().MapKey(), entry)
		case field.IsList():
			items := value.Mutable(field).List()
			item := items.NewElement()
			if element.Message() != nil {
				fillProtobufExample(item.Message(), open)
			}
			items.Append(item)
		case field.Message() != nil:
			fillProtobufExample(value.Mutable(field).Message(), open)
		case field.HasPresence():
			value.Set(field, field.Default())
		}
	}
}

func messageAt(file protoreflect.FileDescriptor, index []int) (protoreflect.MessageDescriptor, error) {
	messages := file.Messages()
	var found protoreflect.MessageDescriptor
	for _, i := range index {
		if i < 0 || i >= messages.Len() {
			return nil, fmt.Errorf("the schema has no message at index %v", index)
		}
		found = messages.Get(i)
		messages = found.Messages()
	}
	if found == nil {
		return nil, errors.New("the schema has no messages")
	}
	return found, nil
}

// ProtobufPayloadExample returns a JSON payload example populated from the descriptor's fields.
func ProtobufPayloadExample(descriptor protoreflect.MessageDescriptor) (string, error) {
	value := dynamicpb.NewMessage(descriptor)
	fillProtobufExample(value, map[protoreflect.FullName]bool{})
	encoded, err := protojson.MarshalOptions{EmitDefaultValues: true}.Marshal(value)
	if err != nil {
		return "", protobufError(err)
	}
	var compact bytes.Buffer
	err = json.Compact(&compact, encoded)
	return compact.String(), err
}
