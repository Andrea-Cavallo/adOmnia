package mcpsetup

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// tomlFormat edits the [mcp_servers.<name>] tables of Codex.
// ponytail: it reads lines, not TOML; servers written inline or with dotted keys are refused and left to
// the manual instructions. A TOML library is the way out if more clients use the format.
type tomlFormat struct{}

var (
	tomlHeader  = regexp.MustCompile(`^\s*\[mcp_servers\.(?:"([^"]+)"|'([^']+)'|([A-Za-z0-9_-]+))\]\s*(?:#.*)?$`)
	tomlTable   = regexp.MustCompile(`^\s*\[`)
	tomlInline  = regexp.MustCompile(`(?m)^\s*mcp_servers\s*[.=]|^\s*\[mcp_servers\]`)
	tomlSetting = regexp.MustCompile(`^\s*(command|args|enabled)\s*=(.*)$`)
	tomlString  = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"|'([^']*)'`)
	tomlName    = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	tomlEscapes = strings.NewReplacer(`\\`, `\`, `\"`, `"`)
)

// tomlTableAt is one server table: lines[start:end], its header first.
type tomlTableAt struct {
	name       string
	start, end int
}

func tomlLines(data []byte) ([]string, []tomlTableAt, error) {
	text := string(data)
	if tomlInline.MatchString(text) {
		return nil, nil, errors.New("the MCP servers are not written as [mcp_servers.<name>] tables, so adOmnia does not edit the file")
	}
	lines := strings.SplitAfter(text, "\n")
	var tables []tomlTableAt
	open, multiline := -1, ""
	for index, line := range lines {
		if multiline != "" {
			if strings.Count(line, multiline)%2 == 1 {
				multiline = ""
			}
			continue
		}
		for _, mark := range []string{`"""`, `'''`} {
			if strings.Count(line, mark)%2 == 1 {
				multiline = mark
			}
		}
		if !isTableHeader(line) {
			continue
		}
		if open >= 0 {
			tables[open].end, open = index, -1
		}
		if match := tomlHeader.FindStringSubmatch(strings.TrimRight(line, "\r\n")); match != nil {
			tables = append(tables, tomlTableAt{name: match[1] + match[2] + match[3], start: index, end: len(lines)})
			open = len(tables) - 1
		}
	}
	return lines, tables, nil
}

// isTableHeader tells a header from the lines of a list spread over several lines.
func isTableHeader(line string) bool {
	line = strings.TrimSpace(line)
	return tomlTable.MatchString(line) && !strings.HasSuffix(line, ",") && !strings.ContainsAny(strings.Trim(line, "[]"), ",[]{}=") || tomlHeader.MatchString(line)
}

func (tomlFormat) list(data []byte) ([]entry, error) {
	lines, tables, err := tomlLines(data)
	if err != nil {
		return nil, err
	}
	servers := make([]entry, 0, len(tables))
	for _, table := range tables {
		text := strings.Join(lines[table.start:table.end], "")
		settings, _ := splitTOML(text)
		servers = append(servers, entry{name: table.name, text: text, command: append(tomlStrings(settings["command"]), tomlStrings(settings["args"])...)})
	}
	return servers, nil
}

func tomlStrings(text string) []string {
	var words []string
	for _, match := range tomlString.FindAllStringSubmatch(text, -1) {
		if match[2] != "" {
			words = append(words, match[2])
			continue
		}
		words = append(words, tomlEscapes.Replace(match[1]))
	}
	return words
}

// splitTOML separates the settings adOmnia writes from the other lines of a table, header excluded.
func splitTOML(text string) (settings map[string]string, rest []string) {
	settings = map[string]string{}
	lines := strings.SplitAfter(text, "\n")
	for index := 1; index < len(lines); index++ {
		match := tomlSetting.FindStringSubmatch(strings.TrimRight(lines[index], "\r\n"))
		if match == nil {
			rest = append(rest, lines[index])
			continue
		}
		value := match[2]
		for strings.HasPrefix(strings.TrimSpace(value), "[") && !strings.Contains(value, "]") && index+1 < len(lines) {
			index++
			value += lines[index]
		}
		settings[match[1]] = strings.TrimSpace(value)
	}
	return settings, rest
}

func (tomlFormat) build(name, previous string, server []string) (string, error) {
	var rest []string
	if previous != "" {
		var settings map[string]string
		settings, rest = splitTOML(previous)
		if slices.Equal(append(tomlStrings(settings["command"]), tomlStrings(settings["args"])...), server) && !strings.HasPrefix(settings["enabled"], "false") {
			return previous, nil
		}
	}
	if !tomlName.MatchString(name) {
		name = tomlQuote(name)
	}
	quoted := make([]string, 0, len(server))
	for _, word := range server {
		if strings.ContainsAny(word, "\r\n\t\x00") {
			return "", fmt.Errorf("the path %q cannot be written in the file", word)
		}
		quoted = append(quoted, tomlQuote(word))
	}
	text := fmt.Sprintf("[mcp_servers.%s]\ncommand = %s\nargs = [%s]\n%s", name, quoted[0], strings.Join(quoted[1:], ", "), strings.Join(rest, ""))
	return text, nil
}

func tomlQuote(word string) string {
	if !strings.Contains(word, "'") {
		return "'" + word + "'"
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(word) + `"`
}

func (tomlFormat) put(data []byte, name, text string) ([]byte, error) {
	lines, tables, err := tomlLines(data)
	if err != nil {
		return nil, err
	}
	index := slices.IndexFunc(tables, func(table tomlTableAt) bool { return table.name == name })
	if index >= 0 {
		table := tables[index]
		return []byte(strings.Join(lines[:table.start], "") + text + strings.Join(lines[table.end:], "")), nil
	}
	if text == "" {
		return data, nil
	}
	before := string(data)
	if before != "" && !strings.HasSuffix(before, "\n") {
		before += "\n"
	}
	if before != "" && !strings.HasSuffix(strings.ReplaceAll(before, "\r", ""), "\n\n") {
		before += "\n"
	}
	return []byte(before + text), nil
}
