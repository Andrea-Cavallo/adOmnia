package blood

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/workspace"
)

const (
	// referencesTimeout is long: the first question after an edit makes the compiler read the whole workspace.
	referencesTimeout    = 30 * time.Second
	referencesErrorLimit = 1_200
)

var errUnsavedBlood = errors.New("Save your Blood files first: references are read from disk.")

// bloodReferences answers Find Usages for `blood lsp`, which offers none, with `blood show --callers`.
type bloodReferences struct {
	binary, unit string
	index        *index
	limit        time.Duration // referencesTimeout when zero
}

// callerHit is CallerHit in compiler/drive/read/query.blood: a definition that uses the target, not the place of
// the use. Line is one-based and may be that of its doc comment.
type callerHit struct {
	Name string `json:"name"`
	File string `json:"file"`
	Line int    `json:"line"`
}

// callersAnswer holds every shape of the answer: CallersJson for one name and CallersManyJson for a list, both in
// compiler/drive/read/query.blood; ErrorJson in compiler/diag/render/render.blood for a name that is not found; and
// V2Report, built in compiler/drive/qv2/evidence.blood, for code that does not compile.
type callersAnswer struct {
	callersReport
	OK          *bool           `json:"ok"`
	Message     string          `json:"message"`
	Diagnostics []string        `json:"diagnostics"`
	Items       []callersReport `json:"items"`
	Missing     []string        `json:"missing"`
}

type callersReport struct {
	Target  string      `json:"target"`
	Count   int         `json:"count"`
	Callers []callerHit `json:"callers"`
}

// find lists the uses of what is under the cursor, its declaration included.
func (r *bloodReferences) find(ctx context.Context, request lsp.ReferencesRequest) ([]lsp.Location, error) {
	if request.UnsavedFiles {
		return nil, errUnsavedBlood
	}
	offset, err := lsp.OffsetForPosition(request.Text, request.Position)
	if err != nil {
		return nil, err
	}
	here := readSource(request.Text)
	target, err := r.index.targetAt(ctx, here, offset, request.Path)
	if err != nil {
		return nil, err
	}
	if target.local != nil {
		return locationsAt(request.Path, request.Text, target.local), nil
	}
	root := cmp.Or(manifestRoot(r.unit), realPath(r.unit))
	report, err := r.callers(ctx, root, target)
	if err != nil {
		return nil, err
	}
	return r.index.usages(ctx, root, target, report)
}

// callers runs `blood show --callers` on the definition.
func (r *bloodReferences) callers(ctx context.Context, root string, target usageTarget) (callersReport, error) {
	query := process.Query{Binary: r.binary, Directory: r.unit, Timeout: cmp.Or(r.limit, referencesTimeout)}
	output, stderr, err := query.Output(ctx, "--json", "show", "--callers", "--kind", "all", "--", target.selector(root))
	if ctx.Err() != nil {
		return callersReport{}, ctx.Err()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return callersReport{}, fmt.Errorf("the Blood compiler did not answer in %s", query.Timeout)
	}
	report, err := parseCallers(output, stderr, err)
	if err != nil {
		return callersReport{}, err
	}
	// The compiler also answers for the only public name that ends like this one: k2_show_pick in
	// compiler/drive/read/show.blood.
	if withoutEscapes(report.Target) != withoutEscapes(target.name) {
		return callersReport{}, fmt.Errorf("Blood has no definition named `%s`: the closest is `%s`", target.name, report.Target)
	}
	return report, nil
}

// withoutEscapes removes the mark of the escaped parts of a name, as normalize_raw_ident_path does in
// compiler/drive/text.blood: shop.r#test is shop.test.
func withoutEscapes(name string) string { return strings.ReplaceAll("."+name, ".r#", ".")[1:] }

// parseCallers returns the report of one name, or what the compiler says. Anything else is an error, never an
// empty list: "no usages" must be true.
func parseCallers(output, stderr []byte, failure error) (callersReport, error) {
	var answer callersAnswer
	if json.Unmarshal(bytes.TrimSpace(output), &answer) != nil {
		answer = callersAnswer{}
	}
	refused := answer.OK != nil && !*answer.OK
	if message := answer.problem(); message != "" && (refused || failure != nil) {
		return callersReport{}, errors.New(process.CleanToolError([]byte(message), referencesErrorLimit))
	}
	if failure != nil {
		return callersReport{}, fmt.Errorf("the Blood compiler failed: %w", commandError(failure, append(output, stderr...)))
	}
	report := answer.callersReport
	if len(answer.Items) == 1 {
		report = answer.Items[0]
	}
	if refused || report.Target == "" || report.Callers == nil || report.Count != len(report.Callers) {
		return callersReport{}, fmt.Errorf("unexpected output of `blood show --callers`: %q", process.CleanToolError(output, toolchainErrorLimit))
	}
	return report, nil
}

