package kafkaschema

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/twmb/avro"
)

const (
	localTimestamp = "2006-01-02T15:04:05.999999999"
	timeOfDay      = "15:04:05.999999999"
)

type avroReader struct {
	named map[string]*avro.SchemaNode
}

func (r *avroReader) parse(root *avro.SchemaNode, text string) (any, error) {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var value any
	err := decoder.Decode(&value)
	if err == nil {
		if _, extra := decoder.Token(); extra != io.EOF {
			err = errors.New("unexpected text after the JSON value")
		}
	}
	if root.Type == "string" {
		if _, ok := value.(string); !ok || err != nil {
			return text, nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf("the message must be valid JSON: %w", err)
	}
	return r.read(root, "", "", value)
}

func at(path, problem string, args ...any) error {
	problem = fmt.Sprintf(problem, args...)
	if path == "" {
		return errors.New(problem)
	}
	return errors.New(path + ": " + problem)
}

func jsonKind(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case bool:
		return "a boolean"
	case string:
		return "a string"
	case json.Number:
		return "a number"
	case []any:
		return "an array"
	}
	return "an object"
}

func (r *avroReader) read(node *avro.SchemaNode, namespace, path string, value any) (any, error) {
	node, namespace = resolveAvro(r.named, node, namespace)
	switch node.Type {
	case "union":
		return r.readUnion(node, namespace, path, value)
	case "record", "error":
		object, ok := value.(map[string]any)
		if !ok {
			return nil, at(path, "expected an object for %s, got %s", node.Name, jsonKind(value))
		}
		return r.readRecord(node, namespace, path, object)
	case "array":
		items, ok := value.([]any)
		if !ok {
			return nil, at(path, "expected an array, got %s", jsonKind(value))
		}
		out := make([]any, len(items))
		for i, item := range items {
			read, err := r.read(node.Items, namespace, fmt.Sprintf("%s[%d]", path, i), item)
			if err != nil {
				return nil, err
			}
			out[i] = read
		}
		return out, nil
	case "map":
		object, ok := value.(map[string]any)
		if !ok {
			return nil, at(path, "expected an object, got %s", jsonKind(value))
		}
		out := make(map[string]any, len(object))
		for key, item := range object {
			read, err := r.read(node.Values, namespace, join(path, key), item)
			if err != nil {
				return nil, err
			}
			out[key] = read
		}
		return out, nil
	}
	return readAvroScalar(node, path, value)
}

func join(path, field string) string {
	if path == "" {
		return field
	}
	return path + "." + field
}

func (r *avroReader) readRecord(node *avro.SchemaNode, namespace, path string, object map[string]any) (any, error) {
	out := make(map[string]any, len(object))
	for i := range node.Fields {
		field := &node.Fields[i]
		value, ok := object[field.Name]
		if !ok {
			if field.HasDefault {
				continue
			}
			return nil, at(join(path, field.Name), "this field is required")
		}
		read, err := r.read(&field.Type, namespace, join(path, field.Name), value)
		if err != nil {
			return nil, err
		}
		out[field.Name] = read
	}
	for name := range object {
		if !slices.ContainsFunc(node.Fields, func(f avro.SchemaField) bool { return f.Name == name }) {
			return nil, at(join(path, name), "%s has no such field", node.Name)
		}
	}
	return out, nil
}

func (r *avroReader) readUnion(node *avro.SchemaNode, namespace, path string, value any) (any, error) {
	var names []string
	var branches []*avro.SchemaNode
	nullable := false
	for i := range node.Branches {
		branch, _ := resolveAvro(r.named, &node.Branches[i], namespace)
		if branch.Type == "null" {
			nullable = true
			continue
		}
		names = append(names, avroBranchName(branch))
		branches = append(branches, &node.Branches[i])
	}
	if value == nil {
		if nullable {
			return nil, nil
		}
		return nil, at(path, "null is not allowed; expected %s", strings.Join(names, " or "))
	}
	if object, ok := value.(map[string]any); ok && len(object) == 1 {
		for tag, inner := range object {
			if i := slices.Index(names, tag); i >= 0 {
				read, err := r.read(branches[i], namespace, path, inner)
				if err == nil {
					return map[string]any{tag: read}, nil
				}
				if len(branches) > 1 {
					return nil, err
				}
			}
		}
	}
	var matched []int
	var read any
	var problem error
	for i, branch := range branches {
		candidate, err := r.read(branch, namespace, path, value)
		if err != nil {
			problem = err
			continue
		}
		matched, read = append(matched, i), candidate
	}
	switch {
	case len(matched) == 1:
		return map[string]any{names[matched[0]]: read}, nil
	case len(matched) > 1:
		return nil, at(path, "the value fits several types; name one, such as {%q: …}", names[matched[0]])
	case len(branches) == 1:
		return nil, problem
	}
	return nil, at(path, "expected %s, such as {%q: …}", strings.Join(names, " or "), names[0])
}

