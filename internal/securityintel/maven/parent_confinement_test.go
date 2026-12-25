package maven

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/securityintel"
)

// A pom-controlled <relativePath> that escapes the scan root and the local
// repository must not be followed (security audit F-6cf6bcf0c9): the parent
// falls back to the repository lookup, like Maven does.
func TestParentRelativePathConfinedToScanRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	repository := filepath.Join(root, "repo")

	writePOM := func(path, artifactID, parentRelativePath string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		parent := ""
		if parentRelativePath != "" {
			parent = "<parent><groupId>g</groupId><artifactId>parent</artifactId><version>1</version><relativePath>" + parentRelativePath + "</relativePath></parent>"
		}
		content := "<project><modelVersion>4.0.0</modelVersion><groupId>g</groupId>" + parent +
			"<artifactId>" + artifactID + "</artifactId><version>1</version></project>"
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// The parent POM lives outside the scan root, reachable only via ../../..
	writePOM(filepath.Join(outside, "pom.xml"), "parent", "")
	pomPath := filepath.Join(root, "app", "pom.xml")
	writePOM(pomPath, "app", filepath.Join("..", "..", "..", filepath.Base(outside)))

	resolver := &Resolver{LocalRepository: repository}
	if _, err := resolver.Resolve(context.Background(), pomPath, securityintel.ResolveOptions{Root: root}); err != nil {
		t.Fatal(err)
	}
	// The outside parent must not have been read: no inherited groupId/artifact.
	chain, _, _, _, err := resolver.loadModel(pomPath, repository, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(chain) != 1 {
		t.Fatalf("expected only the module POM in the chain, got %d models", len(chain))
	}
}

// A parent inside the scan root is still followed.
func TestParentRelativePathWithinRootStillWorks(t *testing.T) {
	root := t.TempDir()
	repository := filepath.Join(root, "repo")
	writeParent := func(path string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		content := "<project><modelVersion>4.0.0</modelVersion><groupId>g</groupId><artifactId>parent</artifactId><version>1</version>" +
			"<properties><managed.version>9.9</managed.version></properties></project>"
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeParent(filepath.Join(root, "parent", "pom.xml"))
	pomPath := filepath.Join(root, "app", "pom.xml")
	if err := os.MkdirAll(filepath.Dir(pomPath), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "<project><modelVersion>4.0.0</modelVersion><groupId>g</groupId>" +
		"<parent><groupId>g</groupId><artifactId>parent</artifactId><version>1</version><relativePath>../parent</relativePath></parent>" +
		"<artifactId>app</artifactId><version>1</version></project>"
	if err := os.WriteFile(pomPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	resolver := &Resolver{LocalRepository: repository}
	chain, properties, _, _, err := resolver.loadModel(pomPath, repository, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(chain) != 2 {
		t.Fatalf("expected module + parent in the chain, got %d", len(chain))
	}
	if properties["managed.version"] != "9.9" {
		t.Fatalf("parent properties not inherited: %v", properties)
	}
}
