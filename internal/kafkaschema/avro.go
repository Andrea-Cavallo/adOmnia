package kafkaschema

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"math/big"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/twmb/avro"
)

type avroWriter struct {
	out   bytes.Buffer
	named map[string]*avro.SchemaNode
}

func avroCodec(schema string, refs []reference) (codec, error) {
	var cache avro.SchemaCache
	lax := avro.WithLaxNames(nil)
	for _, ref := range refs {
		if _, err := cache.Parse(ref.schema, lax); err != nil {
			return codec{}, fmt.Errorf("reference %s: %w", ref.name, err)
		}
	}
	parsed, err := cache.Parse(schema, lax)
	if err != nil {
		return codec{}, err
	}
	root := parsed.Root()
	named := map[string]*avro.SchemaNode{}
	collectAvroNames(root, named)
	name := ""
	if root.Name != "" {
		name = avroFullName(root)
	}
	decode := func(payload message) (Result, error) {
		result := Result{Info: Info{Message: name}}
		var value any
		rest, err := parsed.Decode(payload.body, &value, avro.TaggedUnions())
		if err != nil {
			return result, fmt.Errorf("the message does not match its schema: %w", err)
		}
		if len(rest) > 0 {
			return result, fmt.Errorf("the message does not match its schema: extra bytes: %d", len(rest))
		}
		writer := avroWriter{named: named}
		if err := writer.write(root, "", value); err != nil {
			return result, err
		}
		result.JSON = writer.out.Bytes()
		return result, nil
	}
	encode := func(text, _ string) (encoded, error) {
		value, err := (&avroReader{named: named}).parse(root, text)
		if err != nil {
			return encoded{}, err
		}
		payload, err := parsed.Encode(value)
		if err != nil {
			return encoded{}, err
		}
		return encoded{payload: payload, message: name}, nil
	}
	example := func(string) (string, error) {
		writer := avroWriter{named: named}
		if err := writer.sample(root, "", map[string]bool{}); err != nil {
			return "", err
		}
		return writer.out.String(), nil
	}
	decodeAs := func(body []byte, _ string) (Result, error) { return decode(message{body: body}) }
	return codec{decode: decode, decodeAs: decodeAs, encode: encode, example: example}, nil
}

func avroFullName(node *avro.SchemaNode) string {
	if node.Namespace == "" || strings.Contains(node.Name, ".") {
		return node.Name
	}
	return node.Namespace + "." + node.Name
}

func avroNamed(node *avro.SchemaNode) bool {
	switch node.Type {
	case "record", "error", "enum", "fixed":
		return true
	}
	return false
}

func collectAvroNames(node *avro.SchemaNode, named map[string]*avro.SchemaNode) {
	if node == nil {
		return
	}
	if avroNamed(node) {
		named[avroFullName(node)] = node
	}
	for i := range node.Fields {
		collectAvroNames(&node.Fields[i].Type, named)
	}
	collectAvroNames(node.Items, named)
	collectAvroNames(node.Values, named)
	for i := range node.Branches {
		collectAvroNames(&node.Branches[i], named)
	}
}

func (w *avroWriter) resolve(node *avro.SchemaNode, namespace string) (*avro.SchemaNode, string) {
	return resolveAvro(w.named, node, namespace)
}

func resolveAvro(named map[string]*avro.SchemaNode, node *avro.SchemaNode, namespace string) (*avro.SchemaNode, string) {
	if !avroNamed(node) {
		if namespace != "" && !strings.Contains(node.Type, ".") {
			if target := named[namespace+"."+node.Type]; target != nil {
				node = target
			}
		}
		if target := named[node.Type]; target != nil {
			node = target
		}
	}
	if avroNamed(node) {
		name := avroFullName(node)
		namespace = ""
		if before, _, ok := strings.CutLast(name, "."); ok {
			namespace = before
		}
	}
	return node, namespace
}

func (w *avroWriter) string(value string) {
	encoder := json.NewEncoder(&w.out)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value)
	w.out.Truncate(w.out.Len() - 1)
}

