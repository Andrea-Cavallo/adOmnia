package codestudio

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCovPureParseModuleListStreaming(t *testing.T) {
	// Concatenated objects without separators stream one value at a time.
	output := `{"Path":"example.com/a","Version":"v1.0.0","Indirect":true}{"Path":"example.com/b","Main":true,"Dir":"/tmp/b"}`
	modules, err := parseModuleList(output)
	if err != nil {
		t.Fatal(err)
	}
	if len(modules) != 2 || modules[0].Path != "example.com/a" || modules[0].Version != "v1.0.0" || !modules[0].Indirect ||
		modules[1].Path != "example.com/b" || !modules[1].Main || modules[1].Dir != "/tmp/b" {
		t.Fatalf("modules = %+v", modules)
	}
	// Empty input yields no modules and no error.
	if modules, err := parseModuleList(""); err != nil || len(modules) != 0 {
		t.Errorf("empty input: %v, %v", modules, err)
	}
	// Trailing garbage stops the stream silently, keeping the parsed modules.
	if modules, err := parseModuleList("{\"Path\":\"example.com/a\"}\nnot-json"); err != nil || len(modules) != 1 {
		t.Errorf("trailing garbage: %v, %v", modules, err)
	}
	// A value that does not fit the module shape is an error with the partial list.
	if modules, err := parseModuleList("{\"Path\":\"example.com/a\"}\n{\"Path\":123}"); err == nil || len(modules) != 1 {
		t.Errorf("type mismatch: %v, %v", modules, err)
	}
}

func TestCovPureParseModuleGraph(t *testing.T) {
	output := "example.com/app example.com/a@v1.0.0\r\n" +
		"\r\n" +
		"example.com/app example.com/b@v2.0.0\r\n" +
		"malformed-line-without-space\r\n" +
		"too many fields here\r\n" +
		"example.com/a@v1.0.0 example.com/c@v3.0.0\r\n"
	edges, lookup := parseModuleGraph(output)
	if len(edges) != 3 {
		t.Fatalf("edges = %+v", edges)
	}
	// The root has no version: FromVersion is empty.
	if edges[0].From != "example.com/app" || edges[0].FromVersion != "" || edges[0].To != "example.com/a" || edges[0].ToVersion != "v1.0.0" {
		t.Errorf("edge 0 = %+v", edges[0])
	}
	// The root lookup key ends with '@' and accumulates every outgoing edge in order.
	if got := lookup["example.com/app@"]; len(got) != 2 || got[0] != "example.com/a@v1.0.0" || got[1] != "example.com/b@v2.0.0" {
		t.Errorf("root lookup = %v", got)
	}
	if got := lookup["example.com/a@v1.0.0"]; len(got) != 1 || got[0] != "example.com/c@v3.0.0" {
		t.Errorf("lookup = %v", got)
	}
	if _, ok := lookup["malformed-line-without-space@"]; ok {
		t.Error("malformed line entered the lookup")
	}
}

func TestCovPureParseUsedModules(t *testing.T) {
	deps := "example.com/app\r\nexample.com/a\r\n  example.com/b  \r\n\r\nexample.com/a\r\n"
	used, counts := parseUsedModules(deps, "example.com/app")
	if used["example.com/app"] {
		t.Error("the main module is not a dependency of itself")
	}
	if !used["example.com/a"] || !used["example.com/b"] || len(used) != 2 {
		t.Errorf("used = %v", used)
	}
	if counts["example.com/a"] != 2 || counts["example.com/b"] != 1 {
		t.Errorf("counts = %v", counts)
	}
	// Empty output: no used modules, no counts.
	if used, counts := parseUsedModules("", "example.com/app"); len(used) != 0 || len(counts) != 0 {
		t.Errorf("empty: %v %v", used, counts)
	}
}

