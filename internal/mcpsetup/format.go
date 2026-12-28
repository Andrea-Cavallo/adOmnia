package mcpsetup

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
)

// serverName is the entry adOmnia adds; an entry that already runs adOmnia keeps its own name.
const serverName = "adomnia"

// entry is one MCP server as written in a configuration file.
type entry struct {
	name    string
	text    string
	command []string
}

// runsAdomnia recognizes the server whatever the user called it, so it is never configured twice.
func (e entry) runsAdomnia() bool {
	if strings.EqualFold(e.name, serverName) {
		return true
	}
	if len(e.command) < 2 {
		return false
	}
	program := strings.ToLower(path.Base(strings.ReplaceAll(e.command[0], `\`, "/")))
	return strings.HasPrefix(program, "adomnia") && slices.Contains(e.command[1:], "mcp")
}

// format edits one kind of configuration file. Everything outside the entry keeps its exact bytes.
type format interface {
	// list returns the configured servers.
	list(data []byte) ([]entry, error)
	// build writes the entry that runs server, keeping the other settings of previous (empty when new).
	build(name, previous string, server []string) (string, error)
	// put adds or replaces an entry; an empty text removes it.
	put(data []byte, name, text string) ([]byte, error)
}

// find returns the entry that runs adOmnia and the names of further ones, which the user may remove.
func find(servers []entry) (current entry, others []string) {
	for _, server := range servers {
		switch {
		case !server.runsAdomnia():
		case current.name == "":
			current = server
		case server.name == serverName:
			others, current = append(others, current.name), server
		default:
			others = append(others, server.name)
		}
	}
	return current, others
}

// jsonFormat is a JSON file with the servers in an object; the first container present is used, or the
// last one is created.
type jsonFormat struct {
	containers [][]string
	entry      func(fields map[string]any, server []string)
}

func plainEntry(fields map[string]any, server []string) {
	fields["command"], fields["args"] = server[0], server[1:]
}

func standardEntry(fields map[string]any, server []string) {
	fields["type"] = "stdio"
	plainEntry(fields, server)
}

func openCodeEntry(fields map[string]any, server []string) {
	fields["type"], fields["command"], fields["enabled"] = "local", server, true
}

type span struct{ start, end int }

type member struct {
	name       string
	key, value span
}

// members reads the object at place without copying it.
func members(data []byte, place span) ([]member, error) {
	decoder := jsontext.NewDecoder(bytes.NewReader(data[place.start:place.end]))
	if token, err := decoder.ReadToken(); err != nil {
		return nil, err
	} else if token.Kind() != jsontext.KindBeginObject {
		return nil, errors.New("an object was expected")
	}
	read := func() (span, jsontext.Value, error) {
		value, err := decoder.ReadValue()
		end := place.start + int(decoder.InputOffset())
		return span{end - len(value), end}, value, err
	}
	var found []member
	for decoder.PeekKind() != jsontext.KindEndObject {
		key, text, err := read()
		if err != nil {
			return nil, err
		}
		var name string
		if err := json.Unmarshal(text, &name); err != nil {
			return nil, err
		}
		value, _, err := read()
		if err != nil {
			return nil, err
		}
		found = append(found, member{name, key, value})
	}
	_, err := decoder.ReadToken()
	return found, err
}

// document returns the data to edit and the place of its root object.
func document(data []byte) ([]byte, span, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		data = []byte("{}\n")
	}
	if !jsontext.Value(data).IsValid() {
		return nil, span{}, errors.New("the file has comments or is not valid JSON, so adOmnia does not edit it")
	}
	start := len(data) - len(bytes.TrimLeft(data, " \t\r\n"))
	if data[start] != '{' {
		return nil, span{}, errors.New("the file is not a JSON object")
	}
	return data, span{start, bytes.LastIndexByte(data, '}') + 1}, nil
}

func lookup(data []byte, root span, keys []string) (span, bool, error) {
	place := root
	for _, key := range keys {
		found, err := members(data, place)
		if err != nil {
			return span{}, false, err
		}
		index := slices.IndexFunc(found, func(item member) bool { return item.name == key })
		if index < 0 || data[found[index].value.start] != '{' {
			return span{}, false, nil
		}
		place = found[index].value
	}
	return place, true, nil
}

// container finds where the servers are, or the keys to create.
func (f jsonFormat) container(data []byte, root span) (place span, keys []string, found bool, err error) {
	for _, keys = range f.containers {
		if place, found, err = lookup(data, root, keys); err != nil || found {
			return place, keys, found, err
		}
	}
	return root, keys, false, nil
}

func (f jsonFormat) list(data []byte) ([]entry, error) {
	data, root, err := document(data)
	if err != nil {
		return nil, err
	}
	place, _, found, err := f.container(data, root)
	if err != nil || !found {
		return nil, err
	}
	items, err := members(data, place)
	if err != nil {
		return nil, err
	}
	servers := make([]entry, 0, len(items))
	for _, item := range items {
		text := string(data[item.value.start:item.value.end])
		servers = append(servers, entry{name: item.name, text: text, command: jsonCommand(text)})
	}
	return servers, nil
}

// jsonCommand reads both shapes: command with args, or command as a list.
func jsonCommand(text string) []string {
	var fields struct {
		Command any      `json:"command"`
		Args    []string `json:"args"`
	}
	if json.Unmarshal([]byte(text), &fields) != nil {
		return nil
	}
	switch command := fields.Command.(type) {
	case string:
		return append([]string{command}, fields.Args...)
	case []any:
		var words []string
		for _, word := range command {
			words = append(words, fmt.Sprint(word))
		}
		return words
	}
	return nil
}

func (f jsonFormat) build(_, previous string, server []string) (string, error) {
	fields := map[string]any{}
	if previous != "" {
		if err := json.Unmarshal([]byte(previous), &fields); err != nil {
			return "", err
		}
		if slices.Equal(jsonCommand(previous), server) && fields["enabled"] != false && fields["disabled"] != true {
			return previous, nil
		}
		delete(fields, "disabled")
	}
	f.entry(fields, server)
	text, err := json.Marshal(fields, json.Deterministic(true), jsontext.WithIndent("  "))
	return string(text), err
}

func (f jsonFormat) put(data []byte, name, text string) ([]byte, error) {
	data, root, err := document(data)
	if err != nil {
		return nil, err
	}
	place, keys, found, err := f.container(data, root)
	if err != nil {
		return nil, err
	}
	if !found {
		if text == "" {
			return data, nil
		}
		if len(keys) != 1 {
			return nil, errors.New("the server list is not where adOmnia expects it")
		}
		items, err := members(data, root)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(items, func(item member) bool { return item.name == keys[0] }) {
			return nil, fmt.Errorf("%q is not an object", keys[0])
		}
		return insert(data, root, items, keys[0], "{\n  "+quote(name)+": "+indent(text, "  ")+"\n}", ""), nil
	}
	items, err := members(data, place)
	if err != nil {
		return nil, err
	}
	index := slices.IndexFunc(items, func(item member) bool { return item.name == name })
	margin := lineMargin(data, place.end-1)
	switch {
	case index < 0 && text == "":
		return data, nil
	case index < 0:
		return insert(data, place, items, name, text, margin), nil
	case text != "":
		value := items[index].value
		return slices.Concat(data[:value.start], []byte(indent(text, lineMargin(data, items[index].key.start))), data[value.end:]), nil
	case len(items) == 1:
		return slices.Concat(data[:place.start], []byte("{}"), data[place.end:]), nil
	case index == 0:
		return slices.Concat(data[:items[0].key.start], data[items[1].key.start:]), nil
	default:
		return slices.Concat(data[:items[index-1].value.end], data[items[index].value.end:]), nil
	}
}

// insert appends a member to the object at place, whose closing brace is indented by margin.
func insert(data []byte, place span, items []member, name, text, margin string) []byte {
	inner := margin + "  "
	if len(items) == 0 {
		body := "{\n" + inner + quote(name) + ": " + indent(text, inner) + "\n" + margin + "}"
		return slices.Concat(data[:place.start], []byte(body), data[place.end:])
	}
	inner = lineMargin(data, items[0].key.start)
	last := items[len(items)-1].value.end
	return slices.Concat(data[:last], []byte(",\n"+inner+quote(name)+": "+indent(text, inner)), data[last:])
}

func quote(name string) string {
	text, err := jsontext.AppendQuote(nil, name)
	if err != nil {
		return `""` // unreachable: names come from a parsed file or are the constant
	}
	return string(text)
}

func indent(text, margin string) string { return strings.ReplaceAll(text, "\n", "\n"+margin) }

// lineMargin is the white space the line of offset starts with.
func lineMargin(data []byte, offset int) string {
	line := data[bytes.LastIndexByte(data[:offset], '\n')+1 : offset]
	return string(line[:len(line)-len(bytes.TrimLeft(line, " \t"))])
}
