package rust

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lint"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
)

const (
	buildScriptKind = "custom-build"
	levelError      = "error"
)

// compilerErrorCode is the code of an error of the language. The other codes are names of lints, which a project
// can deny: their suggestions are still valid.
var compilerErrorCode = regexp.MustCompile(`^E\d{4}$`)

// clippyReport is what one run says about the packages it was asked to check.
type clippyReport struct {
	suggestions map[string]*suggestion
	targets     map[string]*targetReport
	// leftOut are the names of the packages that do not compile, or whose dependencies do not.
	leftOut []string
	// unchecked describes the targets of the other packages that Cargo did not compile.
	unchecked []string
	// incomplete are the root files of every target without a full report.
	incomplete []string
}

// targetReport is one target of a package. Cargo compiles most of them twice: without their tests and with them.
type targetReport struct {
	compilations []compilation
	// plain and tests are how many compilations of each kind are still missing after a failed build.
	plain, tests int
	broken, lint bool
}

// compilation is one successful run of the compiler.
type compilation struct {
	tests bool
	// files are nil when the compiler did not say which files it read.
	files map[string]bool
}

// suggestion is one change that Clippy proposes: all its edits, or none.
type suggestion struct {
	edits     []suggestedEdit
	fromMacro bool
	// reports counts the compilations that suggest it: each one says it once.
	reports int
	targets map[string]bool
}

type suggestedEdit struct {
	path string
	span cargoSpan
}

func (e suggestedEdit) overlaps(other suggestedEdit) bool {
	a, b := e.span, other.span
	same := a.ByteStart == b.ByteStart && a.ByteEnd == b.ByteEnd
	return e.path == other.path && (same || (a.ByteStart < b.ByteEnd && b.ByteStart < a.ByteEnd))
}

func (e suggestedEdit) overlapsAny(others []suggestedEdit) bool {
	return slices.ContainsFunc(others, e.overlaps)
}

func (e suggestedEdit) key() string {
	return fmt.Sprintf("%q %09d %09d %q", e.path, e.span.ByteStart, e.span.ByteEnd, *e.span.Replacement)
}

func (s suggestion) editKey() string {
	keys := make([]string, 0, len(s.edits))
	for _, edit := range s.edits {
		keys = append(keys, edit.key())
	}
	slices.Sort(keys)
	return strings.Join(keys, "\n")
}

func compareSuggestions(a, b suggestion) int { return strings.Compare(a.editKey(), b.editKey()) }

// compilations counts the runs that compile the code of a suggestion, and so have to agree with it: an import that
// the library does not use can be needed by its tests. onlyInTests is for code that the other runs do not see.
func (r clippyReport) compilations(suggestion suggestion, onlyInTests bool) int {
	count := 0
	for id, target := range r.targets {
		reporter := suggestion.targets[id]
		for _, compiled := range target.compilations {
			if (compiled.tests || !onlyInTests) && compiled.reads(suggestion, reporter) {
				count++
			}
		}
		if reporter {
			count += target.tests
			if !onlyInTests {
				count += target.plain
			}
		}
	}
	return count
}

func (c compilation) reads(suggestion suggestion, reporter bool) bool {
	if c.files == nil {
		return reporter
	}
	return slices.ContainsFunc(suggestion.edits, func(edit suggestedEdit) bool { return c.files[edit.path] })
}

// reportReader collects the messages of a run.
type reportReader struct {
	run      clippyRun
	packages map[string]metadataPackage
	report   clippyReport
	resolved map[string]string
	finished bool
	success  bool
	// explained is true when the compiler reported an error of a package.
	explained bool
}

