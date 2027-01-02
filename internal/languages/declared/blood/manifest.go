package blood

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// The manifest lookup below follows pkg_root_above, pkg_workspace_owns_pkg and pkg_root_manifest_path in
// compiler/drive_core/workspace/manifest.blood, which `blood toolchain use` and the version switch share.
const (
	packageManifest   = "package.blood"
	workspaceManifest = "workspace.blood"
	// maxManifestBytes is far above a real manifest; a bigger file is not read.
	maxManifestBytes = 1 << 20
)

var (
	// stringOrComment matches strings first, so a // inside one is not a comment.
	stringOrComment   = regexp.MustCompile(`"(?:[^"\\\n]|\\.)*"|//[^\n]*`)
	workspaceStart    = regexp.MustCompile(`^(?:#![^\n]*\n)?\s*\.?\s*Workspace\s*\{`)
	workspaceMembers  = regexp.MustCompile(`\bmembers\s*:\s*\[([^\]]*)\]`)
	quoted            = regexp.MustCompile(`"([^"]*)"`)
	manifestToolchain = regexp.MustCompile(`\btoolchain\s*:\s*"(\d+\.\d+\.\d+)"`)
)

// ProjectPin is the manifest that chooses the Blood version of the project in directory, and the version it
// chooses ("" when it chooses none). Blood climbs the parent folders: the manifest can be above the opened
// folder. No manifest gives two empty strings.
func ProjectPin(directory string) (manifest, version string) {
	root := manifestRoot(directory)
	if root == "" {
		return "", ""
	}
	manifest = filepath.Join(root, workspaceManifest)
	if !isManifestEntry(manifest) {
		manifest = filepath.Join(root, packageManifest)
	}
	text, _ := readManifest(manifest) // unreadable: no known version, and `blood` says why
	if match := manifestToolchain.FindStringSubmatch(text); match != nil {
		version = match[1]
	}
	return manifest, version
}

// manifestRoot is the nearest workspace that owns the package of directory, or else that package.
func manifestRoot(directory string) string {
	at, err := filepath.EvalSymlinks(directory)
	if err != nil {
		return ""
	}
	packageRoot := ""
	for {
		if workspace := filepath.Join(at, workspaceManifest); isManifestEntry(workspace) {
			text, readable := readManifest(workspace)
			if !readable || workspaceStart.MatchString(text) {
				if packageRoot == "" || ownsPackage(text, at, packageRoot) {
					return at
				}
				return packageRoot
			}
		}
		if packageRoot == "" && isManifestEntry(filepath.Join(at, packageManifest)) {
			packageRoot = at
		}
		parent := filepath.Dir(at)
		if parent == at {
			return packageRoot
		}
		at = parent
	}
}

// isManifestEntry is true for every entry but a folder: Blood refuses a link, it does not skip it.
func isManifestEntry(name string) bool {
	info, err := os.Lstat(name)
	return err == nil && !info.IsDir()
}

// readManifest is the text of a manifest without its comments; false when Blood could not read it either.
func readManifest(name string) (string, bool) {
	info, err := os.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxManifestBytes {
		return "", false
	}
	content, err := os.ReadFile(name)
	if err != nil {
		return "", false
	}
	return stringOrComment.ReplaceAllStringFunc(strings.TrimPrefix(string(content), "\ufeff"), func(token string) string {
		if strings.HasPrefix(token, "//") {
			return ""
		}
		return token
	}), true
}

// ownsPackage says whether the members of a workspace cover a package below it. A workspace whose members
// cannot be read owns it: Blood stops there and reports the workspace.
func ownsPackage(workspace, workspaceRoot, packageRoot string) bool {
	members := workspaceMembers.FindStringSubmatch(workspace)
	relative, err := filepath.Rel(workspaceRoot, packageRoot)
	if members == nil || err != nil {
		return true
	}
	entry := filepath.ToSlash(relative)
	return slices.ContainsFunc(quoted.FindAllStringSubmatch(members[1], -1), func(member []string) bool {
		if runtime.GOOS != "linux" { // Blood compares the folders themselves, and their names ignore case
			return memberCovers(strings.ToLower(member[1]), strings.ToLower(entry))
		}
		return memberCovers(member[1], entry)
	})
}

// memberCovers matches a folder with an exact member, parent/* (one level) or parent/** (any level).
func memberCovers(member, entry string) bool {
	if path.Clean(member) == entry {
		return true
	}
	parent, leaf := path.Split(member)
	if leaf != "*" && leaf != "**" {
		return false
	}
	if parent = path.Clean(parent); parent != "." {
		below, ok := strings.CutPrefix(entry, parent+"/")
		if !ok {
			return false
		}
		entry = below
	}
	if leaf == "*" && strings.Contains(entry, "/") {
		return false
	}
	return !slices.ContainsFunc(strings.Split(entry, "/"), func(segment string) bool { return strings.HasPrefix(segment, ".") })
}
