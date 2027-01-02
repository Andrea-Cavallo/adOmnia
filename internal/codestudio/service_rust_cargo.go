package codestudio

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/preview"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/rust"
)

// RustCrate is a Cargo.toml of the workspace with the dependencies it declares.
type RustCrate struct {
	// Module is the folder of the crate, relative to the workspace ("" for its root).
	Module string `json:"module"`
	// Package is empty for the root of a Cargo workspace without a package.
	Package      string                   `json:"package"`
	Dependencies []rust.PackageDependency `json:"dependencies"`
}

// RustUpdatePreview is what the user confirms before Cargo.lock changes.
type RustUpdatePreview struct {
	Plan ServerInstallPreview `json:"plan"`
	// Changes is empty when every dependency is up to date.
	Changes []rust.LockChange `json:"changes"`
}

// RustDependencies lists the crates of the workspace and what they declare, without running Cargo.
func (s *Service) RustDependencies(sessionID string) ([]RustCrate, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return nil, err
	}
	crates := []RustCrate{}
	for _, unit := range languageUnits(session.Project, rust.ID) {
		name, dependencies, err := rust.PackageDependencies(unit.Root)
		if err != nil {
			return nil, err
		}
		crates = append(crates, RustCrate{Module: projectRelativePath(session.Project, unit.Root), Package: name, Dependencies: dependencies})
	}
	return crates, nil
}

// PreviewRustDependencyAdd says what adding a dependency to the crate in module would run, without running it.
func (s *Service) PreviewRustDependencyAdd(sessionID, module string, change rust.DependencyChange) (ServerInstallPreview, error) {
	project, err := s.cargoProject(sessionID, module)
	if err != nil {
		return ServerInstallPreview{}, err
	}
	return project.AddPlan(change)
}

// AddRustDependency runs `cargo add` in the Run console, after an explicit confirmation.
func (s *Service) AddRustDependency(sessionID, module string, change rust.DependencyChange, confirmed bool) (Execution, error) {
	return s.runCargoEdit(sessionID, module, confirmed, func(project rust.CargoProject) (ServerInstallPreview, error) {
		return project.AddPlan(change)
	})
}

// PreviewRustDependencyRemove says what removing a dependency from the crate in module would run.
func (s *Service) PreviewRustDependencyRemove(sessionID, module string, change rust.DependencyChange) (ServerInstallPreview, error) {
	project, err := s.cargoProject(sessionID, module)
	if err != nil {
		return ServerInstallPreview{}, err
	}
	return project.RemovePlan(change)
}

// RemoveRustDependency runs `cargo remove` in the Run console, after an explicit confirmation.
func (s *Service) RemoveRustDependency(sessionID, module string, change rust.DependencyChange, confirmed bool) (Execution, error) {
	return s.runCargoEdit(sessionID, module, confirmed, func(project rust.CargoProject) (ServerInstallPreview, error) {
		return project.RemovePlan(change)
	})
}

// PreviewRustDependencyUpdate asks Cargo which versions an update would change. It uses the network and writes
// nothing; cancelling ctx stops it.
func (s *Service) PreviewRustDependencyUpdate(ctx context.Context, sessionID, module string, crates []string) (RustUpdatePreview, error) {
	if _, err := s.trustedSession(sessionID, "checking for updates"); err != nil {
		return RustUpdatePreview{}, err
	}
	project, err := s.cargoProject(sessionID, module)
	if err != nil {
		return RustUpdatePreview{}, err
	}
	plan, err := project.UpdatePlan(crates)
	if err != nil {
		return RustUpdatePreview{}, err
	}
	changes, err := project.UpdatePreview(ctx, crates)
	if err != nil {
		return RustUpdatePreview{}, err
	}
	return RustUpdatePreview{Plan: plan, Changes: changes}, nil
}

// UpdateRustDependencies runs `cargo update` in the Run console, after an explicit confirmation.
func (s *Service) UpdateRustDependencies(sessionID, module string, crates []string, confirmed bool) (Execution, error) {
	return s.runCargoEdit(sessionID, module, confirmed, func(project rust.CargoProject) (ServerInstallPreview, error) {
		return project.UpdatePlan(crates)
	})
}

// PreviewRustDoc says what building the documentation of the crate in module would run.
func (s *Service) PreviewRustDoc(sessionID, module string, withDependencies bool) (ServerInstallPreview, error) {
	project, err := s.cargoProject(sessionID, module)
	if err != nil {
		return ServerInstallPreview{}, err
	}
	return project.DocPlan(withDependencies)
}