func (r clippyRun) readReport(output lint.Output) (clippyReport, error) {
	reader := reportReader{
		run: r, packages: map[string]metadataPackage{}, resolved: map[string]string{},
		report: clippyReport{suggestions: map[string]*suggestion{}, targets: map[string]*targetReport{}},
	}
	for _, member := range r.metadata.Packages {
		if r.wholeWorkspace() || project.SamePath(filepath.Dir(member.ManifestPath), r.directory) {
			reader.packages[member.ID] = member
		}
	}
	for line := range bytes.Lines(output.Stdout) {
		var message cargoDiagnostic
		if json.Unmarshal(line, &message) == nil { // a procedural macro can print too
			reader.read(message)
		}
	}
	if !reader.finished && output.ExitCode != 0 {
		return clippyReport{}, cargoFailure(output.Stderr)
	}
	if !reader.finished {
		return clippyReport{}, fmt.Errorf("unexpected output of `cargo clippy`: %s", process.CleanToolError(output.Stdout, 0))
	}
	reader.findGaps()
	if len(reader.report.leftOut) == len(reader.packages) && !reader.success && !reader.explained {
		return clippyReport{}, cargoFailure(output.Stderr)
	}
	return reader.report, nil
}

func (r *reportReader) read(message cargoDiagnostic) {
	if message.Reason == "build-finished" {
		r.finished, r.success = true, message.Success
		return
	}
	// The other packages are dependencies: their tests are not compiled here, and each opened one has its own run.
	if _, asked := r.packages[message.PackageID]; !asked {
		return
	}
	switch message.Reason {
	case "compiler-artifact":
		target := r.target(message)
		target.compilations = append(target.compilations, compilation{tests: message.Profile.Test, files: r.filesOf(message.Filenames)})
	case "compiler-message":
		r.readError(message)
		r.readSuggestion(message)
	}
}

func targetKey(packageID string, target cargoTarget) string {
	return strings.Join(append([]string{packageID, target.Name}, target.Kind...), " ")
}

func (r *reportReader) target(message cargoDiagnostic) *targetReport {
	key := targetKey(message.PackageID, message.Target)
	target, known := r.report.targets[key]
	if !known {
		target = &targetReport{}
		r.report.targets[key] = target
	}
	return target
}

func (r *reportReader) readError(message cargoDiagnostic) {
	target := r.target(message)
	if !strings.HasPrefix(message.Message.Level, levelError) {
		return
	}
	r.explained = true
	code := message.Message.Code
	switch {
	case code != nil && !compilerErrorCode.MatchString(code.Code):
		target.lint = true
	case code != nil || len(message.Message.Spans) > 0 || !target.lint: // denied lints end with an error without a place
		target.broken = true
	}
}

func (r *reportReader) readSuggestion(message cargoDiagnostic) {
	found := suggestion{}
	for _, child := range message.Message.Children {
		edits, fromMacro := r.edits(child)
		// A second proposal for the same code is an alternative.
		if slices.ContainsFunc(edits, func(edit suggestedEdit) bool { return edit.overlapsAny(found.edits) }) {
			continue
		}
		found.edits, found.fromMacro = append(found.edits, edits...), found.fromMacro || fromMacro
	}
	if len(found.edits) == 0 {
		return
	}
	code := ""
	if message.Message.Code != nil {
		code = message.Message.Code.Code
	}
	key := strings.Join([]string{code, message.Message.Message, found.editKey()}, "\n")
	known, reported := r.report.suggestions[key]
	if !reported {
		known = &suggestion{edits: found.edits, fromMacro: found.fromMacro, targets: map[string]bool{}}
		r.report.suggestions[key] = known
	}
	known.reports++
	known.targets[targetKey(message.PackageID, message.Target)] = true
}

// edits returns the changes of a proposal, none when the compiler does not vouch for all of them or when two of
// them change the same code.
func (r *reportReader) edits(child cargoChild) (edits []suggestedEdit, fromMacro bool) {
	for _, span := range child.Spans {
		if span.Replacement == nil {
			continue
		}
		edit := suggestedEdit{path: r.resolve(span.path(r.run.workspace)), span: span}
		if span.Applicability != machineApplicable || edit.overlapsAny(edits) {
			return nil, false
		}
		edits, fromMacro = append(edits, edit), fromMacro || span.Expansion != nil
	}
	return edits, fromMacro
}