func TestCovPureFindDuplicates(t *testing.T) {
	// No version conflict: empty result.
	if d := findDuplicates("example.com/app example.com/a@v1.0.0\nexample.com/a@v1.0.0 example.com/b@v1.0.0\n"); len(d) != 0 {
		t.Errorf("duplicates = %+v", d)
	}
	graph := strings.Join([]string{
		"example.com/app example.com/shared@v2.0.0",
		"example.com/app example.com/shared@v1.0.0",
		"example.com/left@v1.0.0 example.com/shared@v1.0.0",
		"example.com/right@v1.0.0 example.com/shared@v1.0.0",
		"bad line with too many fields",
		"",
	}, "\r\n")
	duplicates := findDuplicates(graph)
	if len(duplicates) != 1 || duplicates[0].Path != "example.com/shared" {
		t.Fatalf("duplicates = %+v", duplicates)
	}
	versions := duplicates[0].Versions
	// Versions are sorted ascending.
	if len(versions) != 2 || versions[0].Version != "v1.0.0" || versions[1].Version != "v2.0.0" {
		t.Fatalf("versions not sorted: %+v", versions)
	}
	// Requirers of the same version are sorted; the root keys with a trailing '@'.
	want := []string{"example.com/app@", "example.com/left@v1.0.0", "example.com/right@v1.0.0"}
	if strings.Join(versions[0].RequiredBy, ",") != strings.Join(want, ",") {
		t.Errorf("requiredBy = %v", versions[0].RequiredBy)
	}
	if len(versions[1].RequiredBy) != 1 || versions[1].RequiredBy[0] != "example.com/app@" {
		t.Errorf("requiredBy v2 = %v", versions[1].RequiredBy)
	}
	// Two duplicated modules come out sorted by path.
	multi := findDuplicates(strings.Join([]string{
		"example.com/app example.com/zeta@v1.0.0",
		"example.com/app example.com/zeta@v2.0.0",
		"example.com/app example.com/alpha@v1.0.0",
		"example.com/app example.com/alpha@v2.0.0",
	}, "\n"))
	if len(multi) != 2 || multi[0].Path != "example.com/alpha" || multi[1].Path != "example.com/zeta" {
		t.Errorf("duplicates not sorted by path: %+v", multi)
	}
}

func TestCovPureFillVersionChains(t *testing.T) {
	graph := strings.Join([]string{
		"example.com/app example.com/left@v1.0.0",
		"example.com/left@v1.0.0 example.com/shared@v1.0.0",
		"example.com/app example.com/shared@v2.0.0",
	}, "\n")
	_, lookup := parseModuleGraph(graph)
	duplicates := []DuplicateDependency{{
		Path: "example.com/shared",
		Versions: []DependencyVersionUse{
			{Version: "v1.0.0"},
			{Version: "v2.0.0"},
			{Version: "v9.9.9"}, // required by nobody reachable: no chain
		},
	}}
	fillVersionChains(duplicates, lookup, "example.com/app@")
	if got := strings.Join(duplicates[0].Versions[0].Chain, " > "); got != "example.com/app > example.com/left@v1.0.0 > example.com/shared@v1.0.0" {
		t.Errorf("v1 chain = %q", got)
	}
	if got := strings.Join(duplicates[0].Versions[1].Chain, " > "); got != "example.com/app > example.com/shared@v2.0.0" {
		t.Errorf("v2 chain = %q", got)
	}
	if chain := duplicates[0].Versions[2].Chain; chain != nil {
		t.Errorf("unreachable version got a chain: %v", chain)
	}
	// A version-less edge keys the node with a trailing '@' and the chain trims it.
	_, lookup2 := parseModuleGraph("example.com/app example.com/shared\n")
	dups2 := []DuplicateDependency{{Path: "example.com/shared", Versions: []DependencyVersionUse{{Version: ""}}}}
	fillVersionChains(dups2, lookup2, "example.com/app@")
	if got := strings.Join(dups2[0].Versions[0].Chain, " > "); got != "example.com/app > example.com/shared" {
		t.Errorf("version-less chain = %q", got)
	}
}