// RunRustDoc builds the documentation in the Run console, after an explicit confirmation.
func (s *Service) RunRustDoc(sessionID, module string, withDependencies, confirmed bool) (Execution, error) {
	session, project, err := s.confirmedCargoProject(sessionID, module, confirmed)
	if err != nil {
		return Execution{}, err
	}
	plan, err := project.DocPlan(withDependencies)
	if err != nil {
		return Execution{}, err
	}
	output := &rust.DocOutput{}
	return s.runPlan(session, plan, CommandSpec{
		Environment: project.Environment, ConsoleLine: project.ConsoleLine(), OutputTap: output.Tap,
		OnExit: func(finished Execution) {
			if finished.Status == runExited {
				s.rustDocs.Store(session.ID, output.Index())
			}
		},
	})
}

// RustDocPage serves the last documentation built in this session on the loopback interface, like a static Live
// Preview, and returns the address of its page: the browser is opened only on web addresses.
func (s *Service) RustDocPage(sessionID string) (string, error) {
	session, err := s.trustedSession(sessionID, "opening its documentation")
	if err != nil {
		return "", err
	}
	index, built := s.rustDocs.Load(session.ID)
	if !built {
		return "", fmt.Errorf("build the documentation first")
	}
	root, page, err := rust.DocSite(index.(string))
	if err != nil {
		return "", err
	}
	site, err := s.previews.StartStatic(preview.StaticRequest{
		ID: "rustdoc:" + root, SessionID: sessionID, Label: "Rust documentation", Entry: page,
		Options: preview.StaticOptions{Root: root, PreferredPort: stablePort(root)},
	})
	if err != nil {
		return "", err
	}
	return strings.TrimRight(site.URL, "/") + "/" + page, nil
}

// cargoProject is the crate in module, with the toolchain and the environment that Run uses for it.
func (s *Service) cargoProject(sessionID, module string) (rust.CargoProject, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return rust.CargoProject{}, err
	}
	for _, unit := range languageUnits(session.Project, rust.ID) {
		if projectRelativePath(session.Project, unit.Root) != module {
			continue
		}
		environment, err := s.executionEnvironment(session.ID, rust.ID, s.withSharedEnvironment(nil))
		if err != nil {
			return rust.CargoProject{}, err
		}
		return rust.NewCargoProject(session.Project.RealPath, unit.Root, environment)
	}
	return rust.CargoProject{}, fmt.Errorf("no Cargo project in %q", module)
}

func (s *Service) confirmedCargoProject(sessionID, module string, confirmed bool) (Session, rust.CargoProject, error) {
	if !confirmed {
		return Session{}, rust.CargoProject{}, fmt.Errorf("explicit confirmation required before running Cargo")
	}
	session, err := s.trustedSession(sessionID, "running Cargo")
	if err != nil {
		return Session{}, rust.CargoProject{}, err
	}
	project, err := s.cargoProject(sessionID, module)
	return session, project, err
}

// runCargoEdit runs a command that edits the manifests or the lockfile. One runs at a time in a Cargo workspace,
// and a command that fails or is stopped leaves the files as they were.
func (s *Service) runCargoEdit(sessionID, module string, confirmed bool, planOf func(rust.CargoProject) (ServerInstallPreview, error)) (Execution, error) {
	session, project, err := s.confirmedCargoProject(sessionID, module, confirmed)
	if err != nil {
		return Execution{}, err
	}
	plan, err := planOf(project)
	if err != nil {
		return Execution{}, err
	}
	workspace, err := project.WorkspaceManifest(context.Background())
	if err != nil {
		return Execution{}, err
	}
	var guard rust.ManifestGuard
	plan.Folder = workspace
	plan.Prepare = func() error {
		guard, err = project.GuardManifests(workspace)
		return err
	}
	return s.runPlan(session, plan, CommandSpec{
		Environment: project.Environment,
		OnExit:      func(finished Execution) { s.finishCargoEdit(session, finished, guard) },
	})
}

func (s *Service) finishCargoEdit(session Session, finished Execution, guard rust.ManifestGuard) {
	if finished.Status != runExited {
		restored, err := guard.Restore()
		if len(restored) > 0 {
			s.processes.Notice(finished, "the command did not complete: restored "+strings.Join(restored, ", "))
		}
		if err != nil {
			s.processes.Notice(finished, err.Error())
		}
	}
	// The watcher can miss a folder of a large project: the editor, rust-analyzer and the project graph hear it here.
	batch := FilesChanged{}
	for _, path := range guard.Files {
		relative := projectRelativePath(session.Project, path)
		if _, err := os.Stat(path); err == nil && relative != "" {
			batch.Changes = append(batch.Changes, DiskChange{Path: path, RelativePath: relative, Kind: FileChanged})
		}
	}
	if len(batch.Changes) > 0 {
		s.filesChanged(session.ID, batch)
	}
}