func (w *avroWriter) write(node *avro.SchemaNode, namespace string, value any) error {
	node, namespace = w.resolve(node, namespace)
	switch node.Type {
	case "union":
		return w.writeUnion(node, namespace, value)
	case "record", "error":
		fields, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("unexpected value for record %s", node.Name)
		}
		w.out.WriteByte('{')
		for i := range node.Fields {
			if i > 0 {
				w.out.WriteByte(',')
			}
			field := &node.Fields[i]
			w.string(field.Name)
			w.out.WriteByte(':')
			if err := w.write(&field.Type, namespace, fields[field.Name]); err != nil {
				return fmt.Errorf("%s: %w", field.Name, err)
			}
		}
		w.out.WriteByte('}')
		return nil
	case "array":
		items, _ := value.([]any)
		w.out.WriteByte('[')
		for i, item := range items {
			if i > 0 {
				w.out.WriteByte(',')
			}
			if err := w.write(node.Items, namespace, item); err != nil {
				return err
			}
		}
		w.out.WriteByte(']')
		return nil
	case "map":
		entries, _ := value.(map[string]any)
		w.out.WriteByte('{')
		for i, key := range slices.Sorted(maps.Keys(entries)) {
			if i > 0 {
				w.out.WriteByte(',')
			}
			w.string(key)
			w.out.WriteByte(':')
			if err := w.write(node.Values, namespace, entries[key]); err != nil {
				return err
			}
		}
		w.out.WriteByte('}')
		return nil
	}
	return w.writeScalar(node, value)
}

func (w *avroWriter) writeUnion(node *avro.SchemaNode, namespace string, value any) error {
	if value == nil {
		w.out.WriteString("null")
		return nil
	}
	tagged, ok := value.(map[string]any)
	if !ok || len(tagged) != 1 {
		return fmt.Errorf("unexpected union value %T", value)
	}
	branches := 0
	for i := range node.Branches {
		if node.Branches[i].Type != "null" {
			branches++
		}
	}
	for tag, inner := range tagged {
		for i := range node.Branches {
			branch, _ := w.resolve(&node.Branches[i], namespace)
			if avroBranchName(branch) != tag {
				continue
			}
			if branches == 1 {
				return w.write(&node.Branches[i], namespace, inner)
			}
			w.out.WriteByte('{')
			w.string(tag)
			w.out.WriteByte(':')
			if err := w.write(&node.Branches[i], namespace, inner); err != nil {
				return err
			}
			w.out.WriteByte('}')
			return nil
		}
		return fmt.Errorf("unknown union branch %s", tag)
	}
	return nil
}

func avroBranchName(branch *avro.SchemaNode) string {
	if avroNamed(branch) {
		return avroFullName(branch)
	}
	return branch.Type
}

func (w *avroWriter) writeScalar(node *avro.SchemaNode, value any) error {
	switch v := value.(type) {
	case nil:
		w.out.WriteString("null")
	case bool:
		w.out.WriteString(strconv.FormatBool(v))
	case int32:
		w.out.WriteString(strconv.FormatInt(int64(v), 10))
	case int64:
		w.out.WriteString(strconv.FormatInt(v, 10))
	case float32:
		w.float(float64(v), 32)
	case float64:
		w.float(v, 64)
	case string:
		w.string(v)
	case []byte:
		w.string(base64.StdEncoding.EncodeToString(v))
	case *big.Rat:
		digits := node.Scale
		if node.LogicalType == "big-decimal" {
			digits, _ = v.FloatPrec()
		}
		w.string(v.FloatString(digits))
	case time.Time:
		switch {
		case node.LogicalType == "date":
			w.string(v.Format(time.DateOnly))
		case strings.HasPrefix(node.LogicalType, "local-"):
			w.string(v.Format(localTimestamp))
		default:
			w.string(v.Format(time.RFC3339Nano))
		}
	case time.Duration:
		w.string(time.Time{}.Add(v).Format(timeOfDay))
	case avro.Duration:
		fmt.Fprintf(&w.out, `{"months":%d,"days":%d,"milliseconds":%d}`, v.Months, v.Days, v.Milliseconds)
	case [16]byte:
		text := hex.EncodeToString(v[:])
		w.string(text[:8] + "-" + text[8:12] + "-" + text[12:16] + "-" + text[16:20] + "-" + text[20:])
	default:
		reflected := reflect.ValueOf(value)
		if reflected.Kind() != reflect.Array || reflected.Type().Elem().Kind() != reflect.Uint8 {
			return fmt.Errorf("unsupported Avro value %T", value)
		}
		raw := make([]byte, reflected.Len())
		reflect.Copy(reflect.ValueOf(raw), reflected)
		w.string(base64.StdEncoding.EncodeToString(raw))
	}
	return nil
}

func (w *avroWriter) float(value float64, bits int) {
	switch {
	case math.IsNaN(value):
		w.string("NaN")
	case math.IsInf(value, 1):
		w.string("Infinity")
	case math.IsInf(value, -1):
		w.string("-Infinity")
	default:
		encoded, _ := json.Marshal(value)
		if bits == 32 {
			encoded, _ = json.Marshal(float32(value))
		}
		w.out.Write(encoded)
	}
}