func readAvroScalar(node *avro.SchemaNode, path string, value any) (any, error) {
	logical := ""
	if node.OkLogicalType() {
		logical = node.LogicalType
	}
	text, isText := value.(string)
	number, isNumber := value.(json.Number)
	wrong := func(expected string) (any, error) {
		return nil, at(path, "expected %s, got %s", expected, jsonKind(value))
	}
	switch logical {
	case "decimal", "big-decimal":
		return readAvroDecimal(node, logical, path, value)
	case "date", "timestamp-millis", "timestamp-micros", "timestamp-nanos", "local-timestamp-millis", "local-timestamp-micros", "local-timestamp-nanos", "time-millis", "time-micros":
		if isText {
			return readAvroTime(logical, path, text)
		}
		if !isNumber {
			return wrong("a date or time")
		}
	case "duration":
		return readAvroDuration(path, value)
	case "uuid":
		if !isText {
			return wrong("a UUID")
		}
		return text, nil
	}
	switch node.Type {
	case "null":
		if value != nil {
			return wrong("null")
		}
		return nil, nil
	case "boolean":
		if flag, ok := value.(bool); ok {
			return flag, nil
		}
		return wrong("a boolean")
	case "int", "long":
		if !isNumber {
			return wrong("a whole number")
		}
		bits := 64
		if node.Type == "int" {
			bits = 32
		}
		parsed, err := strconv.ParseInt(number.String(), 10, bits)
		if err != nil {
			return nil, at(path, "%s is not a whole number that fits %s", number, node.Type)
		}
		return parsed, nil
	case "float", "double":
		if isText {
			switch text {
			case "NaN":
				return math.NaN(), nil
			case "Infinity":
				return math.Inf(1), nil
			case "-Infinity":
				return math.Inf(-1), nil
			}
		}
		if !isNumber {
			return wrong("a number")
		}
		parsed, err := number.Float64()
		if err != nil {
			return nil, at(path, "%s does not fit %s", number, node.Type)
		}
		return parsed, nil
	case "string":
		if !isText {
			return wrong("a string")
		}
		return text, nil
	case "enum":
		if !isText {
			return wrong("one of " + strings.Join(node.Symbols, ", "))
		}
		if !slices.Contains(node.Symbols, text) {
			return nil, at(path, "%q is not one of %s", text, strings.Join(node.Symbols, ", "))
		}
		return text, nil
	case "bytes", "fixed":
		if !isText {
			return wrong("a base64 string")
		}
		raw, err := base64.StdEncoding.DecodeString(text)
		if err != nil {
			return nil, at(path, "expected a base64 string")
		}
		if node.Type == "fixed" && len(raw) != node.Size {
			return nil, at(path, "expected %d bytes, got %d", node.Size, len(raw))
		}
		return raw, nil
	}
	return nil, at(path, "unsupported Avro type %s", node.Type)
}

func readAvroDecimal(node *avro.SchemaNode, logical, path string, value any) (any, error) {
	text, isText := value.(string)
	number, isNumber := value.(json.Number)
	if isNumber {
		text = number.String()
	} else if !isText {
		return nil, at(path, "expected a decimal number, got %s", jsonKind(value))
	}
	decimal, ok := new(big.Rat).SetString(text)
	if !ok || strings.Contains(text, "/") || len(text) > 400 {
		return nil, at(path, "%q is not a decimal number", text)
	}
	if logical == "decimal" {
		if digits, exact := decimal.FloatPrec(); !exact || digits > node.Scale {
			return nil, at(path, "%s has more than %d decimal places", text, node.Scale)
		}
	}
	return decimal, nil
}

func readAvroDuration(path string, value any) (any, error) {
	object, ok := value.(map[string]any)
	if !ok {
		return nil, at(path, `expected {"months": 0, "days": 0, "milliseconds": 0}, got %s`, jsonKind(value))
	}
	var duration avro.Duration
	parts := map[string]*uint32{"months": &duration.Months, "days": &duration.Days, "milliseconds": &duration.Milliseconds}
	for name, part := range object {
		target := parts[name]
		parsed, err := strconv.ParseUint(fmt.Sprint(part), 10, 32)
		if target == nil || err != nil {
			return nil, at(join(path, name), "expected months, days and milliseconds as whole numbers")
		}
		*target = uint32(parsed)
	}
	return duration, nil
}

