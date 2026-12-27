package kafkaschema

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const (
	maxImportParents = 12
	maxSiblingFiles  = 500
)

// File is an Avro or Protobuf schema loaded from a local file.
type File struct {
	info Info
	codec
}

// SchemaFileType returns AVRO for .avsc files, PROTOBUF for .proto files, and an empty string otherwise.
func SchemaFileType(name string) string {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(name))) {
	case ".avsc":
		return "AVRO"
	case ".proto":
		return "PROTOBUF"
	}
	return ""
}

// OpenSchemaFile loads an .avsc or .proto file and resolves imports within bounded local searches.
func OpenSchemaFile(ctx context.Context, name string) (*File, error) {
	kind := SchemaFileType(name)
	if kind == "" {
		return nil, errors.New("choose an .avsc or .proto file")
	}
	source, err := readSchemaFile(name)
	if err != nil {
		return nil, err
	}
	file := &File{info: Info{Type: kind, File: filepath.Base(name)}}
	if kind == "AVRO" {
		var refs []reference
		if refs, err = siblingAvroTypes(name, source); err == nil {
			file.codec, err = avroCodec(source, refs)
		}
	} else {
		file.codec, err = compileProtobuf(ctx, protoFiles(filepath.Dir(name)), filepath.Base(name))
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(name), err)
	}
	return file, nil
}

func readSchemaFile(name string) (string, error) {
	info, err := os.Stat(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("the schema file %s does not exist", filepath.Base(name))
		}
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSchemaBytes {
		return "", fmt.Errorf("%s must be a regular file under 4 MiB", filepath.Base(name))
	}
	data, err := os.ReadFile(name)
	return string(data), err
}

func protoFiles(dir string) func(string) (io.ReadCloser, error) {
	return func(name string) (io.ReadCloser, error) {
		if source, ok := bundledProtos[name]; ok {
			return io.NopCloser(strings.NewReader(source)), nil
		}
		if path.IsAbs(name) || !filepath.IsLocal(filepath.FromSlash(name)) || path.Ext(name) != ".proto" {
			return nil, os.ErrNotExist
		}
		root := dir
		for range maxImportParents {
			candidate := filepath.Join(root, filepath.FromSlash(name))
			if _, err := os.Stat(candidate); err == nil {
				source, err := readSchemaFile(candidate)
				if err != nil {
					return nil, err
				}
				return io.NopCloser(strings.NewReader(source)), nil
			}
			parent := filepath.Dir(root)
			if parent == root {
				break
			}
			root = parent
		}
		return nil, os.ErrNotExist
	}
}

type avroNames struct {
	defined map[string]bool
	used    map[string]bool
}

func avroTypeNames(source string) (avroNames, error) {
	names := avroNames{defined: map[string]bool{}, used: map[string]bool{}}
	var schema any
	if err := json.Unmarshal([]byte(source), &schema); err != nil {
		return names, err
	}
	names.walk(schema, "")
	return names, nil
}

func qualified(name, namespace string) string {
	if namespace == "" || strings.Contains(name, ".") {
		return name
	}
	return namespace + "." + name
}

func (n avroNames) walk(node any, namespace string) {
	switch value := node.(type) {
	case string:
		switch value {
		case "null", "boolean", "int", "long", "float", "double", "bytes", "string":
		default:
			n.used[qualified(value, namespace)] = true
		}
	case []any:
		for _, branch := range value {
			n.walk(branch, namespace)
		}
	case map[string]any:
		kind, simple := value["type"].(string)
		if !simple {
			n.walk(value["type"], namespace)
			return
		}
		switch kind {
		case "record", "error", "enum", "fixed":
			if own, ok := value["namespace"].(string); ok {
				namespace = own
			}
			name, _ := value["name"].(string)
			name = qualified(name, namespace)
			n.defined[name] = true
			if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
				namespace = name[:dot]
			}
			fields, _ := value["fields"].([]any)
			for _, field := range fields {
				if object, ok := field.(map[string]any); ok {
					n.walk(object["type"], namespace)
				}
			}
		case "array":
			n.walk(value["items"], namespace)
		case "map":
			n.walk(value["values"], namespace)
		default:
			n.walk(kind, namespace)
		}
	}
}

