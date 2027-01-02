package blood

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/workspace"
)

const (
	// maxIndexedFiles bounds the .blood files read for one package and its dependencies.
	maxIndexedFiles = 4_000
	// rescanInterval is how long the files on disk are trusted: completion runs at every key.
	rescanInterval = 2 * time.Second
	manifestName   = "package.blood"
	workspaceName  = "workspace.blood"
)

// origin orders the suggestions: what is nearer to the cursor comes first.
type origin int

const (
	fromFile origin = iota
	fromPackage
	fromDependency
	fromStd
)

// indexedFile is a parsed file, kept until its time or size changes.
type indexedFile struct {
	path        string
	modTime     time.Time
	size        int64
	origin      origin
	definitions []definition
}

// openFile is an open document: its text wins over the file on disk.
type openFile struct {
	text        string
	definitions []definition
}

// index holds the names a Blood package can use. It only reads files and never starts a process.
type index struct {
	projectRoot string
	rescan      time.Duration

	mu      sync.Mutex
	owner   string // folder of the package the files below belong to
	scanned time.Time
	files   []indexedFile
	parsed  map[string]indexedFile // by pathKey
	open    map[string]openFile    // by pathKey
}

func newIndex(projectRoot string) *index {
	return &index{projectRoot: projectRoot, rescan: rescanInterval}
}

// namesFor returns the files whose names are usable in path: its package, the dependencies that package
// declares, and std. Open documents replace their file. The file itself is left out: the caller reads it.
func (x *index) namesFor(ctx context.Context, path string, openTexts map[string]string) []indexedFile {
	x.mu.Lock()
	defer x.mu.Unlock()
	owner := packageFolder(x.projectRoot, path)
	if x.scanned.IsZero() || owner != x.owner || time.Since(x.scanned) >= x.rescan {
		files, ok := x.scanDisk(ctx, owner)
		if !ok {
			return nil // cancelled: what was parsed is kept for the next request
		}
		x.files, x.owner, x.scanned = files, owner, time.Now()
	}
	return x.withOpen(path, openTexts)
}

func (x *index) withOpen(path string, openTexts map[string]string) []indexedFile {
	known := map[string]openFile{}
	paths := map[string]string{}
	for file, text := range openTexts {
		if !isBloodSource(file) || project.EnsureWithin(x.projectRoot, file) != nil {
			continue
		}
		key := pathKey(file)
		cached, ok := x.open[key]
		if !ok || cached.text != text {
			cached = openFile{text: text, definitions: readSource(text).definitions()}
		}
		known[key], paths[key] = cached, file
	}
	x.open = known

	current := pathKey(path)
	result := make([]indexedFile, 0, len(x.files)+len(known))
	used := map[string]bool{current: true}
	for _, file := range x.files {
		key := pathKey(file.path)
		if key == current {
			continue
		}
		if opened, ok := known[key]; ok {
			file.definitions = opened.definitions
			used[key] = true
		}
		result = append(result, file)
	}
	for key, opened := range known {
		if !used[key] && packageFolder(x.projectRoot, paths[key]) == x.owner {
			result = append(result, indexedFile{path: paths[key], origin: fromPackage, definitions: opened.definitions})
		}
	}
	return result
}

// scanDisk lists and parses the files of the package, of its dependencies and of std, nearest first.
func (x *index) scanDisk(ctx context.Context, owner string) ([]indexedFile, bool) {
	tree := &sourceTree{root: x.projectRoot, owners: map[string]string{}}
	if project.WalkDirectories(ctx, x.projectRoot, project.MaxScanDirectories, tree) != nil {
		return nil, false
	}
	folders, signatures := dependencies(owner, tree)
	scan := &diskScan{previous: x.parsed, parsed: map[string]indexedFile{}}
	scan.folder(ctx, tree.files[pathKey(owner)], fromPackage)
	for _, folder := range folders {
		files, inProject := tree.files[pathKey(folder)]
		if !inProject {
			outside := &sourceTree{root: folder, owners: map[string]string{}}
			if project.WalkDirectories(ctx, folder, project.MaxScanDirectories, outside) != nil {
				break // the cancellation is reported below
			}
			files = outside.files[pathKey(folder)]
		}
		scan.folder(ctx, files, fromDependency)
	}
	for _, file := range signatures {
		scan.signatures(file)
	}
	// Kept also when cancelled, so the next request continues from here.
	x.parsed = scan.parsed
	return scan.files, ctx.Err() == nil
}

// dependencies lists the folders with the sources of what owner declares, and the .sig files for the rest:
// std, and a first-party package that is not downloaded yet.
func dependencies(owner string, tree *sourceTree) (folders []string, files []signatureFile) {
	var missing []string
	if owner != "" {
		for _, item := range Packages(owner) {
			switch {
			case item.Toolchain || !item.Direct:
			case item.Directory != "":
				folders = append(folders, item.Directory)
			case tree.packages[item.Name] != "":
				folders = append(folders, tree.packages[item.Name])
			default:
				missing = append(missing, item.Name)
			}
		}
	}
	guide := bloodGuideDirectory()
	if guide == "" {
		return folders, nil
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		files = append(files, signatureFile{path: filepath.Join(guide, "pkg.sig"), origin: fromDependency, packages: missing})
	}
	return folders, append(files, signatureFile{path: filepath.Join(guide, "std.sig"), origin: fromStd})
}

