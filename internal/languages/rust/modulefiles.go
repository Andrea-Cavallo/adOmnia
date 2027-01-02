package rust

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
)

// moduleFiles are the files that some targets may compile. It can hold more files than they do, never fewer as far as
// the text of the code shows.
type moduleFiles struct {
	all   bool
	paths map[string]bool
}

func (f moduleFiles) has(path string) bool { return f.all || f.paths[path] }

// reachModules follows the modules from the root files of targets through sources. The compiler did not read these
// targets, so only their text can tell.
func reachModules(roots, sources []string) moduleFiles {
	reached := moduleFiles{paths: map[string]bool{}}
	queue := slices.Clone(roots)
	for ; len(queue) > 0; queue = queue[1:] {
		path := queue[0]
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			path = resolved
		}
		if reached.paths[path] {
			continue
		}
		reached.paths[path] = true
		content, err := readLimited(path, maxManifestBytes)
		if err != nil {
			return moduleFiles{all: true}
		}
		named := readModuleNames(string(content))
		if named.unknown {
			return moduleFiles{all: true}
		}
		for _, source := range sources {
			if named.mayMean(source, filepath.Dir(path)) {
				queue = append(queue, source)
			}
		}
	}
	return reached
}

// moduleNames are the names, in one file, that can lead to other files.
type moduleNames struct {
	// modules are in lower case: some file systems ignore it.
	modules map[string]bool
	// files are the last parts of the texts that end with .rs, as in #[path] and include!.
	files map[string]bool
	// unknown is true when the text does not name the file it includes.
	unknown bool
}

// mayMean is true for a module in directory or below it, and for a named file in any folder.
func (n moduleNames) mayMean(source, directory string) bool {
	base := strings.ToLower(filepath.Base(source))
	if n.files[base] {
		return true
	}
	name := strings.TrimSuffix(base, rustExtension)
	if base == "mod.rs" {
		name = strings.ToLower(filepath.Base(filepath.Dir(source)))
	}
	return n.modules[name] && project.EnsureWithin(directory, source) == nil
}

func readModuleNames(content string) moduleNames {
	names := moduleNames{modules: map[string]bool{}, files: map[string]bool{}}
	depth, macroAt := 0, -1 // macroAt is the end of a macro call outside any block: it can declare modules
	for offset := 0; offset < len(content); {
		if next := skipText(content, offset); next > offset {
			names.addFile(content[offset:next])
			offset = next
			continue
		}
		word := identifierAt(content[offset:])
		if word == "" {
			depth += bracketStep(content[offset])
			offset++
			continue
		}
		after := offset + len(word)
		switch {
		case word == "mod":
			names.addModule(content[after:])
		case strings.HasPrefix(strings.TrimLeft(content[after:], " \t\r\n"), "!"):
			call := content[after:itemEnd(content, after)]
			includesUnnamed := word == "include" && !strings.Contains(call, rustExtension+`"`)
			wholeFolder := word == "dir" && strings.Contains(content, "automod") // automod::dir! declares every file of a folder
			names.unknown = names.unknown || includesUnnamed || wholeFolder
			if depth == 0 {
				macroAt = after + len(call)
			}
		case offset < macroAt:
			names.modules[strings.ToLower(word)] = true
		}
		offset = after
	}
	return names
}

func bracketStep(character byte) int {
	switch character {
	case '(', '[', '{':
		return 1
	case ')', ']', '}':
		return -1
	}
	return 0
}

// addModule reads what follows the word mod: a name and a semicolon, when the module is in another file.
func (n moduleNames) addModule(text string) {
	text = strings.TrimPrefix(strings.TrimSpace(text), "r#")
	name := identifierAt(text)
	if name != "" && strings.HasPrefix(strings.TrimSpace(text[len(name):]), ";") {
		n.modules[strings.ToLower(name)] = true
	}
}

func (n moduleNames) addFile(text string) {
	text = strings.ToLower(strings.TrimRight(text, `"#`))
	if strings.HasSuffix(text, rustExtension) {
		n.files[text[strings.LastIndexAny(text, `/\"`)+1:]] = true
	}
}

// identifierAt returns the word at the start of a text, "" when there is none.
func identifierAt(text string) string {
	end := 0
	for end < len(text) {
		character, size := utf8.DecodeRuneInString(text[end:])
		if character != '_' && !unicode.IsLetter(character) && !unicode.IsDigit(character) {
			break
		}
		end += size
	}
	return text[:end]
}