func (a callersAnswer) problem() string {
	if len(a.Missing) > 0 {
		return "Blood has no definition named " + strings.Join(a.Missing, ", ")
	}
	return cmp.Or(a.Message, strings.Join(a.Diagnostics, "\n"))
}

// usages turns the definitions of the report into the places where they use the target. The declaration is there
// also when it is outside the project, where the editor opens it as an external file.
func (x *index) usages(ctx context.Context, root string, target usageTarget, report callersReport) ([]lsp.Location, error) {
	files := savedFiles{}
	found := []lsp.Location{}
	if target.file != "" {
		if file := x.savedFile(ctx, files, target.file); file != nil {
			found = append(found, locationsAt(target.file, file.names.here.text, file.declaration(target.name))...)
		}
	}
	project := realPath(x.projectRoot)
	for _, hit := range report.Callers {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		path := x.hitFile(root, project, hit.File)
		if path == "" {
			continue // std, a downloaded package or another folder: not in this project
		}
		if file := x.savedFile(ctx, files, path); file != nil {
			found = append(found, locationsAt(path, file.names.here.text, file.uses(hit, target.name))...)
		}
	}
	return found, ctx.Err()
}

// hitFile is the path in the project of a file named by the compiler, "" when it is not there. Paths are those of
// K2Def in compiler/drive/read/model.blood: relative to the folder of the workspace (or of the package), and
// absolute in the package cache (read_display_path). A `\` is read as a separator everywhere.
func (x *index) hitFile(root, projectRoot, name string) string {
	path := filepath.FromSlash(strings.ReplaceAll(name, `\`, "/"))
	if !isBloodSource(path) {
		return ""
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	resolved, err := filepath.EvalSymlinks(path) // a link may lead out of the project
	if err != nil {
		return ""
	}
	relative := project.RelativeWithin(projectRoot, resolved)
	if relative == "" {
		return ""
	}
	return filepath.Join(x.projectRoot, filepath.FromSlash(relative))
}

// realPath resolves the links of a path, as the compiler does with its folder.
func realPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

// savedFile is a file as the compiler read it, with the names seen from it.
type savedFile struct {
	names       *lookup
	definitions []definition
}

// savedFiles keeps the files of an answer, each read once; nil for one that cannot be read.
type savedFiles map[string]*savedFile

func (x *index) savedFile(ctx context.Context, files savedFiles, path string) *savedFile {
	file, ok := files[path]
	if !ok {
		if text, _, _, err := workspace.ReadTextFile(path); err == nil {
			names := x.lookupAt(ctx, readSource(text), 0, lsp.CompletionRequest{Path: path, Text: text})
			file = &savedFile{names: names, definitions: names.files[0].definitions}
		}
		files[path] = file
	}
	return file
}

// declaration is where the file declares name, with the uses in the definition itself: the compiler does not
// report those.
func (f *savedFile) declaration(name string) []span {
	at := slices.IndexFunc(f.definitions, func(item definition) bool { return item.Name == name })
	if at < 0 {
		return nil
	}
	return append(f.names.usesIn(f.definitions[at], name), f.names.here.nameSpan(f.definitions[at]))
}

// uses are the places where the definition of the hit uses target, or its name when the text does not show any.
func (f *savedFile) uses(hit callerHit, target string) []span {
	at := slices.IndexFunc(f.definitions, func(item definition) bool {
		if hit.Line > 0 {
			return item.EndLine >= hit.Line-1 // the doc comment belongs to no item, and comes before its own
		}
		return item.Name == hit.Name
	})
	if at < 0 {
		return []span{f.names.here.lineSpan(hit.Line)}
	}
	if found := f.names.usesIn(f.definitions[at], target); len(found) > 0 {
		return found
	}
	return []span{f.names.here.nameSpan(f.definitions[at])}
}

// lineSpan is the text of a one-based line, the nearest one when the file does not have it.
func (s source) lineSpan(line int) span {
	start := 0
	for range line - 1 {
		next := strings.IndexByte(s.text[start:], '\n')
		if next < 0 {
			break
		}
		start += next + 1
	}
	text, _, _ := strings.Cut(s.text[start:], "\n")
	if line < 1 {
		return span{}
	}
	start += len(text) - len(strings.TrimLeft(text, " \t"))
	return span{start, start + len(strings.TrimSpace(text))}
}

// locationsAt converts the spans of a file, in the order of the text and without repetitions.
func locationsAt(path, text string, spans []span) []lsp.Location {
	slices.SortFunc(spans, func(a, b span) int { return cmp.Compare(a.start, b.start) })
	spans = slices.Compact(spans)
	locations := make([]lsp.Location, len(spans))
	uri := lsp.FileURI(path)
	for i, item := range spans {
		locations[i] = lsp.Location{URI: uri, Range: lsp.Range{Start: lsp.PositionAt(text, item.start), End: lsp.PositionAt(text, item.end)}}
	}
	return locations
}
