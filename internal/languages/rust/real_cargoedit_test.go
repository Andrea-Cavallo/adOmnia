package rust

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// realCargoWorkspace has two members and a dependency from a local git repository: no test needs the network.
func realCargoWorkspace(t *testing.T) (root, repository string) {
	t.Helper()
	requireRealCargo(t)
	repository, root = t.TempDir(), t.TempDir()
	writeFile(t, repository, "Cargo.toml", "[package]\nname = \"gitdep\"\nversion = \"0.1.0\"\nedition = \"2021\"\n")
	writeFile(t, repository, "src/lib.rs", "")
	git(t, repository, "init", "-q")
	commitAll(t, repository)
	writeFile(t, root, "Cargo.toml", "[workspace]\nmembers = [\"app\", \"lib\"]\nresolver = \"2\"\n")
	writeFile(t, root, "app/Cargo.toml", "[package]\nname = \"app\"\nversion = \"0.1.0\"\nedition = \"2021\"\n")
	writeFile(t, root, "app/src/main.rs", "fn main() {}\n")
	writeFile(t, root, "lib/Cargo.toml", "[package]\nname = \"lib\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[dependencies]\ngitdep = { git = \"file://"+filepath.ToSlash(repository)+"\" }\n")
	writeFile(t, root, "lib/src/lib.rs", "//! A library.\n")
	return root, repository
}

func git(t *testing.T, directory string, arguments ...string) {
	t.Helper()
	command := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, arguments...)...)
	command.Dir = directory
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", arguments, err, output)
	}
}

func commitAll(t *testing.T, repository string) {
	t.Helper()
	git(t, repository, "add", "-A")
	git(t, repository, "commit", "-q", "-m", "change")
}

func realCargoProject(t *testing.T, root, member string) CargoProject {
	t.Helper()
	project, err := NewCargoProject(root, filepath.Join(root, member), os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	if project, err = project.Locate(t.Context()); err != nil {
		t.Fatal(err)
	}
	return project
}

func TestRealCargoListsPackagesAndExplainsAMalformedManifest(t *testing.T) {
	root, _ := realCargoWorkspace(t)
	project := realCargoProject(t, root, "app")
	packages, err := project.Packages(t.Context())
	if err != nil || len(packages) != 2 || packages[1].Name != "lib" || len(packages[1].Dependencies) != 1 || packages[1].Dependencies[0].Source != "git" {
		t.Fatalf("packages = %+v, %v", packages, err)
	}
	writeFile(t, root, "app/Cargo.toml", "[package]\nname = \"app\"\n[dependencies\n")
	if packages, err = project.Packages(t.Context()); err == nil || !strings.Contains(err.Error(), "Cargo.toml:3") {
		t.Errorf("malformed = %+v, %v", packages, err)
	}
}

func TestRealCargoUpdatePreviewWritesNothing(t *testing.T) {
	root, repository := realCargoWorkspace(t)
	project := realCargoProject(t, root, "app")
	lock := filepath.Join(root, "Cargo.lock")
	if _, err := project.UpdatePreview(t.Context(), nil); err == nil || !strings.Contains(err.Error(), lock) {
		t.Fatalf("without a lockfile = %v", err)
	}
	if hasFile(lock) {
		t.Fatal("the preview wrote Cargo.lock")
	}
	if _, _, err := project.query(cargoUpdateTimeout).Run(t.Context(), "generate-lockfile"); err != nil {
		t.Fatal(err)
	}
	if changes, err := project.UpdatePreview(t.Context(), nil); err != nil || changes == nil || len(changes) != 0 {
		t.Fatalf("up to date = %+v, %v", changes, err)
	}
	writeFile(t, repository, "src/lib.rs", "// next\n")
	commitAll(t, repository)
	before, err := os.ReadFile(lock)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CARGO_TERM_COLOR", "always")
	t.Setenv("CARGO_TERM_QUIET", "true")
	changes, err := realCargoProject(t, root, "app").UpdatePreview(t.Context(), []string{"gitdep"})
	if err != nil || len(changes) != 1 || changes[0].Crate != "gitdep" || changes[0].Action != LockUpdate {
		t.Fatalf("changes = %+v, %v", changes, err)
	}
	if after, _ := os.ReadFile(lock); !slices.Equal(after, before) {
		t.Error("the preview changed Cargo.lock")
	}
	if _, err := project.UpdatePreview(t.Context(), []string{"nope"}); err == nil || !strings.Contains(err.Error(), "did not match any packages") {
		t.Errorf("unknown crate = %v, want the message of cargo", err)
	}
}

func TestRealCargoFindsTheWorkspaceOfAMember(t *testing.T) {
	root, _ := realCargoWorkspace(t)
	if got := realCargoProject(t, root, "lib").Workspace; !samePath(got, filepath.Join(root, "Cargo.toml")) {
		t.Errorf("workspace = %q", got)
	}
}