func TestCovPureParseDependencyUpdates(t *testing.T) {
	output := strings.Join([]string{
		`{"Path":"example.com/zed","Version":"v1.0.0","Update":{"Path":"example.com/zed","Version":"v2.0.0"}}`,
		`{"Path":"example.com/app","Main":true,"Update":{"Path":"example.com/app","Version":"v9.9.9"}}`,
		`{"Path":"example.com/noupdate","Version":"v1.0.0"}`,
		`{"Path":"example.com/alpha","Version":"v1.0.0","Update":{"Path":"example.com/alpha","Version":"v1.1.0"}}`,
	}, "\n")
	updates := parseDependencyUpdates(output)
	// Main modules and modules without an update are skipped; the rest is sorted by path.
	if len(updates) != 2 {
		t.Fatalf("updates = %+v", updates)
	}
	if updates[0].Path != "example.com/alpha" || updates[0].Version != "v1.0.0" || updates[0].Latest != "v1.1.0" {
		t.Errorf("updates[0] = %+v", updates[0])
	}
	if updates[1].Path != "example.com/zed" || updates[1].Latest != "v2.0.0" {
		t.Errorf("updates[1] = %+v", updates[1])
	}
	// A value that does not fit stops the stream, keeping the updates parsed so far.
	partial := parseDependencyUpdates("{\"Path\":\"example.com/a\",\"Version\":\"v1\",\"Update\":{\"Version\":\"v2\"}}\n{\"Path\":123}")
	if len(partial) != 1 || partial[0].Path != "example.com/a" || partial[0].Latest != "v2" {
		t.Errorf("partial = %+v", partial)
	}
	if updates := parseDependencyUpdates(""); len(updates) != 0 {
		t.Errorf("empty = %+v", updates)
	}
}

func TestCovPureSplitModuleVersionEdges(t *testing.T) {
	cases := []struct{ in, path, version string }{
		{"example.com/a@v1@v2", "example.com/a@v1", "v2"}, // cuts at the last '@'
		{"@v1.0.0", "", "v1.0.0"},
		{"example.com/a@", "example.com/a", ""},
		{"no-version", "no-version", ""},
		{"", "", ""},
	}
	for _, tc := range cases {
		path, version := splitModuleVersion(tc.in)
		if path != tc.path || version != tc.version {
			t.Errorf("splitModuleVersion(%q) = %q, %q; want %q, %q", tc.in, path, version, tc.path, tc.version)
		}
	}
}