var bloodPackageName = regexp.MustCompile(`\bPackage\s*\{\s*name:\s*"([^"]+)"`)

// sourceTree collects the .blood files of a folder by the package that owns them: the nearest folder above with
// a package.blood, or "" for a file outside every package.
type sourceTree struct {
	root     string
	owners   map[string]string   // folder → folder of its package
	packages map[string]string   // package name → folder
	files    map[string][]string // pathKey of the package folder → sources
}

// VisitDirectory implements project.DirectoryVisitor.
func (t *sourceTree) VisitDirectory(visit project.DirectoryVisit) bool {
	if t.files == nil {
		t.files, t.packages = map[string][]string{}, map[string]string{}
	}
	owner := t.owners[filepath.Dir(visit.Path)]
	if slices.Contains(visit.Files, manifestName) {
		owner = visit.Path
		if manifest, _, _, err := workspace.ReadTextFile(filepath.Join(visit.Path, manifestName)); err == nil {
			if name := bloodPackageName.FindStringSubmatch(manifest); name != nil {
				t.packages[name[1]] = visit.Path
			}
		}
	}
	t.owners[visit.Path] = owner
	for _, name := range visit.Files {
		if isBloodSource(name) {
			key := pathKey(owner)
			t.files[key] = append(t.files[key], filepath.Join(visit.Path, name))
		}
	}
	return true
}

// diskScan parses the files that changed and takes the others from the previous scan.
type diskScan struct {
	previous, parsed map[string]indexedFile
	files            []indexedFile
	read             int
}

func (s *diskScan) folder(ctx context.Context, paths []string, from origin) {
	for _, path := range paths {
		if s.read == maxIndexedFiles || ctx.Err() != nil {
			return
		}
		if from == fromDependency && isBloodTest(path) {
			continue
		}
		s.read++
		s.add(path, from, path, func(text string) []definition {
			items := readSource(text).definitions()
			if from == fromDependency {
				return publicOnly(items)
			}
			return items
		})
	}
}

// signatureFile is std.sig or pkg.sig. packages limits it to the definitions of some packages; nil takes all.
type signatureFile struct {
	path     string
	origin   origin
	packages []string
}

func (s *diskScan) signatures(file signatureFile) {
	key := file.path + "|" + strings.Join(file.packages, "|")
	s.add(file.path, file.origin, key, func(text string) []definition { return readSignatures(text, file.packages) })
}

func (s *diskScan) add(path string, from origin, cacheKey string, parse func(string) []definition) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return // deleted meanwhile, or not installed
	}
	key := pathKey(cacheKey)
	file, ok := s.previous[key]
	if !ok || !file.modTime.Equal(info.ModTime()) || file.size != info.Size() || file.origin != from {
		text, _, _, err := workspace.ReadTextFile(path)
		if err != nil {
			return // too large, or not text: no names from it
		}
		file = indexedFile{path: path, modTime: info.ModTime(), size: info.Size(), origin: from, definitions: parse(text)}
	}
	s.parsed[key] = file
	s.files = append(s.files, file)
}

// readSignatures reads the index written by `blood-dev gen-std-sig` (apps/bdev/skill/sig.blood in the Blood
// repository): comments starting with #, then one public definition per line, fully qualified and without its
// body. The operations of traits and services are lines of their own. A line that is not a definition is skipped.
func readSignatures(text string, packages []string) []definition {
	found := []definition{}
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); line == "" || line[0] == '#' || packages != nil && !mentionsPackage(line, packages) {
			continue
		}
		for _, item := range readSource(line).definitions() {
			root, _, _ := strings.Cut(item.Name, ".")
			if item.Kind != "impl" && (packages == nil || slices.Contains(packages, root)) {
				found = append(found, item)
			}
		}
	}
	return publicOnly(found)
}

// publicOnly drops what another package cannot use.
func publicOnly(items []definition) []definition {
	items = slices.DeleteFunc(items, func(item definition) bool { return item.Private })
	for i := range items {
		items[i].Members = slices.DeleteFunc(items[i].Members, func(item member) bool { return item.Private })
	}
	return items
}

func mentionsPackage(line string, packages []string) bool {
	return slices.ContainsFunc(packages, func(name string) bool { return strings.Contains(line, " "+name+".") })
}

// packageFolder is the nearest folder above path, inside root, with a package.blood; "" when there is none.
func packageFolder(root, path string) string {
	for folder := filepath.Dir(path); project.EnsureWithin(root, folder) == nil; folder = filepath.Dir(folder) {
		if info, err := os.Stat(filepath.Join(folder, manifestName)); err == nil && info.Mode().IsRegular() {
			return folder
		}
		if project.SamePath(folder, root) {
			break
		}
	}
	return ""
}

// isBloodSource excludes the manifests: they configure a package and declare no names.
func isBloodSource(path string) bool {
	name := filepath.Base(path)
	return strings.HasSuffix(name, ".blood") && name != manifestName && name != workspaceName
}

// isBloodTest follows the names that gen-std-sig leaves out.
func isBloodTest(path string) bool {
	name := filepath.Base(path)
	return name == "tests.blood" || strings.HasSuffix(name, "_tests.blood") || strings.HasSuffix(name, "_spec.blood")
}

func pathKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}