func (n avroNames) missing() []string {
	var out []string
	for name := range n.used {
		if !n.defined[name] {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func siblingAvroTypes(name, source string) ([]reference, error) {
	root, err := avroTypeNames(source)
	if err != nil {
		return nil, err
	}
	if len(root.missing()) == 0 {
		return nil, nil
	}
	entries, err := os.ReadDir(filepath.Dir(name))
	if err != nil {
		return nil, err
	}
	var matches []string
	for _, entry := range entries {
		if SchemaFileType(entry.Name()) == "AVRO" {
			matches = append(matches, filepath.Join(filepath.Dir(name), entry.Name()))
		}
	}
	if len(matches) > maxSiblingFiles {
		return nil, fmt.Errorf("the folder has more than %d .avsc files to search for %s", maxSiblingFiles, root.missing()[0])
	}
	type sibling struct {
		file   string
		source string
		names  avroNames
	}
	owners := map[string]*sibling{}
	for _, match := range matches {
		if filepath.Base(match) == filepath.Base(name) {
			continue
		}
		text, err := readSchemaFile(match)
		if err != nil {
			continue
		}
		names, err := avroTypeNames(text)
		if err != nil {
			continue
		}
		found := &sibling{file: filepath.Base(match), source: text, names: names}
		for defined := range names.defined {
			owners[defined] = found
		}
	}
	var refs []reference
	state := map[*sibling]int{}
	var visit func(names avroNames) error
	visit = func(names avroNames) error {
		for _, missing := range names.missing() {
			owner := owners[missing]
			if owner == nil {
				return fmt.Errorf("type %s is not defined in this file or in another .avsc file next to it", missing)
			}
			if state[owner] == 2 {
				continue
			}
			if state[owner] == 1 {
				return fmt.Errorf("%s refers back to itself through other files", owner.file)
			}
			state[owner] = 1
			if err := visit(owner.names); err != nil {
				return err
			}
			state[owner] = 2
			refs = append(refs, reference{name: owner.file, schema: owner.source})
		}
		return nil
	}
	return refs, visit(root)
}

func (f *File) message(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" && f.topLevel > 1 {
		return "", fmt.Errorf("%s has several message types; choose %s", f.info.File, strings.Join(f.messages, " or "))
	}
	return name, nil
}

// ValidateSchema reports whether the selected local schema message can produce an example.
func (f *File) ValidateSchema(messageName string) error {
	name, err := f.message(messageName)
	if err == nil {
		_, err = f.example(name)
	}
	return err
}

func (f *File) named(result Result, err error) (Result, error) {
	info := f.info
	info.Message = result.Info.Message
	result.Info = info
	return result, err
}

// DecodePayload decodes bare or Confluent-framed data with the file schema.
func (f *File) DecodePayload(data []byte, messageName string) (Result, error) {
	name, err := f.message(messageName)
	if err != nil {
		return f.named(Result{}, err)
	}
	if _, framed := ConfluentSchemaID(data); framed {
		body := data[5:]
		if f.info.Type == "PROTOBUF" {
			if _, body, err = confluent.DecodeIndex(body, 32); err != nil {
				return f.named(Result{}, errors.New("the message has no valid Protobuf message index"))
			}
			return f.named(f.decodeAs(body, name))
		}
		if result, err := f.decodeAs(body, name); err == nil {
			return f.named(result, nil)
		}
	}
	return f.named(f.decodeAs(data, name))
}

// EncodePayload validates text and returns an unframed Avro or Protobuf payload.
func (f *File) EncodePayload(text, messageName string) ([]byte, error) {
	name, err := f.message(messageName)
	if err != nil {
		return nil, err
	}
	value, err := f.encode(text, name)
	if err != nil {
		return nil, fmt.Errorf("does not match %s: %w", f.info.File, err)
	}
	return value.payload, nil
}

// DescribeSchema returns local schema metadata and an example for the selected message.
func (f *File) DescribeSchema(messageName string) (Details, error) {
	details := Details{Type: f.info.Type, Versions: []int{}, Messages: f.messages}
	name, err := f.message(messageName)
	if err != nil {
		return details, nil
	}
	details.Example, err = f.example(name)
	return details, err
}
