package java

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestCovJavaExtractSourcesRejectsAnInvalidArchive(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "broken-sources.jar")
	if err := os.WriteFile(source, []byte("not a zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(root, "out")
	if err := ExtractSources(source, destination); err == nil || !strings.Contains(err.Error(), "cannot read the sources jar") {
		t.Fatalf("invalid sources archive error = %v", err)
	}
	if SourcesExtracted(destination) {
		t.Fatal("an invalid archive must not leave a ready marker")
	}
}

func TestCovJavaExtractSourceEntryRejectsUnsafePaths(t *testing.T) {
	for _, name := range []string{
		"../escape.java",
		`..\escape.java`,
		"/absolute.java",
		`C:\escape.java`,
		"safe/../../escape.java",
	} {
		t.Run(name, func(t *testing.T) {
			entry := &zip.File{FileHeader: zip.FileHeader{Name: name}}
			written, err := extractSourceEntry(entry, t.TempDir(), maxSourceTotalBytes)
			if err == nil || written != 0 {
				t.Fatalf("unsafe entry %q returned written=%d, err=%v", name, written, err)
			}
		})
	}
}

func TestCovJavaExtractSourceEntrySkipsUnsupportedAndBoundedEntries(t *testing.T) {
	tests := []struct {
		name    string
		entry   *zip.File
		budget  int64
		wantErr bool
	}{
		{name: "directory", entry: &zip.File{FileHeader: zip.FileHeader{Name: "folder/"}}, budget: 100},
		{name: "binary", entry: &zip.File{FileHeader: zip.FileHeader{Name: "image.png"}}, budget: 100},
		{name: "metadata", entry: &zip.File{FileHeader: zip.FileHeader{Name: "META-INF/config.xml"}}, budget: 100},
		{name: "declared file too large", entry: &zip.File{FileHeader: zip.FileHeader{Name: "Large.java", UncompressedSize64: maxSourceFileBytes + 1}}, budget: maxSourceTotalBytes},
		{name: "aggregate budget", entry: &zip.File{FileHeader: zip.FileHeader{Name: "A.java", UncompressedSize64: 10}}, budget: 9, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			written, err := extractSourceEntry(test.entry, t.TempDir(), test.budget)
			if test.wantErr {
				if err == nil || !strings.Contains(err.Error(), "too large") {
					t.Fatalf("error = %v, want aggregate size error", err)
				}
				return
			}
			if err != nil || written != 0 {
				t.Fatalf("skipped entry returned written=%d, err=%v", written, err)
			}
		})
	}
}

func TestCovJavaExtractSourcesNormalizesNamesAndReplacesStaleOutput(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "sources.jar")
	writeZip(t, source, map[string]string{
		`com\acme\Upper.JAVA`: "package com.acme; class Upper {}",
		"com/acme/notes.txt":  "notes",
	})
	destination := filepath.Join(root, "out")
	write(t, filepath.Join(destination, "stale.txt"), "stale")
	if err := ExtractSources(source, destination); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{filepath.Join("com", "acme", "Upper.JAVA"), filepath.Join("com", "acme", "notes.txt")} {
		if !isFile(filepath.Join(destination, name)) {
			t.Errorf("normalized source %q was not extracted", name)
		}
	}
	if isFile(filepath.Join(destination, "stale.txt")) {
		t.Fatal("a stale interrupted extraction must be replaced")
	}
	if !SourcesExtracted(destination) {
		t.Fatal("the completed extraction is not marked ready")
	}
}

func TestCovJavaArtifactPathValidatesCoordinatesAndClassifier(t *testing.T) {
	for _, args := range [][4]string{
		{"", "g", "a", "1"},
		{"repo", "", "a", "1"},
		{"repo", "g", "", "1"},
		{"repo", "g", "a", ""},
	} {
		if got := ArtifactPath(args[0], args[1], args[2], args[3], ""); got != "" {
			t.Errorf("ArtifactPath(%q) = %q, want empty", args, got)
		}
	}
	got := ArtifactPath("repo", "com.acme", "lib", "1.0", "sources")
	want := filepath.Join("repo", "com", "acme", "lib", "1.0", "lib-1.0-sources.jar")
	if got != want {
		t.Fatalf("ArtifactPath() = %q, want %q", got, want)
	}
}

func TestCovJavaProjectCoordinateRequiresGroupAndArtifact(t *testing.T) {
	root := t.TempDir()
	for name, content := range map[string]string{
		"no-group.xml":     `<project><artifactId>app</artifactId></project>`,
		"no-artifact.xml":  `<project><groupId>com.acme</groupId></project>`,
		"missing-file.xml": "",
	} {
		path := filepath.Join(root, name)
		if content != "" {
			write(t, path, content)
		}
		if got := ProjectCoordinate(path); got != "" {
			t.Errorf("ProjectCoordinate(%s) = %q, want empty", name, got)
		}
	}
}

func TestCovJavaMergeLibrariesSortsDirectCoordinates(t *testing.T) {
	refs := []LibraryRef{
		{GroupID: "z", ArtifactID: "last", Version: "1", Direct: true},
		{GroupID: "a", ArtifactID: "first", Version: "1", Direct: true},
	}
	libraries := MergeLibraries(refs, nil, t.TempDir())
	if len(libraries) != 2 || libraries[0].Coordinate() != "a:first:1" || libraries[1].Coordinate() != "z:last:1" {
		t.Fatalf("direct libraries are not sorted: %+v", libraries)
	}
}

