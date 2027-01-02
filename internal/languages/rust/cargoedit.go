package rust

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/fileio"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/toml"
)

// DependencyKind is the table of Cargo.toml that holds a dependency.
type DependencyKind string

// The tables of a dependency. An empty kind is DependencyNormal.
const (
	DependencyNormal DependencyKind = "normal"
	DependencyDev    DependencyKind = "dev"
	DependencyBuild  DependencyKind = "build"
)

// DependencyChange is a dependency to add to, or to remove from, a package.
type DependencyChange struct {
	// Package is the package to edit: in a workspace it names the member.
	Package string `json:"package"`
	Crate   string `json:"crate"`
	// Version is a version requirement; empty means the latest one.
	Version  string         `json:"version"`
	Features []string       `json:"features"`
	Kind     DependencyKind `json:"kind"`
	Optional bool           `json:"optional"`
}

// PackageDependency is a dependency declared in the Cargo.toml of a package.
type PackageDependency struct {
	Crate   string `json:"crate"`
	Version string `json:"version,omitempty"`
	// Source is "workspace", "path" or "git" for a dependency without a version.
	Source   string         `json:"source,omitempty"`
	Kind     DependencyKind `json:"kind"`
	Optional bool           `json:"optional,omitzero"`
}

// The actions of a LockChange.
const (
	LockAdd       = "add"
	LockRemove    = "remove"
	LockUpdate    = "update"
	LockDowngrade = "downgrade"
)