// resolve gives one name to a file that two targets reach in different ways.
func (r *reportReader) resolve(path string) string {
	resolved, known := r.resolved[path]
	if !known {
		var err error
		if resolved, err = filepath.EvalSymlinks(path); err != nil {
			resolved = path
		}
		r.resolved[path] = resolved
	}
	return resolved
}

// filesOf reads the sources of a compilation from the file that the compiler writes beside its output.
func (r *reportReader) filesOf(outputs []string) map[string]bool {
	for _, output := range outputs {
		for _, path := range dependencyFiles(output) {
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			files := map[string]bool{}
			for _, source := range parseDependencyFile(string(data)) {
				files[r.resolve(cargoSpan{FileName: source}.path(r.run.workspace))] = true
			}
			return files
		}
	}
	return nil
}

// dependencyFiles are the possible names beside an output such as libdemo-1a2b.rmeta or demo-1a2b.exe.
func dependencyFiles(output string) []string {
	directory, name := filepath.Split(output)
	name = strings.TrimSuffix(name, filepath.Ext(name)) + ".d"
	return []string{filepath.Join(directory, strings.TrimPrefix(name, "lib")), filepath.Join(directory, name)}
}

// parseDependencyFile returns the files of a Makefile rule list, where each one also has an empty rule of its own.
func parseDependencyFile(text string) []string {
	var files []string
	for line := range strings.Lines(text) {
		if file, isRule := strings.CutSuffix(strings.TrimRight(line, "\r\n"), ":"); isRule && !strings.HasPrefix(file, "#") {
			files = append(files, strings.ReplaceAll(file, `\ `, " "))
		}
	}
	return files
}

// findGaps names what Cargo did not compile, and drops the suggestions for the packages that fail: the report about
// them is not complete.
func (r *reportReader) findGaps() {
	dropped := map[string]bool{}
	for _, id := range slices.Sorted(maps.Keys(r.packages)) {
		gaps := r.gapsOf(r.packages[id])
		r.report.incomplete = append(r.report.incomplete, gaps.files...)
		if r.success || (gaps.checked && !gaps.broken) {
			r.report.unchecked = append(r.report.unchecked, gaps.unchecked...)
			continue
		}
		r.report.leftOut = append(r.report.leftOut, r.packages[id].Name)
		for _, described := range r.packages[id].Targets {
			dropped[targetKey(id, described.cargoTarget)] = true
		}
	}
	maps.DeleteFunc(r.report.suggestions, func(_ string, suggestion *suggestion) bool {
		return slices.ContainsFunc(slices.Collect(maps.Keys(suggestion.targets)), func(key string) bool { return dropped[key] })
	})
}

// packageGaps is what is missing from the report of a package. checked is true when a target that is not its build
// script has one.
type packageGaps struct {
	checked, broken  bool
	unchecked, files []string
}

func (r *reportReader) gapsOf(member metadataPackage) packageGaps {
	gaps := packageGaps{}
	for _, described := range member.Targets {
		target, reported := r.report.targets[targetKey(member.ID, described.cargoTarget)]
		if !reported {
			gaps.unchecked = append(gaps.unchecked, fmt.Sprintf("%s (%s of %s)", described.Name, strings.Join(described.Kind, ", "), member.Name))
			gaps.files = append(gaps.files, described.SourcePath)
			continue
		}
		gaps.checked = gaps.checked || !slices.Contains(described.Kind, buildScriptKind)
		if target.broken {
			gaps.broken = true
			gaps.files = append(gaps.files, described.SourcePath)
		}
		if !r.success {
			target.countMissing(described)
		}
	}
	return gaps
}

// countMissing counts the compilations that a denied lint stopped.
func (t *targetReport) countMissing(described metadataTarget) {
	onlyTests := slices.Contains(described.Kind, "test") || slices.Contains(described.Kind, "bench")
	if !onlyTests {
		t.plain = 1
	}
	if onlyTests || described.Test {
		t.tests = 1
	}
	for _, compiled := range t.compilations {
		if compiled.tests {
			t.tests = 0
		} else {
			t.plain = 0
		}
	}
}
