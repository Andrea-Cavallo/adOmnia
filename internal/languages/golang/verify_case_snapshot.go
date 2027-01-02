package golang

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
)

const (
	maxVerifyBufferBytes = 2 << 20
	maxVerifyFileBytes   = 16 << 20 // generated files can be large
)

// snapshotPackage reads once every Go file the package may compile, unsaved text first. The run compiles these
// texts, not the files on disk. What is outside the package (its dependencies, go.mod, embedded files, C and
// assembly sources) is read by the go command when it builds, and is not part of what the user confirmed.
func snapshotPackage(directory string, buffers map[string]string) (map[string]string, error) {
	names, err := packageGoFiles(directory)
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	for path, text := range buffers {
		if filepath.Dir(path) == directory {
			files[path] = text
		}
	}
	for _, name := range names {
		path := filepath.Join(directory, name)
		if _, unsaved := files[path]; unsaved {
			continue
		}
		if files[path], err = readSourceFile(path); err != nil {
			return nil, err
		}
	}
	return files, nil
}

// packageGoFiles lists the names the go command looks at: it skips the ones that start with a dot or "_".
func packageGoFiles(directory string) ([]string, error) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return nil, fmt.Errorf("could not read the package: %w", err)
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() && strings.HasSuffix(name, ".go") && !strings.HasPrefix(name, ".") && !strings.HasPrefix(name, "_") {
			names = append(names, name)
		}
	}
	return names, nil
}

func readSourceFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("could not read %s: %w", filepath.Base(path), err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxVerifyFileBytes+1))
	if err != nil {
		return "", fmt.Errorf("could not read %s: %w", filepath.Base(path), err)
	}
	if len(data) > maxVerifyFileBytes {
		return "", fmt.Errorf("%s exceeds 16 MiB", filepath.Base(path))
	}
	return string(data), nil
}

// addedFile names a Go file that appeared after the snapshot, which the overlay could not replace.
func (p *verifyPlan) addedFile() (string, error) {
	names, err := packageGoFiles(p.directory)
	if err != nil {
		return "", err
	}
	for _, name := range names {
		if _, known := p.files[filepath.Join(p.directory, name)]; !known {
			return name, nil
		}
	}
	return "", nil
}

// identify fingerprints the request and the package and names the test after it. The fingerprint is in the
// source the user confirms, so a run on anything else is refused.
func (p *verifyPlan) identify(request VerifyRequest) {
	sum := sha256.New()
	add := func(parts ...any) { fmt.Fprintf(sum, "%q\n", parts) }
	add(request.RelativePath, fmt.Sprint(request.Line), request.Receiver, fmt.Sprint(request.ExpectedPanic), fmt.Sprint(p.scope.hasTestMain))
	add(request.Arguments)
	add(request.Expected)
	for _, path := range sortedMapKeys(request.Buffers) {
		add("buffer", path, request.Buffers[path])
	}
	for _, path := range sortedMapKeys(p.files) {
		add("file", filepath.Base(path), p.files[path])
	}
	p.fingerprint = hex.EncodeToString(sum.Sum(nil))
	p.testName = "TestAdomniaVerify" + p.fingerprint[:12]
	names := make([]string, 0, len(p.files))
	for path := range p.files {
		names = append(names, filepath.Base(path))
	}
	p.fileName = "adomnia_verify_" + p.fingerprint[:12] + "_test.go"
	for slices.Contains(names, p.fileName) {
		p.fileName = "x" + p.fileName
	}
}

// projectFilePath is the absolute path of relative as the go command sees it: the real folder, then the
// file name as written. Folders and links that lead outside the project are refused.
func projectFilePath(root, relative string) (string, error) {
	local := filepath.FromSlash(relative)
	if !filepath.IsLocal(local) {
		return "", fmt.Errorf("%q is not a path inside the project", relative)
	}
	path := filepath.Join(root, local)
	directory, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", fmt.Errorf("could not resolve %s: %w", relative, err)
	}
	if err := project.EnsureWithin(root, directory); err != nil {
		return "", err
	}
	path = filepath.Join(directory, filepath.Base(path))
	if target, err := filepath.EvalSymlinks(path); err == nil {
		if err := project.EnsureWithin(root, target); err != nil {
			return "", err
		}
	}
	return path, nil
}

func verifyOverlay(root string, buffers map[string]string) (map[string]string, error) {
	overlay := make(map[string]string, len(buffers))
	for relative, text := range buffers {
		path, err := projectFilePath(root, relative)
		if err != nil {
			return nil, err
		}
		if !strings.EqualFold(filepath.Ext(path), ".go") {
			return nil, fmt.Errorf("unsaved file %s is not a Go file", relative)
		}
		if len(text) > maxVerifyBufferBytes {
			return nil, fmt.Errorf("%s exceeds 2 MiB", relative)
		}
		overlay[path] = text
	}
	return overlay, nil
}
