package rust

import (
	"bytes"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
)

const (
	docTask    = "cargo-doc"
	docTimeout = 30 * time.Minute
)

// DocPlan builds the documentation of the package, or of every member of a workspace without a package.
func (p CargoProject) DocPlan(withDependencies bool) (lsp.InstallPlan, error) {
	arguments, name := []string{"doc"}, p.Package
	if !withDependencies {
		arguments = append(arguments, "--no-deps")
	}
	switch {
	case name == "":
		arguments, name = append(arguments, "--workspace"), "the workspace"
	case !crateName.MatchString(name):
		return lsp.InstallPlan{}, fmt.Errorf("%q is not a valid package name", name)
	default:
		arguments = append(arguments, "--package", name)
	}
	plan := p.plan(arguments)
	plan.Task, plan.Timeout = docTask, docTimeout
	plan.Title, plan.Label = "Build the documentation of "+name+"?", "Building documentation"
	plan.Note = "Cargo compiles the project in the workspace " + filepath.Dir(p.Workspace) + ", so its build.rs files and procedural macros run. It downloads the dependencies that are missing. The pages go in the target folder."
	return plan, nil
}

// generatedPage is the line that ends `cargo doc`.
var generatedPage = regexp.MustCompile(`^ *Generated (.+[\\/]index\.html)(?: and \d+ other files?)?$`)

// maxDocLine bounds the part of a line kept while its end is missing.
const maxDocLine = 64 << 10

// DocOutput finds the page that `cargo doc` reports. It reads the raw output: cargo writes a status line in
// pieces, and the console shows each piece as soon as it comes.
type DocOutput struct {
	mu    sync.Mutex
	line  []byte
	index string
}

// Tap is the run.CommandSpec.OutputTap of the command. Cargo reports on stderr.
func (o *DocOutput) Tap(stream string, data []byte) {
	if stream != "stderr" {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.line = append(o.line, data...)
	for {
		end := bytes.IndexByte(o.line, '\n')
		if end < 0 {
			break
		}
		if match := generatedPage.FindStringSubmatch(process.StripANSI(strings.TrimRight(string(o.line[:end]), "\r"))); match != nil {
			o.index = match[1]
		}
		o.line = o.line[end+1:]
	}
	if len(o.line) > maxDocLine {
		o.line = nil
	}
}

// ConsoleLine is the run.CommandSpec.ConsoleLine of a command that compiles the project, as in a Run.
func (p CargoProject) ConsoleLine() func(string) (string, bool) {
	return runConsole(workspacePaths{directory: p.Root, root: p.boundary})
}

// Index is the reported page, "" when there is none.
func (o *DocOutput) Index() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.index
}

// DocSite splits the reported page into the folder to serve and the page in it. Anything that is not
// doc/<crate>/index.html is refused: macros of the project can print lines too.
func DocSite(index string) (root, page string, err error) {
	if index == "" {
		return "", "", fmt.Errorf("cargo did not report the page it built: look in the doc folder of target")
	}
	crate := filepath.Dir(index)
	root = filepath.Dir(crate)
	if !filepath.IsAbs(index) || filepath.Base(index) != "index.html" || filepath.Base(root) != "doc" || !crateName.MatchString(strings.TrimLeft(filepath.Base(crate), "_")) {
		return "", "", fmt.Errorf("%q is not a documentation page of Cargo", index)
	}
	if !hasFile(index) {
		return "", "", fmt.Errorf("%s is not there any more: build the documentation again", index)
	}
	return root, path.Join(filepath.Base(crate), "index.html"), nil
}
