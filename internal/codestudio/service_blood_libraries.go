package codestudio

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/languages/declared"
)

const bloodLanguage = "blood"

// BloodLibraries is External Libraries of a Blood project: the packages of package.lock with their source in
// the package cache, and the std signatures shipped with the toolchain. It only reads files.
func (s *Service) BloodLibraries(sessionID string) (LanguageLibraries, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return LanguageLibraries{}, err
	}
	result := LanguageLibraries{Language: bloodLanguage, Libraries: []LanguageLibrary{}, Warnings: []string{}}
	seen := map[string]bool{}
	for _, unit := range languageUnits(session.Project, bloodLanguage) {
		for _, item := range declared.BloodPackages(unit.Root) {
			key := item.Name + "\x00" + item.Directory
			if seen[key] {
				continue
			}
			seen[key] = true
			library := LanguageLibrary{
				Name: item.Name, Version: item.Version, Direct: item.Direct || item.Toolchain, Directory: item.Directory,
				Available: item.Directory != "", Note: item.Note, Module: projectRelativePath(session.Project, unit.Root),
			}
			if item.Toolchain {
				library.Kind, library.Module = "toolchain", ""
			}
			result.Libraries = append(result.Libraries, library)
		}
	}
	sort.SliceStable(result.Libraries, func(i, j int) bool {
		return strings.ToLower(result.Libraries[i].Name) < strings.ToLower(result.Libraries[j].Name)
	})
	return result, nil
}

// BloodLibrarySource describes the source of one package for the tree, read-only.
func (s *Service) BloodLibrarySource(sessionID, name, module string) (DependencySource, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return DependencySource{}, err
	}
	for _, unit := range languageUnits(session.Project, bloodLanguage) {
		if module != "" && projectRelativePath(session.Project, unit.Root) != module {
			continue
		}
		for _, item := range declared.BloodPackages(unit.Root) {
			if item.Name != name {
				continue
			}
			source := DependencySource{ModulePath: item.Name, Version: item.Version, Reason: item.Note}
			if item.Directory == "" {
				return source, nil
			}
			return describeDependencyDirectory(session.Project, source, item.Directory, "blood-package"), nil
		}
	}
	return DependencySource{ModulePath: name, Reason: fmt.Sprintf("%s is not a dependency of this project", name)}, nil
}

// bloodExternalRoots are the packages this project locks, not the whole cache.
func (s *Service) bloodExternalRoots(session Session) []string {
	var roots []string
	for _, unit := range languageUnits(session.Project, bloodLanguage) {
		for _, item := range declared.BloodPackages(unit.Root) {
			if item.Directory != "" {
				roots = append(roots, item.Directory)
			}
		}
	}
	return roots
}
