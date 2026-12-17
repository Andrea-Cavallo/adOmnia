package codestudio

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/languages/java"
)

func TestQuarkusOfflineIndex(t *testing.T) {
	root, repo := t.TempDir(), t.TempDir()
	t.Setenv("MAVEN_OPTS", "-Dmaven.repo.local="+repo)
	writeTestFile(t, filepath.Join(root, "pom.xml"), `<project><groupId>app</groupId><artifactId>app</artifactId><version>1</version><dependencies><dependency><groupId>io.quarkus</groupId><artifactId>quarkus-example</artifactId><version>1</version></dependency></dependencies></project>`)
	writeSourcesJar(t, java.ArtifactPath(repo, "io.quarkus", "quarkus-example", "1", ""), map[string]string{"META-INF/quarkus-config-doc/quarkus-config-model.json": `{"configRoots":[{"items":[{"path":{"property":"quarkus.example.enabled"},"type":"boolean"}]}]}`})
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.PreviewQuarkusExtension(string(session.ID), "", "test"); err == nil || !strings.Contains(err.Error(), "authorize project tools") {
		t.Fatal("untrusted preview", err)
	}
	index, err := service.SpringIndex(string(session.ID))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range index.Properties {
		if p.Name == "quarkus.example.enabled" && p.Source == java.SourceMetadata {
			return
		}
	}
	t.Fatal("missing installed extension")
}
