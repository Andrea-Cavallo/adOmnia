package golang

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/fileio"
	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
)

type ModuleRename struct {
	Files   []string `json:"files"`
	Digest  string   `json:"digest"`
	Imports int      `json:"imports"`
}

type moduleEdit struct {
	path          string
	before, after []byte
	mode          fs.FileMode
}

type moduleRenamePlan struct {
	old, next string
	protected map[string]bool
	edits     []moduleEdit
	imports   int
}

// An empty digest requests a preview. Recompute the same plan on approval so
// the renderer never supplies file contents or a list of paths to write.
func RenameModule(root, dir, old, next, digest string) (ModuleRename, error) {
	var result ModuleRename
	if err := module.CheckImportPath(next); err != nil {
		return result, err
	}
	if domain, _, _ := strings.Cut(next, "/"); strings.Contains(domain, ".") {
		if err := module.CheckPath(next); err != nil {
			return result, err
		}
	}
	if old == "" || old == next {
		return result, errors.New("choose a different module path")
	}
	p := moduleRenamePlan{old: old, next: next, protected: map[string]bool{}}
	var sources []string
	found := false
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			if path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "vendor" || d.Name() == "node_modules" || d.Name() == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		switch d.Name() {
		case "go.mod", "go.work":
			selected := d.Name() == "go.mod" && filepath.Dir(path) == dir
			if selected {
				found = true
			}
			if err := p.manifest(path, selected); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		default:
			if strings.HasSuffix(path, ".go") {
				sources = append(sources, path)
			}
		}
		return nil
	})
	if err != nil {
		return result, err
	}
	if !found {
		return result, errors.New("selected go.mod is missing or excluded")
	}
	for _, path := range sources {
		if err := p.source(path); err != nil {
			return result, fmt.Errorf("%s: %w", path, err)
		}
	}
	h := sha256.New()
	for _, e := range p.edits {
		rel, err := filepath.Rel(root, e.path)
		if err != nil {
			return result, err
		}
		result.Files = append(result.Files, filepath.ToSlash(rel))
		fmt.Fprintf(h, "%q:%x:%x\n", rel, sha256.Sum256(e.before), sha256.Sum256(e.after))
	}
	result.Imports = p.imports
	result.Digest = fmt.Sprintf("%x", h.Sum(nil))
	if digest == "" {
		return result, nil
	}
	if digest != result.Digest {
		return result, errors.New("files changed since preview, review the rename again")
	}
	return result, applyModuleEdits(p.edits)
}

func (p *moduleRenamePlan) rewrite(path string) string {
	if path != p.old && !strings.HasPrefix(path, p.old+"/") {
		return path
	}
	for nested := range p.protected {
		if path == nested || strings.HasPrefix(path, nested+"/") {
			return path
		}
	}
	return p.next + path[len(p.old):]
}

func (p *moduleRenamePlan) add(path string, before, after []byte) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0222 == 0 {
		return fmt.Errorf("cannot edit %s", path)
	}
	p.edits = append(p.edits, moduleEdit{path, before, after, info.Mode().Perm()})
	return nil
}

func (p *moduleRenamePlan) source(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Contains(data, []byte(p.old)) && !bytes.Contains(data, []byte("\\")) {
		return nil
	}
	set := token.NewFileSet()
	f, err := parser.ParseFile(set, path, data, parser.ImportsOnly|parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	var output bytes.Buffer
	last := 0
	for _, imp := range f.Imports {
		value, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return err
		}
		updated := p.rewrite(value)
		if updated == value {
			continue
		}
		start := set.PositionFor(imp.Path.Pos(), false).Offset
		end := set.PositionFor(imp.Path.End(), false).Offset
		output.Write(data[last:start])
		output.WriteByte(data[start])
		output.WriteString(updated)
		output.WriteByte(data[start])
		last = end
		p.imports++
	}
	if last == 0 {
		return nil
	}
	output.Write(data[last:])
	return p.add(path, data, output.Bytes())
}

var modToken = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|[^\s]+`)

// Use the parser's byte spans to preserve comments, whitespace and CRLF.
func (p *moduleRenamePlan) manifest(path string, selected bool) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	work := filepath.Base(path) == "go.work"
	var syntax *modfile.FileSyntax
	if work {
		f, err := modfile.ParseWork(path, data, nil)
		if err != nil {
			return err
		}
		syntax = f.Syntax
	} else {
		f, err := modfile.Parse(path, data, nil)
		if err != nil {
			return err
		}
		if f.Module == nil {
			return errors.New("missing module directive")
		}
		name := f.Module.Mod.Path
		if selected && name != p.old {
			return errors.New("module changed on disk, refresh go.mod")
		}
		if !selected && (name == p.old || name == p.next) {
			return fmt.Errorf("module path already used by %s", name)
		}
		if !selected && strings.HasPrefix(name, p.old+"/") {
			p.protected[name] = true
		}
		for _, req := range f.Require {
			if req.Mod.Path == p.next {
				return fmt.Errorf("target path is already required: %s", p.next)
			}
			if strings.HasPrefix(req.Mod.Path, p.old+"/") {
				p.protected[req.Mod.Path] = true
			}
		}
		syntax = f.Syntax
	}
	var output bytes.Buffer
	last := 0
	line := func(verb string, l *modfile.Line) {
		switch verb {
		case "module", "require", "replace", "exclude", "tool":
		default:
			return
		}
		raw := data[l.Start.Byte:l.End.Byte]
		spans := modToken.FindAllIndex(raw, -1)
		isPath := l.InBlock
		for _, span := range spans {
			word := string(raw[span[0]:span[1]])
			if isPath {
				value := word
				if strings.HasPrefix(value, "\"") {
					value, _ = strconv.Unquote(value)
				}
				updated := value
				if value == p.old {
					updated = p.next
				} else if verb == "tool" {
					updated = p.rewrite(value)
				}
				if updated != value {
					output.Write(data[last : l.Start.Byte+span[0]])
					output.WriteString(updated)
					last = l.Start.Byte + span[1]
				}
			}
			isPath = word == verb || word == "=>"
		}
	}
	for _, stmt := range syntax.Stmt {
		switch v := stmt.(type) {
		case *modfile.Line:
			line(v.Token[0], v)
		case *modfile.LineBlock:
			for _, l := range v.Line {
				line(v.Token[0], l)
			}
		}
	}
	if last == 0 {
		return nil
	}
	output.Write(data[last:])
	if work {
		_, err = modfile.ParseWork(path, output.Bytes(), nil)
	} else {
		_, err = modfile.Parse(path, output.Bytes(), nil)
	}
	if err != nil {
		return err
	}
	return p.add(path, data, output.Bytes())
}

func (e moduleEdit) write(expected, content []byte) error {
	resolved, err := filepath.EvalSymlinks(e.path)
	if err != nil {
		return err
	}
	if resolved != e.path {
		return fmt.Errorf("path changed: %s", e.path)
	}
	current, err := os.ReadFile(e.path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, expected) {
		return fmt.Errorf("file changed: %s", e.path)
	}
	return fileio.AtomicWriteFile(e.path, content, e.mode)
}

func applyModuleEdits(edits []moduleEdit) error {
	for i, e := range edits {
		if err := e.write(e.before, e.after); err != nil {
			for j := i - 1; j >= 0; j-- {
				prev := edits[j]
				if rollback := prev.write(prev.after, prev.before); rollback != nil {
					err = errors.Join(err, fmt.Errorf("rollback %s: %w", prev.path, rollback))
				}
			}
			return err
		}
	}
	return nil
}
