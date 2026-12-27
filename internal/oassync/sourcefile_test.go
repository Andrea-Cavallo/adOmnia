package oassync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Port of the upstream TestReadOpenAPISourceFileResolvesAgainstTheWorkspaceRoot.
func TestReadSourceFileResolvesAgainstTheWorkspaceRoot(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Dir(root)
	specDir := filepath.Join(repo, "api-spec")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(specDir, "openapi.yaml"), []byte("openapi: 3.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := ReadSourceFile(root, "../api-spec/openapi.yaml")
	if got.Error != "" || got.Content != "openapi: 3.0.0\n" {
		t.Fatalf("relative read = %+v", got)
	}
	absolute := ReadSourceFile(root, "file://"+filepath.Join(specDir, "openapi.yaml"))
	if absolute.Error != "" || !absolute.Exists {
		t.Fatalf("file:// read = %+v", absolute)
	}
	missing := ReadSourceFile(root, "nope.yaml")
	if !strings.Contains(missing.Error, "does not exist") {
		t.Fatalf("missing file error = %q", missing.Error)
	}
	folder := ReadSourceFile(root, "../api-spec")
	if !strings.Contains(folder.Error, "folder") {
		t.Fatalf("folder error = %q", folder.Error)
	}
}

func TestResolveSourcePath(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	cases := []struct {
		name    string
		source  string
		want    string
		wantErr string
	}{
		{name: "empty", source: "", wantErr: "the spec path is empty"},
		{name: "blank", source: "   ", wantErr: "the spec path is empty"},
		{name: "relative", source: "specs/openapi.yaml", want: filepath.Join(root, "specs", "openapi.yaml")},
		{name: "relative with parent", source: "../up.yaml", want: filepath.Join(filepath.Dir(root), "up.yaml")},
		{name: "absolute", source: filepath.Join(root, "abs.yaml"), want: filepath.Join(root, "abs.yaml")},
		{name: "file prefix", source: "file://" + filepath.Join(root, "abs.yaml"), want: filepath.Join(root, "abs.yaml")},
		{name: "home", source: "~/spec.yaml", want: filepath.Join(home, "spec.yaml")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveSourcePath(root, tc.source)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolveSourcePath: %v", err)
			}
			if got != tc.want {
				t.Fatalf("ResolveSourcePath(%q) = %q, want %q", tc.source, got, tc.want)
			}
		})
	}
}

// Port of the upstream TestResolveAPISpecFilePathSuggestsAPathInsideTheRepository.
func TestResolveSpecFilePathSuggestsAPathInsideTheRepository(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(repo, "tools", "adomnia")
	spec := filepath.Join(repo, "profile", "api", "profile-specification.yaml")
	for _, dir := range []string{root, filepath.Dir(spec)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(spec, []byte("openapi: 3.0.3\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := ResolveSpecFilePath(root, spec)
	if got.Relative != "../../profile/api/profile-specification.yaml" || !got.Exists || got.Error != "" {
		t.Fatalf("absolute path inside the repository = %+v", got)
	}
	if got := ResolveSpecFilePath(root, "file://"+spec); got.Relative != "../../profile/api/profile-specification.yaml" {
		t.Fatalf("file:// path = %+v", got)
	}

	got = ResolveSpecFilePath(root, "../../profile/api/profile-specification.yaml")
	if got.Relative != "" || !got.Exists || realPathOrSelf(got.Path) != realPathOrSelf(spec) {
		t.Fatalf("relative path = %+v", got)
	}

	outside := filepath.Join(t.TempDir(), "partner.yaml")
	got = ResolveSpecFilePath(root, outside)
	if got.Relative != "" || got.Exists || got.Path != outside {
		t.Fatalf("path outside the repository = %+v", got)
	}

	if got := ResolveSpecFilePath(root, "  "); got.Error == "" {
		t.Fatalf("empty path = %+v", got)
	}
}

// Port of the upstream TestResolveAPISpecFilePathWithoutGitStaysInsideTheWorkspaceFolder.
func TestResolveSpecFilePathWithoutGitStaysInsideTheWorkspaceFolder(t *testing.T) {
	t.Parallel()
	parent := t.TempDir()
	root := filepath.Join(parent, "adomnia")
	if err := os.MkdirAll(filepath.Join(root, "contracts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := ResolveSpecFilePath(root, filepath.Join(root, "contracts", "payments.yaml")); got.Relative != "contracts/payments.yaml" {
		t.Fatalf("path inside the workspace folder = %+v", got)
	}
	if got := ResolveSpecFilePath(root, filepath.Join(parent, "payments.yaml")); got.Relative != "" {
		t.Fatalf("path next to the workspace folder = %+v", got)
	}
}