func TestCovPureClassifyLicenseRemaining(t *testing.T) {
	cases := []struct{ text, want string }{
		{"GNU AFFERO GENERAL PUBLIC LICENSE\nVersion 3, 19 November 2007", "AGPL-3.0"},
		{"GNU GENERAL PUBLIC LICENSE\nVersion 2, June 1991", "GPL-2.0"},
		{"GNU LESSER GENERAL PUBLIC LICENSE\nVersion 2.1, February 1999", "LGPL"},
		{"This is free and unencumbered software released into the PUBLIC DOMAIN", "Unlicense"},
		{"See the UNLICENSE file for the public domain dedication", "Unlicense"},
		{"A custom license nobody knows", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := classifyLicense(tc.text); got != tc.want {
			t.Errorf("classifyLicense(%q) = %q, want %q", tc.text, got, tc.want)
		}
	}
}

func TestCovPureDetectLicense(t *testing.T) {
	if got := detectLicense(""); got != "" {
		t.Errorf("empty path = %q", got)
	}
	if got := detectLicense(filepath.Join(t.TempDir(), "missing")); got != "" {
		t.Errorf("missing dir = %q", got)
	}
	if got := detectLicense(t.TempDir()); got != "" {
		t.Errorf("empty dir = %q", got)
	}
	// A directory named like a license file is skipped.
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "LICENSE"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := detectLicense(dir); got != "" {
		t.Errorf("license directory = %q", got)
	}
	// Unclassifiable content falls back to the file name.
	writeProjectFiles(t, dir, map[string]string{"COPYING": "custom terms\n"})
	if got := detectLicense(dir); got != "COPYING" {
		t.Errorf("unclassifiable = %q", got)
	}
	// An empty license file falls back to the file name too.
	empty := t.TempDir()
	writeProjectFiles(t, empty, map[string]string{"LICENSE": ""})
	if got := detectLicense(empty); got != "LICENSE" {
		t.Errorf("empty license file = %q", got)
	}
	// Files without a license prefix are ignored even when their text looks like a license.
	plain := t.TempDir()
	writeProjectFiles(t, plain, map[string]string{"README.md": "Permission is hereby granted, free of charge"})
	if got := detectLicense(plain); got != "" {
		t.Errorf("non-license file = %q", got)
	}
	// The first matching file in name order wins and classification beats the file name.
	multi := t.TempDir()
	writeProjectFiles(t, multi, map[string]string{
		"COPYING": "GNU GENERAL PUBLIC LICENSE\nVersion 2, June 1991",
		"LICENSE": "MIT License\n\nPermission is hereby granted, free of charge",
	})
	if got := detectLicense(multi); got != "GPL-2.0" {
		t.Errorf("first license file in name order = %q", got)
	}
	// Prefix matching is case-insensitive.
	mixed := t.TempDir()
	writeProjectFiles(t, mixed, map[string]string{"LiCeNsE.TxT": "Apache License Version 2.0"})
	if got := detectLicense(mixed); got != "Apache-2.0" {
		t.Errorf("case-insensitive prefix = %q", got)
	}
	// Content is truncated to maxLicenseBytes before classification.
	big := t.TempDir()
	writeProjectFiles(t, big, map[string]string{"LICENSE": "MIT License\nPermission is hereby granted, free of charge\n" + strings.Repeat("x", maxLicenseBytes)})
	if got := detectLicense(big); got != "MIT" {
		t.Errorf("truncated classification = %q", got)
	}
	late := t.TempDir()
	writeProjectFiles(t, late, map[string]string{"LICENSE": strings.Repeat("x", maxLicenseBytes) + "\nPermission is hereby granted, free of charge"})
	if got := detectLicense(late); got != "LICENSE" {
		t.Errorf("phrase beyond the cap = %q", got)
	}
}

func TestCovPureEstimateModuleWeight(t *testing.T) {
	if got := estimateModuleWeight(""); got != 0 {
		t.Errorf("empty path = %d", got)
	}
	if got := estimateModuleWeight(filepath.Join(t.TempDir(), "missing")); got != 0 {
		t.Errorf("missing dir = %d", got)
	}
	if got := estimateModuleWeight(t.TempDir()); got != 0 {
		t.Errorf("empty dir = %d", got)
	}
	dir := t.TempDir()
	const fileA = "package a\n"
	const fileB = "package b\n"
	writeProjectFiles(t, dir, map[string]string{
		"a.go":              fileA,
		"sub/b.go":          fileB,
		"vendor/v.go":       "package v\n", // skipped
		"node_modules/n.js": "x",           // skipped
		".git/g":            "x",           // skipped
	})
	if got := estimateModuleWeight(dir); got != int64(len(fileA)+len(fileB)) {
		t.Errorf("weight = %d, want %d", got, len(fileA)+len(fileB))
	}
}

func TestCovPureBuildDependencyGraphErrors(t *testing.T) {
	// A module list that does not fit the expected shape.
	if _, err := buildDependencyGraph("example.com/app", "/tmp/app", "{\"Path\":123}", "", ""); err == nil || !strings.Contains(err.Error(), "could not be parsed") {
		t.Errorf("bad list output: %v", err)
	}
	// More modules than the graph accepts.
	var list strings.Builder
	for i := 0; i < maxDependencyNodes+1; i++ {
		fmt.Fprintf(&list, "{\"Path\":\"example.com/m%d\",\"Version\":\"v1.0.0\"}\n", i)
	}
	if _, err := buildDependencyGraph("example.com/app", "/tmp/app", list.String(), "", ""); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("oversized graph: %v", err)
	}
}

