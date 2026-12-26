package declared

import (
	"context"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
)

// UnitProject is the kind of a unit found by a row's manifest (CMakeLists.txt, *.csproj, composer.json…).
const UnitProject = "project"

// Kinds of a C/C++ unit whose sources are all of one language. A mixed one stays UnitProject.
const (
	UnitC   = "c-project"
	UnitCpp = "cpp-project"
)

const (
	maxUnits = 100
	maxDepth = 12
)

// recursiveManifests describe the subdirectories of their own project (add_subdirectory, recursive
// make): only the outermost one is a unit.
var recursiveManifests = map[string]bool{"cmakelists.txt": true, "meson.build": true}

// Rows without manifests find nothing and LimitCapabilities reports no ProjectDetection for them.
func (a adapter) DetectUnits(ctx context.Context, root string) ([]project.Unit, error) {
	visitor := a.NewUnitsVisitor(root)
	if err := project.WalkDirectories(ctx, root, project.MaxScanDirectories, visitor); err != nil {
		return nil, err
	}
	return visitor.Units()
}

func (a adapter) NewUnitsVisitor(string) project.UnitsVisitor {
	return &unitsVisitor{definition: a.definition, c: map[string]bool{}, cpp: map[string]bool{}}
}

type unitsVisitor struct {
	definition
	units []project.Unit
	// c and cpp mark the units (by root) where a source of that language was seen.
	c, cpp map[string]bool
}

// noteSources records which of C and C++ the unit containing the visited folder uses. A .h file is
// valid in both, so it says nothing.
func (v *unitsVisitor) noteSources(visit project.DirectoryVisit) {
	if v.id != "cpp" {
		return
	}
	for _, unit := range v.units {
		if project.EnsureWithin(unit.Root, visit.Path) != nil {
			continue
		}
		for _, name := range visit.Files {
			switch extension := strings.ToLower(filepath.Ext(name)); {
			case extension == ".c":
				v.c[unit.Root] = true
			case v.extensions[extension] == "cpp":
				v.cpp[unit.Root] = true
			}
		}
	}
}

func (v *unitsVisitor) kind(root string) string {
	switch {
	case v.cpp[root] && !v.c[root]:
		return UnitCpp
	case v.c[root] && !v.cpp[root]:
		return UnitC
	}
	return UnitProject
}

// manifest is the first file of files that matches one of the row's patterns (case-insensitive).
func (d definition) manifest(files []string) (string, string) {
	for _, pattern := range d.manifests {
		for _, name := range files {
			if matched, _ := filepath.Match(pattern, strings.ToLower(name)); matched {
				return name, pattern
			}
		}
	}
	return "", ""
}

func (v *unitsVisitor) VisitDirectory(visit project.DirectoryVisit) bool {
	defer func() { v.noteSources(visit) }() // after the folder's own unit is added
	if len(v.manifests) == 0 || len(v.units) >= maxUnits || visit.Depth > maxDepth {
		return false
	}
	name, pattern := v.manifest(visit.Files)
	if name == "" {
		return true
	}
	if recursiveManifests[pattern] {
		for _, unit := range v.units {
			if strings.EqualFold(filepath.Base(unit.Manifest), name) && project.EnsureWithin(unit.Root, visit.Path) == nil {
				return true
			}
		}
	}
	v.units = append(v.units, project.Unit{Language: v.id, Kind: UnitProject, Root: visit.Path,
		Name: filepath.Base(visit.Path), Manifest: filepath.Join(visit.Path, name)})
	return true
}

func (v *unitsVisitor) Units() ([]project.Unit, error) {
	units := append([]project.Unit(nil), v.units...)
	for index := range units {
		units[index].Kind = v.kind(units[index].Root)
	}
	sort.Slice(units, func(i, j int) bool { return units[i].Root < units[j].Root })
	return units, nil
}