func readAvroTime(logical, path, text string) (any, error) {
	unit := time.Millisecond
	switch {
	case strings.HasSuffix(logical, "-micros"):
		unit = time.Microsecond
	case strings.HasSuffix(logical, "-nanos"):
		unit = time.Nanosecond
	}
	layout, example := time.RFC3339Nano, "2026-01-31T12:30:00Z"
	switch {
	case logical == "date":
		layout, example = time.DateOnly, "2026-01-31"
	case strings.HasPrefix(logical, "time-"):
		layout, example = timeOfDay, "12:30:00"
	case strings.HasPrefix(logical, "local-"):
		layout, example = localTimestamp, "2026-01-31T12:30:00"
	}
	parsed, err := time.Parse(layout, text)
	if err != nil {
		return nil, at(path, "expected a value such as %q, got %q", example, text)
	}
	if parsed.Nanosecond()%int(unit) != 0 {
		return nil, at(path, "%q is more precise than %s", text, logical)
	}
	if strings.HasPrefix(logical, "time-") {
		return parsed.Sub(time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, time.UTC)), nil
	}
	return parsed, nil
}

func (w *avroWriter) sample(node *avro.SchemaNode, namespace string, open map[string]bool) error {
	node, namespace = w.resolve(node, namespace)
	switch node.Type {
	case "union":
		return w.sampleUnion(node, namespace, open)
	case "record", "error":
		name := avroFullName(node)
		if open[name] {
			return fmt.Errorf("%s contains itself", name)
		}
		open[name] = true
		defer delete(open, name)
		w.out.WriteByte('{')
		for i := range node.Fields {
			if i > 0 {
				w.out.WriteByte(',')
			}
			field := &node.Fields[i]
			w.string(field.Name)
			w.out.WriteByte(':')
			if field.HasDefault && field.Default == nil {
				w.out.WriteString("null")
				continue
			}
			if err := w.sample(&field.Type, namespace, open); err != nil {
				return err
			}
		}
		w.out.WriteByte('}')
		return nil
	case "array", "map":
		element, start, end := node.Items, "[", "]"
		if node.Type == "map" {
			element, start, end = node.Values, `{"key":`, "}"
		}
		length := w.out.Len()
		w.out.WriteString(start)
		if err := w.sample(element, namespace, open); err != nil {
			w.out.Truncate(length)
			w.out.WriteString(start[:1] + end)
			return nil
		}
		w.out.WriteString(end)
		return nil
	}
	return w.writeScalar(node, avroSample(node))
}

func (w *avroWriter) sampleUnion(node *avro.SchemaNode, namespace string, open map[string]bool) error {
	length := w.out.Len()
	branches, nullable := 0, false
	for i := range node.Branches {
		if node.Branches[i].Type == "null" {
			nullable = true
		} else {
			branches++
		}
	}
	var problem error
	for i := range node.Branches {
		branch, _ := w.resolve(&node.Branches[i], namespace)
		if branch.Type == "null" {
			continue
		}
		if branches > 1 {
			w.out.WriteByte('{')
			w.string(avroBranchName(branch))
			w.out.WriteByte(':')
		}
		if problem = w.sample(&node.Branches[i], namespace, open); problem == nil {
			if branches > 1 {
				w.out.WriteByte('}')
			}
			return nil
		}
		w.out.Truncate(length)
	}
	if nullable {
		w.out.WriteString("null")
		return nil
	}
	return problem
}

func avroSample(node *avro.SchemaNode) any {
	if node.OkLogicalType() {
		switch logical := node.LogicalType; {
		case logical == "decimal" || logical == "big-decimal":
			return new(big.Rat)
		case logical == "date" || strings.Contains(logical, "timestamp-"):
			return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		case strings.HasPrefix(logical, "time-"):
			return time.Duration(0)
		case logical == "uuid":
			return [16]byte{}
		case logical == "duration":
			return avro.Duration{}
		}
	}
	switch node.Type {
	case "boolean":
		return false
	case "int", "long", "float", "double":
		return int32(0)
	case "string":
		return ""
	case "bytes":
		return []byte{}
	case "fixed":
		return make([]byte, node.Size)
	case "enum":
		if len(node.Symbols) > 0 {
			return node.Symbols[0]
		}
	}
	return nil
}