// LockChange is a change that `cargo update` would write in Cargo.lock.
type LockChange struct {
	Crate  string `json:"crate"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
	Action string `json:"action"`
}

const (
	cargoQueryTimeout  = 15 * time.Second
	cargoUpdateTimeout = 2 * time.Minute
	cargoEditTimeout   = 10 * time.Minute

	addDependencyTask      = "cargo-add-dependency"
	removeDependencyTask   = "cargo-remove-dependency"
	updateDependenciesTask = "cargo-update-dependencies"

	// dryRunNote ends every complete `cargo update --dry-run`.
	dryRunNote = "warning: not updating lockfile due to dry run"
)

const versionComparator = `(?:\*|(?:\^|~|=|>=?|<=?)? *\d+(?:\.(?:\d+|\*)){0,2}(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?)`

var (
	versionRequirement = regexp.MustCompile(`^` + versionComparator + `(?: *, *` + versionComparator + `)*$`)
	// dependencyFeature accepts the names of crates.io, such as `tls-1.2` and `c++17`.
	dependencyFeature = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_+.-]*$`)
	// lockedCrate is a crate, with its version when the lockfile has more than one.
	lockedCrate = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*(?:@\d+(?:\.\d+){0,2}(?:[-+][0-9A-Za-z.+-]+)?)?$`)
)

// AddDependencyArguments builds `cargo add`. Every value is validated, so none can be read as a flag.
func AddDependencyArguments(change DependencyChange) ([]string, error) {
	table, err := change.table()
	if err != nil {
		return nil, err
	}
	version := strings.TrimSpace(change.Version)
	if version != "" && !versionRequirement.MatchString(version) {
		return nil, fmt.Errorf("enter a valid version requirement, such as 1.2 or >=1.2, <2")
	}
	for _, feature := range change.Features {
		if !dependencyFeature.MatchString(feature) {
			return nil, fmt.Errorf("enter valid feature names: %q is not one", feature)
		}
	}
	if change.Optional && change.Kind == DependencyDev {
		return nil, fmt.Errorf("a development dependency cannot be optional")
	}
	arguments := append([]string{"add"}, table...)
	if change.Optional {
		arguments = append(arguments, "--optional")
	}
	if len(change.Features) > 0 {
		arguments = append(arguments, "--features", strings.Join(change.Features, ","))
	}
	crate := change.Crate
	if version != "" {
		crate += "@" + version
	}
	return append(arguments, crate), nil
}

// RemoveDependencyArguments builds `cargo remove`; Version, Features and Optional do not count.
func RemoveDependencyArguments(change DependencyChange) ([]string, error) {
	table, err := change.table()
	if err != nil {
		return nil, err
	}
	return append(append([]string{"remove"}, table...), change.Crate), nil
}

// table checks the names of the change and returns the arguments that choose its package and table.
func (change DependencyChange) table() ([]string, error) {
	if !crateName.MatchString(change.Package) {
		return nil, fmt.Errorf("choose the package to edit: %q is not a package name", change.Package)
	}
	if !crateName.MatchString(change.Crate) {
		return nil, fmt.Errorf("enter a valid crate name: %q is not one", change.Crate)
	}
	arguments := []string{"--package", change.Package}
	switch change.Kind {
	case "", DependencyNormal:
		return arguments, nil
	case DependencyDev, DependencyBuild:
		return append(arguments, "--"+string(change.Kind)), nil
	}
	return nil, fmt.Errorf("unknown dependency kind %q", change.Kind)
}

// UpdateArguments builds `cargo update` for crates, or for every crate when the list is empty.
func UpdateArguments(crates []string, dryRun bool) ([]string, error) {
	arguments := []string{"update"}
	if dryRun {
		arguments = append(arguments, "--dry-run")
	}
	for _, crate := range crates {
		if !lockedCrate.MatchString(crate) {
			return nil, fmt.Errorf("enter valid crate names, such as syn or syn@1.0.109: %q is not one", crate)
		}
	}
	return append(arguments, crates...), nil
}

var (
	// cargoStatus is a status line of cargo: a verb aligned to the right in 12 columns.
	cargoStatus = regexp.MustCompile(`^ *([A-Z][a-z]+) (.+)$`)
	// lockedVersion is `name v1.2.3`, with the source of a crate that is not in the registry, and the new version.
	lockedVersion = regexp.MustCompile(`^(\S+) v(\S+)(?: \([^)]*\))?(?: -> v?(\S+))?(?: \(.*\))?$`)
	lockingCount  = regexp.MustCompile(`^(\d+) packages? to `)
	// updatedSource is `Updating` for an index or a git repository: it is not a change of the lockfile.
	updatedSource = regexp.MustCompile("^(?:.+ index|git repository `.*`|git submodule `.*`)$")
)

const cargoStatusWidth = 12

// ParseUpdatePreview reads the output of `cargo update --dry-run`. Output that it does not know is an error.
func ParseUpdatePreview(output string) ([]LockChange, error) {
	changes, locking, complete := []LockChange{}, 0, false
	for line := range strings.Lines(process.StripANSI(output)) {
		line = strings.TrimRight(line, "\r\n")
		if line == dryRunNote {
			complete = true
			continue
		}
		status := cargoStatus.FindStringSubmatch(line)
		if status == nil || strings.Index(line, status[1])+len(status[1]) != cargoStatusWidth {
			continue // a note or a warning of cargo, of one or more lines
		}
		if count := lockingCount.FindStringSubmatch(status[2]); status[1] == "Locking" && count != nil {
			_, _ = fmt.Sscan(count[1], &locking) // digits by the pattern
			continue
		}
		change, known := lockChange(status[1], status[2])
		if !known {
			return nil, unexpectedUpdate(line)
		}
		if change.Action != "" {
			changes = append(changes, change)
		}
	}
	if !complete || (locking > 0 && len(changes) == 0) {
		return nil, unexpectedUpdate(output)
	}
	return changes, nil
}

// lockChange reads a status line. known is false for a line this version of adOmnia does not know; a known line
// that changes nothing has no Action.
func lockChange(verb, text string) (change LockChange, known bool) {
	switch verb {
	case "Unchanged", "Blocking", "Downloading", "Downloaded":
		return LockChange{}, true
	}
	if verb == "Updating" && updatedSource.MatchString(text) {
		return LockChange{}, true
	}
	match := lockedVersion.FindStringSubmatch(text)
	if match == nil {
		return LockChange{}, false
	}
	crate, version, next := match[1], match[2], match[3]
	switch {
	case verb == "Adding" && next == "":
		return LockChange{Crate: crate, To: version, Action: LockAdd}, true
	case verb == "Removing" && next == "":
		return LockChange{Crate: crate, From: version, Action: LockRemove}, true
	case verb == "Updating" && next != "":
		return LockChange{Crate: crate, From: version, To: next, Action: LockUpdate}, true
	case verb == "Downgrading" && next != "":
		return LockChange{Crate: crate, From: version, To: next, Action: LockDowngrade}, true
	}
	return LockChange{}, false
}

func unexpectedUpdate(output string) error {
	return fmt.Errorf("unexpected output of `cargo update --dry-run`: %q", process.CleanToolError([]byte(output), 0))
}

// PackageDependencies reads the name and the dependencies of the package in unitRoot, without running cargo. The
// name is empty for a workspace without a package. Dependencies of a single target platform are not listed.
func PackageDependencies(unitRoot string) (name string, dependencies []PackageDependency, err error) {
	data, err := readLimited(filepath.Join(unitRoot, "Cargo.toml"), maxManifestBytes)
	if err != nil {
		return "", nil, fmt.Errorf("could not read the manifest: %w", err)
	}
	document := toml.Parse(data)
	dependencies = []PackageDependency{}
	for _, table := range []struct {
		key  string
		kind DependencyKind
	}{{"dependencies", DependencyNormal}, {"dev-dependencies", DependencyDev}, {"build-dependencies", DependencyBuild}} {
		declared := toml.Table(document, table.key)
		for _, crate := range tableKeys(declared) {
			dependencies = append(dependencies, packageDependency(declared, crate, table.kind))
		}
	}
	return toml.String(document, "package", "name"), dependencies, nil
}

func packageDependency(declared map[string]any, crate string, kind DependencyKind) PackageDependency {
	dependency := PackageDependency{Crate: crate, Kind: kind, Version: toml.String(declared, crate)}
	details := toml.Table(declared, crate)
	if details == nil {
		return dependency
	}
	dependency.Version = toml.String(details, "version")
	dependency.Optional, _ = details["optional"].(bool)
	for _, source := range []string{"workspace", "path", "git"} {
		if _, found := details[source]; found && dependency.Version == "" {
			dependency.Source = source
			break
		}
	}
	return dependency
}

// CargoProject is a package, or the root of a workspace without one, with the toolchain and the environment that
// Run uses for it. Every command starts in its folder.
type CargoProject struct {
	Root string
	// Package is empty for a workspace without a package.
	Package     string
	Environment []string
	cargo       string
	boundary    string
}

// NewCargoProject chooses the toolchain of the crate in unitRoot like Run does. It starts no process.
func NewCargoProject(projectRoot, unitRoot string, environment []string) (CargoProject, error) {
	toolchain, err := ResolveToolchain(projectRoot, unitRoot, "")
	if err != nil {
		return CargoProject{}, err
	}
	return CargoProject{
		Root: unitRoot, Package: readManifest(unitRoot).Name, boundary: projectRoot,
		Environment: cargoEnvironment(environment, toolchain.Channel), cargo: toolchain.Cargo,
	}, nil
}

// AddPlan adds a dependency to the package.
func (p CargoProject) AddPlan(change DependencyChange) (lsp.InstallPlan, error) {
	arguments, err := AddDependencyArguments(change)
	if err != nil {
		return lsp.InstallPlan{}, err
	}
	plan, err := p.editPlan(change, arguments)
	if err != nil {
		return lsp.InstallPlan{}, err
	}
	plan.Task, plan.Title, plan.Label = addDependencyTask, "Add "+change.Crate+" to "+change.Package+"?", "Adding "+change.Crate
	return plan, nil
}

// RemovePlan removes a dependency from the package.
func (p CargoProject) RemovePlan(change DependencyChange) (lsp.InstallPlan, error) {
	arguments, err := RemoveDependencyArguments(change)
	if err != nil {
		return lsp.InstallPlan{}, err
	}
	plan, err := p.editPlan(change, arguments)
	if err != nil {
		return lsp.InstallPlan{}, err
	}
	plan.Task, plan.Title, plan.Label = removeDependencyTask, "Remove "+change.Crate+" from "+change.Package+"?", "Removing "+change.Crate
	return plan, nil
}

func (p CargoProject) editPlan(change DependencyChange, arguments []string) (lsp.InstallPlan, error) {
	if change.Package != p.Package {
		return lsp.InstallPlan{}, fmt.Errorf("%s is the package %q, not %q: choose the package again", p.Root, p.Package, change.Package)
	}
	plan := p.plan(arguments)
	plan.Timeout = cargoEditTimeout
	plan.Note = "This edits " + filepath.Join(p.Root, "Cargo.toml") + " and Cargo.lock. Cargo uses the network to read the crates. If it fails, the files go back to what they were."
	return plan, nil
}

// UpdatePlan updates the versions in Cargo.lock.
func (p CargoProject) UpdatePlan(crates []string) (lsp.InstallPlan, error) {
	arguments, err := UpdateArguments(crates, false)
	if err != nil {
		return lsp.InstallPlan{}, err
	}
	plan := p.plan(arguments)
	plan.Task, plan.Title, plan.Label, plan.Timeout = updateDependenciesTask, "Update the dependencies?", "Updating dependencies", cargoEditTimeout
	plan.Note = "This edits Cargo.lock, which all the packages of the Cargo workspace share. Cargo.toml does not change. Cargo uses the network to read the crates."
	return plan, nil
}

func (p CargoProject) plan(arguments []string) lsp.InstallPlan {
	return lsp.InstallPlan{
		Command: run.DisplayCommand("cargo", arguments), Executable: p.cargo, Arguments: arguments,
		Directory: p.Root, Languages: []string{ID},
	}
}

// UpdatePreview runs `cargo update --dry-run`, which uses the network and writes nothing. The caller has checked
// project trust.
func (p CargoProject) UpdatePreview(ctx context.Context, crates []string) ([]LockChange, error) {
	arguments, err := UpdateArguments(crates, true)
	if err != nil {
		return nil, err
	}
	workspace, err := p.WorkspaceManifest(ctx)
	if err != nil {
		return nil, err
	}
	// Without a lockfile cargo 1.97 writes one even with --dry-run.
	if lock := lockfileOf(workspace); !hasFile(lock) {
		return nil, fmt.Errorf("there is no %s yet: build the project, then check for updates", lock)
	}
	query := p.query(cargoUpdateTimeout)
	query.Environment = append(query.Environment, "CARGO_TERM_QUIET=false", "CARGO_TERM_COLOR=never")
	_, output, err := query.Run(ctx, arguments...)
	if err != nil {
		return nil, err
	}
	return ParseUpdatePreview(output)
}

// WorkspaceManifest asks cargo which Cargo.toml is the root of the workspace of the package: a package outside
// every workspace is its own root. The caller has checked project trust.
func (p CargoProject) WorkspaceManifest(ctx context.Context) (string, error) {
	output, _, err := p.query(cargoQueryTimeout).Run(ctx, "locate-project", "--workspace", "--message-format", "plain")
	if err != nil {
		return "", err
	}
	manifest := strings.TrimSpace(output)
	if !filepath.IsAbs(manifest) || !hasFile(manifest) {
		return "", fmt.Errorf("unexpected output of `cargo locate-project`: %q", process.CleanToolError([]byte(output), 0))
	}
	return manifest, nil
}

func (p CargoProject) query(timeout time.Duration) process.Query {
	return process.Query{Binary: p.cargo, Directory: p.Root, Environment: slices.Clone(p.Environment), Timeout: timeout}
}

func lockfileOf(workspaceManifest string) string {
	return filepath.Join(filepath.Dir(workspaceManifest), "Cargo.lock")
}

// ManifestGuard holds the files a Cargo command can edit as they were before it. `cargo add` and `cargo remove`
// write Cargo.toml before they choose the versions: a failure there leaves a manifest that no command accepts.
type ManifestGuard struct {
	// Files are the manifests of the package and of its workspace, and the lockfile.
	Files []string
	saved []savedFile
}

type savedFile struct {
	path    string
	content []byte
	mode    os.FileMode
}

// GuardManifests reads the files that a command on the package can edit.
func (p CargoProject) GuardManifests(workspaceManifest string) (ManifestGuard, error) {
	return guardManifests(workspaceManifest, p.Root)
}

func guardManifests(workspaceManifest, unitRoot string) (ManifestGuard, error) {
	guard := ManifestGuard{Files: []string{filepath.Join(unitRoot, "Cargo.toml"), lockfileOf(workspaceManifest)}}
	if !samePath(workspaceManifest, guard.Files[0]) {
		guard.Files = append(guard.Files, workspaceManifest)
	}
	for _, path := range guard.Files {
		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue // the first command of a project creates Cargo.lock
		}
		if err != nil {
			return ManifestGuard{}, err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return ManifestGuard{}, err
		}
		guard.saved = append(guard.saved, savedFile{path: path, content: content, mode: info.Mode().Perm()})
	}
	return guard, nil
}

// Restore writes back the files that changed, and returns them.
func (g ManifestGuard) Restore() ([]string, error) {
	var restored []string
	var failures []error
	for _, file := range g.saved {
		if current, err := os.ReadFile(file.path); err == nil && bytes.Equal(current, file.content) {
			continue
		}
		if err := fileio.AtomicWriteFile(file.path, file.content, file.mode); err != nil {
			failures = append(failures, fmt.Errorf("could not restore %s: %w", file.path, err))
			continue
		}
		restored = append(restored, file.path)
	}
	return restored, errors.Join(failures...)
}