func TestCovJavaGradleArtifactPathSupportsDirectAndRejectsInvalidInputs(t *testing.T) {
	for _, args := range [][4]string{{"", "g", "a", "1"}, {"home", "", "a", "1"}, {"home", "g", "", "1"}, {"home", "g", "a", ""}} {
		if got := GradleArtifactPath(args[0], args[1], args[2], args[3], ""); got != "" {
			t.Errorf("GradleArtifactPath(%q) = %q, want empty", args, got)
		}
	}
	t.Run("direct file", func(t *testing.T) {
		home := t.TempDir()
		base := filepath.Join(home, "caches", "modules-2", "files-2.1", "g", "a", "1")
		jar := filepath.Join(base, "a-1.jar")
		write(t, jar, "jar")
		if got := GradleArtifactPath(home, "g", "a", "1", ""); got != jar {
			t.Fatalf("direct Gradle artifact = %q, want %q", got, jar)
		}
	})
	t.Run("non directory cache entries", func(t *testing.T) {
		home := t.TempDir()
		base := filepath.Join(home, "caches", "modules-2", "files-2.1", "g", "a", "1")
		write(t, filepath.Join(base, "plain-file"), "not a directory")
		if err := os.MkdirAll(filepath.Join(base, "empty-hash"), 0o755); err != nil {
			t.Fatal(err)
		}
		if got := GradleArtifactPath(home, "g", "a", "1", ""); got != "" {
			t.Fatalf("artifact without a jar = %q, want empty", got)
		}
	})
}

func TestCovJavaGradleUserHomeIgnoresBlankValues(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("no user home available: %v", err)
	}
	if got := GradleUserHome([]string{" gradle_user_home = "}); got != filepath.Join(home, ".gradle") {
		t.Fatalf("blank Gradle home = %q, want default", got)
	}
	if got := GradleUserHome([]string{" gradle_user_home = /tmp/gradle "}); got != "/tmp/gradle" {
		t.Fatalf("case-insensitive Gradle home = %q", got)
	}
}

func covJavaFirstZipEntry(t *testing.T, path string) *zip.File {
	t.Helper()
	reader, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.Close() }) // read-only archive
	if len(reader.File) != 1 {
		t.Fatalf("fixture has %d entries, want one", len(reader.File))
	}
	return reader.File[0]
}

func TestCovJavaExtractSourcesEnforcesEntryCountAndDestinationParent(t *testing.T) {
	t.Run("entry count", func(t *testing.T) {
		root := t.TempDir()
		entries := make([]covJavaZipEntry, maxSourceEntries+1)
		for index := range entries {
			entries[index].name = strconv.Itoa(index) + ".txt"
		}
		source := filepath.Join(root, "many-sources.jar")
		covJavaWriteJar(t, source, entries)
		if err := ExtractSources(source, filepath.Join(root, "out")); err == nil || !strings.Contains(err.Error(), "more than") {
			t.Fatalf("entry-count error = %v", err)
		}
	})
	t.Run("destination parent is a file", func(t *testing.T) {
		root := t.TempDir()
		source := filepath.Join(root, "sources.jar")
		covJavaWriteJar(t, source, nil)
		parent := filepath.Join(root, "parent")
		if err := os.WriteFile(parent, []byte("file"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := ExtractSources(source, filepath.Join(parent, "out")); err == nil {
			t.Fatal("a destination below a regular file must be rejected")
		}
	})
}

func TestCovJavaExtractSourceEntryReturnsOpenAndFilesystemErrors(t *testing.T) {
	t.Run("unsupported compression", func(t *testing.T) {
		root := t.TempDir()
		source := filepath.Join(root, "sources.jar")
		writeZip(t, source, map[string]string{"A.java": "class A {}"})
		entry := covJavaFirstZipEntry(t, source)
		entry.Method = 99
		if written, err := extractSourceEntry(entry, t.TempDir(), maxSourceTotalBytes); err == nil || written != 0 {
			t.Fatalf("unsupported compression returned written=%d, err=%v", written, err)
		}
	})
	t.Run("parent path is a file", func(t *testing.T) {
		root := t.TempDir()
		source := filepath.Join(root, "sources.jar")
		writeZip(t, source, map[string]string{"blocked/A.java": "class A {}"})
		entry := covJavaFirstZipEntry(t, source)
		extractionRoot := t.TempDir()
		write(t, filepath.Join(extractionRoot, "blocked"), "regular file")
		if written, err := extractSourceEntry(entry, extractionRoot, maxSourceTotalBytes); err == nil || written != 0 {
			t.Fatalf("parent conflict returned written=%d, err=%v", written, err)
		}
	})
	t.Run("target is a directory", func(t *testing.T) {
		root := t.TempDir()
		source := filepath.Join(root, "sources.jar")
		writeZip(t, source, map[string]string{"A.java": "class A {}"})
		entry := covJavaFirstZipEntry(t, source)
		extractionRoot := t.TempDir()
		if err := os.MkdirAll(filepath.Join(extractionRoot, "A.java"), 0o755); err != nil {
			t.Fatal(err)
		}
		if written, err := extractSourceEntry(entry, extractionRoot, maxSourceTotalBytes); err == nil || written != 0 {
			t.Fatalf("directory target returned written=%d, err=%v", written, err)
		}
	})
}

func TestCovJavaExtractSourceEntryRejectsCorruptCompressedData(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "sources.jar")
	writeZip(t, source, map[string]string{"A.java": strings.Repeat("class A {}\n", 100)})
	entry := covJavaFirstZipEntry(t, source)
	entry.CompressedSize64 = 0
	if written, err := extractSourceEntry(entry, t.TempDir(), maxSourceTotalBytes); err == nil || written != 0 {
		t.Fatalf("corrupt compressed data returned written=%d, err=%v", written, err)
	}
}
