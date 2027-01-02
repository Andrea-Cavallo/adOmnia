package blood

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/systemtool"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

// Package is a dependency of a Blood package, with its source in the package cache.
type Package struct {
	Name, Version string
	Direct        bool
	Toolchain     bool   // std: the signatures and the guide shipped with the compiler
	Directory     string // empty when the source is not on this machine
	Note          string
}

var (
	bloodLocked   = regexp.MustCompile(`(?s)LockedDep\s*\{(.*?)\n\s*\}`)
	bloodField    = regexp.MustCompile(`(?m)^\s*(name|version|hash):\s*"([^"]*)"`)
	bloodDeclared = regexp.MustCompile(`(?m)^[^/\n]*\bDep\s*\{\s*name:\s*"([^"]+)"`)
	bloodHash     = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Packages reads package.lock and package.blood; no process is started.
func Packages(root string) []Package {
	declared := map[string]bool{}
	manifest, _ := os.ReadFile(filepath.Join(root, packageManifest)) // no manifest: nothing is declared
	for _, match := range bloodDeclared.FindAllSubmatch(manifest, -1) {
		declared[string(match[1])] = true
	}
	lock, _ := os.ReadFile(filepath.Join(root, "package.lock")) // no lock yet: only the declared names are listed
	packages := []Package{}
	for _, block := range bloodLocked.FindAllSubmatch(lock, -1) {
		fields := map[string]string{}
		for _, field := range bloodField.FindAllSubmatch(block[1], -1) {
			fields[string(field[1])] = string(field[2])
		}
		item := Package{Name: fields["name"], Version: fields["version"], Direct: declared[fields["name"]]}
		if item.Name == "" {
			continue
		}
		delete(declared, item.Name)
		hash := strings.TrimPrefix(fields["hash"], "blake3:")
		if directory := filepath.Join(bloodPackageCache(), hash); bloodHash.MatchString(hash) && isDirectory(directory) {
			item.Directory = directory
		} else {
			item.Note = "not downloaded: run `blood pkg fetch`"
		}
		packages = append(packages, item)
	}
	for name := range declared {
		packages = append(packages, Package{Name: name, Direct: true, Note: "not in package.lock: run `blood pkg lock`"})
	}
	if directory := guideForProject(root); directory != "" {
		version, _ := os.ReadFile(filepath.Join(directory, ".version")) // informative only
		packages = append(packages, Package{Name: "std", Version: strings.TrimSpace(string(version)), Toolchain: true, Directory: directory})
	}
	return packages
}

func isDirectory(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// bloodPackageCache is $BLOOD_PKG_CACHE or the default of `blood guide packages`.
func bloodPackageCache() string {
	if directory := os.Getenv("BLOOD_PKG_CACHE"); directory != "" {
		return directory
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(os.Getenv("LOCALAPPDATA"), "blood", "cache", "v1", "pkgs")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".cache", "blood", "v1", "pkgs")
}

// bloodGuideDirectory holds std.sig, pkg.sig and the language reference of the compiler on PATH.
func bloodGuideDirectory() string {
	binary, err := systemtool.LookPath("blood")
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(binary); err == nil {
		binary = resolved
	}
	folder := filepath.Dir(binary)
	return cmp.Or(guideIn(folder), guideIn(filepath.Dir(folder)))
}

// guideIn is the guide of the toolchain installed in folder: share/skill in the packages for Linux and macOS
// (tools/install/install.sh), share/blood/skill in those for Windows (tools/install/install.ps1).
func guideIn(folder string) string {
	for _, guide := range []string{filepath.Join(folder, "share", "skill"), filepath.Join(folder, "share", "blood", "skill")} {
		if isFile(filepath.Join(guide, "std.sig")) || isFile(filepath.Join(guide, "SKILL.md")) {
			return guide // /usr/share/skill can belong to another program
		}
	}
	return ""
}

// guideForProject is the guide of the version that the project in directory chooses, when that version is
// installed, or else of the compiler on PATH.
func guideForProject(directory string) string {
	if _, version := ProjectPin(directory); version != "" {
		if root := toolchainRoot(); root != "" {
			if guide := guideIn(filepath.Join(root, "toolchains", "v"+version)); guide != "" {
				return guide
			}
		}
	}
	return bloodGuideDirectory()
}

// toolchainRoot is where Blood keeps its versions: toolchain_root_dir in
// compiler/drive_core/toolchain/dispatch.blood.
func toolchainRoot() string {
	if runtime.GOOS == "windows" {
		folder := os.Getenv("LOCALAPPDATA")
		if folder == "" {
			return ""
		}
		return filepath.Join(folder, "Blood")
	}
	home := os.Getenv("HOME")
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".blood")
}

// bloodDefinitions answers what `blood lsp` leaves empty: the standard library, which is compiled into the
// toolchain (`blood show` prints its source), and @derive, which is part of the language.
type bloodDefinitions struct {
	// project is the folder whose manifest chooses the version of the guide.
	binary, project, folder string
	mu                      sync.Mutex
	known                   map[string]string // symbol → file, "" when the toolchain has no such definition
}

const bloodShowTimeout = 10 * time.Second

func newBloodDefinitions(binary, project string) *bloodDefinitions {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	// Under the virtual documents folder, which the editor already opens read-only.
	return &bloodDefinitions{binary: binary, project: project, folder: filepath.Join(base, "adomnia", "virtual", "blood"), known: map[string]string{}}
}

var bloodStdRoots = regexp.MustCompile(`^(std|cli|bind|ws)\.`)

func (d *bloodDefinitions) find(ctx context.Context, text string, position lsp.Position) []lsp.Location {
	symbol, attribute := bloodSymbolAt(text, position)
	if symbol == "" {
		return nil
	}
	if attribute && symbol == "derive" {
		return bloodDeriveReference(d.project)
	}
	candidates := []string{}
	if bloodStdRoots.MatchString(symbol) {
		candidates = append(candidates, symbol)
	} else if symbol[0] >= 'A' && symbol[0] <= 'Z' {
		candidates = append(candidates, "std."+symbol) // the prelude: Eq, Show, Option, Vec…
	}
	for _, name := range candidates {
		if file := d.source(ctx, name); file != "" {
			return []lsp.Location{{URI: lsp.FileURI(file), Range: bloodDeclarationRange(file)}}
		}
	}
	return nil
}

// prepare writes the empty package `blood show` needs: it refuses to run outside one.
func (d *bloodDefinitions) prepare() error {
	if err := os.MkdirAll(filepath.Join(d.folder, "src"), 0o755); err != nil {
		return err
	}
	manifest := "Package {\n    name: \"adomnia_std\"\n    version: \"0.1.0\"\n    src: \"src\"\n}\n"
	if err := os.WriteFile(filepath.Join(d.folder, packageManifest), []byte(manifest), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(d.folder, "src", "main.blood"), []byte("namespace adomnia_std\n"), 0o644)
}

// source writes the definition printed by `blood show` to a file, once per symbol.
func (d *bloodDefinitions) source(ctx context.Context, name string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if file, ok := d.known[name]; ok {
		return file
	}
	if err := d.prepare(); err != nil {
		log.Printf("[blood] could not prepare the folder of the std sources: %v", err)
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, bloodShowTimeout)
	defer cancel()
	command := procutil.CommandContext(ctx, d.binary, "--json", "show", name)
	command.Dir = d.folder // not the project: only the standard library answers, and nothing is written there
	process.Configure(command, false)
	output, _ := command.Output() // a missing symbol exits with an error and still prints its JSON
	var shown struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
		Text  string `json:"text"`
	}
	if json.Unmarshal(bytes.TrimSpace(output), &shown) != nil {
		return "" // cancelled or failed: ask again next time
	}
	if !shown.OK {
		if shown.Error == "not_found" {
			d.known[name] = ""
		}
		return ""
	}
	file := filepath.Join(d.folder, name+".blood")
	if os.WriteFile(file, []byte(shown.Text+"\n"), 0o644) != nil {
		return ""
	}
	d.known[name] = file
	return file
}