func TestCovPureBuildDependencyGraphNodeDetails(t *testing.T) {
	root := t.TempDir()
	usedDir := t.TempDir()
	unusedDir := t.TempDir()
	const licenseText = "MIT License\nPermission is hereby granted, free of charge"
	const fileA = "package a\n"
	const fileB = "package b\n"
	writeProjectFiles(t, usedDir, map[string]string{"LICENSE": licenseText, "a.go": fileA})
	writeProjectFiles(t, unusedDir, map[string]string{"b.go": fileB})
	list := strings.Join([]string{
		`{"Path":"example.com/app","Main":true,"Dir":"` + filepath.ToSlash(root) + `"}`,
		`{"Path":"example.com/used","Version":"v1.0.0","Dir":"` + filepath.ToSlash(usedDir) + `"}`,
		`{"Path":"example.com/unused","Version":"v1.0.0","Dir":"` + filepath.ToSlash(unusedDir) + `"}`,
		`{"Path":"example.com/indirect","Version":"v1.0.0","Indirect":true}`,
	}, "\n")
	graphOutput := strings.Join([]string{
		"example.com/app example.com/used@v1.0.0",
		"example.com/app example.com/unused@v1.0.0",
		"example.com/used@v1.0.0 example.com/indirect@v1.0.0",
		"example.com/indirect@v1.0.0 example.com/used@v1.0.0", // cycle: the BFS must terminate
	}, "\n")
	deps := "example.com/used\nexample.com/used\nexample.com/indirect\n"
	report, err := buildDependencyGraph("example.com/app", root, list, graphOutput, deps)
	if err != nil {
		t.Fatal(err)
	}
	if report.ModulePath != "example.com/app" || report.ModuleDirectory != root {
		t.Errorf("report header = %q %q", report.ModulePath, report.ModuleDirectory)
	}
	if report.DirectCount != 2 || report.TotalCount != 3 {
		t.Errorf("counts: direct=%d total=%d", report.DirectCount, report.TotalCount)
	}
	if len(report.Edges) != 4 {
		t.Errorf("edges = %+v", report.Edges)
	}
	nodes := map[string]DependencyGraphNode{}
	for _, node := range report.Nodes {
		nodes[node.Path] = node
	}
	// The main module has depth 0, is not counted and is never unused.
	if main := nodes["example.com/app"]; !main.Main || main.Depth != 0 || main.Unused {
		t.Errorf("main = %+v", main)
	}
	// Direct and imported: package count from the deps output, license and weight from disk.
	used := nodes["example.com/used"]
	if used.Unused || used.PackageCount != 2 || used.License != "MIT" || used.Depth != 1 {
		t.Errorf("used = %+v", used)
	}
	if want := int64(len(licenseText) + len(fileA)); used.WeightBytes != want {
		t.Errorf("used weight = %d, want %d", used.WeightBytes, want)
	}
	// Direct but not imported: unused, no packages, no license file on disk.
	if unused := nodes["example.com/unused"]; !unused.Unused || unused.PackageCount != 0 || unused.License != "" {
		t.Errorf("unused = %+v", unused)
	}
	if want := int64(len(fileB)); nodes["example.com/unused"].WeightBytes != want {
		t.Errorf("unused weight = %d, want %d", nodes["example.com/unused"].WeightBytes, want)
	}
	// Indirect modules are never flagged unused; the cycle did not corrupt the depth.
	if indirect := nodes["example.com/indirect"]; indirect.Unused || !indirect.Indirect || indirect.Depth != 2 || indirect.PackageCount != 1 {
		t.Errorf("indirect = %+v", indirect)
	}
	// The total weight accumulates the node weights.
	if want := used.WeightBytes + nodes["example.com/unused"].WeightBytes; report.TotalWeightBytes != want {
		t.Errorf("total weight = %d, want %d", report.TotalWeightBytes, want)
	}
	// Nodes are sorted by depth, then by path.
	for i := 1; i < len(report.Nodes); i++ {
		previous, current := report.Nodes[i-1], report.Nodes[i]
		if previous.Depth > current.Depth || (previous.Depth == current.Depth && previous.Path > current.Path) {
			t.Errorf("nodes not sorted at %d: %+v", i, report.Nodes)
			break
		}
	}
}