// bloodSymbolAt is the dotted name up to the word at the position (`std.Json` on Json, `std` on std), and
// whether it is an attribute (`@derive`).
func bloodSymbolAt(text string, position lsp.Position) (symbol string, attribute bool) {
	offset, err := lsp.OffsetForPosition(text, position)
	if err != nil {
		return "", false
	}
	word := func(index int) bool {
		c := text[index]
		return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
	}
	start, end := offset, offset
	for end < len(text) && word(end) {
		end++
	}
	for start > 0 && (word(start-1) || text[start-1] == '.') {
		start--
	}
	return strings.Trim(text[start:end], "."), start > 0 && text[start-1] == '@'
}

var bloodDeclaration = regexp.MustCompile(`(?m)^(?:@\w+ |pub |priv |copy |linear )*(?:trait|struct|enum|fn|type|const|service|layer)\s+(?:\w+\.)*(\w+)`)

func bloodDeclarationRange(file string) lsp.Range {
	content, _ := os.ReadFile(file) // just written; an empty range opens the first line
	match := bloodDeclaration.FindSubmatchIndex(content)
	if match == nil {
		return lsp.Range{}
	}
	return bloodLineRange(content, match[2], match[3])
}

func bloodLineRange(content []byte, start, end int) lsp.Range {
	line := bytes.Count(content[:start], []byte("\n"))
	column := start - (bytes.LastIndexByte(content[:start], '\n') + 1)
	return lsp.Range{Start: lsp.Position{Line: line, Character: column}, End: lsp.Position{Line: line, Character: column + end - start}}
}

// bloodDeriveReference is the paragraph of the language reference that lists what @derive accepts.
func bloodDeriveReference(project string) []lsp.Location {
	file := filepath.Join(guideForProject(project), "references", "language.md")
	content, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	start := bytes.Index(content, []byte("\n`@derive(")) + 1
	if start == 0 {
		return nil
	}
	return []lsp.Location{{URI: lsp.FileURI(file), Range: bloodLineRange(content, start+1, start+len("`@derive"))}}
}
