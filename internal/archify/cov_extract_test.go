package archify

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

type covArchifyZipEntry struct {
	name  string
	body  string
	zeros int64
	mode  os.FileMode
}

type covArchifyZeroReader struct{}

func (covArchifyZeroReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0
	}
	return len(p), nil
}

func covArchifyZipReader(t *testing.T, entries []covArchifyZipEntry) *zip.Reader {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, entry := range entries {
		header := &zip.FileHeader{Name: entry.name, Method: zip.Deflate}
		mode := entry.mode
		if mode == 0 {
			mode = 0o644
		}
		header.SetMode(mode)
		entryWriter, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatalf("create zip entry %q: %v", entry.name, err)
		}
		if entry.zeros > 0 {
			if _, err := io.CopyN(entryWriter, covArchifyZeroReader{}, entry.zeros); err != nil {
				t.Fatalf("write zero zip entry %q: %v", entry.name, err)
			}
		} else if entry.body != "" {
			if _, err := io.WriteString(entryWriter, entry.body); err != nil {
				t.Fatalf("write zip entry %q: %v", entry.name, err)
			}
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close zip writer: %v", err)
	}
	reader, err := zip.NewReader(bytes.NewReader(buffer.Bytes()), int64(buffer.Len()))
	if err != nil {
		t.Fatalf("open in-memory zip: %v", err)
	}
	return reader
}

func TestCovArchifyPackagePathNormalizedTraversal(t *testing.T) {
	cases := []struct {
		name    string
		want    string
		wantOK  bool
		wantErr bool
	}{
		{name: `archify\..\escape.txt`, wantErr: true},
		{name: `archify/a\..\..\escape.txt`, wantErr: true},
		{name: "./archify/", wantErr: true},
		{name: "archify-old/bin/archify.mjs"},
		{name: "archify/a/./b.mjs", want: "a/./b.mjs", wantOK: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok, err := packagePath(tc.name)
			if got != tc.want || ok != tc.wantOK || (err != nil) != tc.wantErr {
				t.Errorf("packagePath(%q) = %q, %v, %v; want %q, %v, err=%v", tc.name, got, ok, err, tc.want, tc.wantOK, tc.wantErr)
			}
		})
	}
}

func TestCovArchifyExtractSkipsNonRegularEntries(t *testing.T) {
	target := t.TempDir()
	reader := covArchifyZipReader(t, []covArchifyZipEntry{
		{name: "archify/bin/archify.mjs", body: "cli\n"},
		{name: "archify/LICENSE", body: "license\n"},
		{name: "README.md", body: "outside\n"},
		{name: "archify/empty/", mode: os.ModeDir | 0o755},
		{name: "archify/link", body: "../../outside", mode: os.ModeSymlink | 0o777},
	})
	if err := extract(reader, target); err != nil {
		t.Fatalf("extract: %v", err)
	}
	for _, relative := range []string{"bin/archify.mjs", "LICENSE"} {
		if _, err := os.Stat(filepath.Join(target, packageDir, filepath.FromSlash(relative))); err != nil {
			t.Errorf("regular entry %s was not extracted: %v", relative, err)
		}
	}
	for _, path := range []string{
		filepath.Join(target, "README.md"),
		filepath.Join(target, packageDir, "empty"),
		filepath.Join(target, packageDir, "link"),
	} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("skipped entry %s exists: %v", path, err)
		}
	}
}

func TestCovArchifyExtractRejectsDuplicateEntries(t *testing.T) {
	target := t.TempDir()
	reader := covArchifyZipReader(t, []covArchifyZipEntry{
		{name: "archify/bin/archify.mjs", body: "first\n"},
		{name: "archify/bin/archify.mjs", body: "second\n"},
	})
	err := extract(reader, target)
	if err == nil || !strings.Contains(err.Error(), "cannot write") {
		t.Fatalf("extract duplicate error = %v, want exclusive-write failure", err)
	}
	data, readErr := os.ReadFile(CliFile(target))
	if readErr != nil {
		t.Fatalf("read first duplicate: %v", readErr)
	}
	if string(data) != "first\n" {
		t.Errorf("duplicate extraction changed first file to %q", data)
	}
}

func TestCovArchifyExtractRejectsUnsafePaths(t *testing.T) {
	for _, name := range []string{
		"archify/../../cov-escape.txt",
		`archify\..\..\cov-escape.txt`,
		"archify//cov-escape.txt",
		"archify/a/../../../cov-escape.txt",
	} {
		t.Run(name, func(t *testing.T) {
			target := t.TempDir()
			reader := covArchifyZipReader(t, []covArchifyZipEntry{
				{name: name, body: "evil\n"},
				{name: "archify/bin/archify.mjs", body: "cli\n"},
			})
			err := extract(reader, target)
			if err == nil || !strings.Contains(err.Error(), "unsafe path") {
				t.Fatalf("extract error = %v, want unsafe path refusal", err)
			}
			for _, path := range []string{
				filepath.Join(filepath.Dir(target), "cov-escape.txt"),
				filepath.Join(target, "cov-escape.txt"),
			} {
				if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
					t.Errorf("unsafe entry created %s: %v", path, statErr)
				}
			}
		})
	}
}

func TestCovArchifyExtractRejectsDriveQualifiedPathOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("drive-qualified paths are only absolute on Windows")
	}
	target := t.TempDir()
	reader := covArchifyZipReader(t, []covArchifyZipEntry{
		{name: "archify/C:/cov-escape.txt", body: "evil\n"},
		{name: "archify/bin/archify.mjs", body: "cli\n"},
	})
	if err := extract(reader, target); err == nil || !strings.Contains(err.Error(), "unsafe path") {
		t.Fatalf("extract error = %v, want drive-path containment refusal", err)
	}
}

func TestCovArchifyExtractEnforcesFileSizeLimit(t *testing.T) {
	reader := covArchifyZipReader(t, []covArchifyZipEntry{{name: "archify/bin/archify.mjs", zeros: maxFileBytes + 1}})
	if err := extract(reader, t.TempDir()); err == nil || !strings.Contains(err.Error(), "larger than expected") {
		t.Fatalf("extract error = %v, want per-file size refusal", err)
	}
}

func TestCovArchifyExtractEnforcesTotalSizeLimit(t *testing.T) {
	entries := make([]covArchifyZipEntry, 5)
	entries[0] = covArchifyZipEntry{name: "archify/bin/archify.mjs", zeros: maxFileBytes}
	for i := 1; i < len(entries); i++ {
		entries[i] = covArchifyZipEntry{name: "archify/blob-" + strconv.Itoa(i), zeros: maxFileBytes}
	}
	reader := covArchifyZipReader(t, entries)
	target := t.TempDir()
	if err := extract(reader, target); err == nil || !strings.Contains(err.Error(), "larger than expected") {
		t.Fatalf("extract error = %v, want aggregate size refusal", err)
	}
	if _, err := os.Stat(filepath.Join(target, packageDir, "blob-4")); !os.IsNotExist(err) {
		t.Errorf("entry over the aggregate limit was written: %v", err)
	}
}

func TestCovArchifyExtractRequiresCLIAndPackageContent(t *testing.T) {
	t.Run("missing CLI", func(t *testing.T) {
		reader := covArchifyZipReader(t, []covArchifyZipEntry{{name: "archify/LICENSE", body: "license\n"}})
		if err := extract(reader, t.TempDir()); err == nil || !strings.Contains(err.Error(), "does not contain archify/bin/archify.mjs") {
			t.Fatalf("extract error = %v, want missing CLI refusal", err)
		}
	})
	t.Run("empty package with preexisting CLI", func(t *testing.T) {
		target := t.TempDir()
		covArchifyWriteFixture(t, CliFile(target), "existing\n")
		reader := covArchifyZipReader(t, []covArchifyZipEntry{{name: "README.md", body: "outside\n"}})
		if err := extract(reader, target); err == nil || !strings.Contains(err.Error(), "empty") {
			t.Fatalf("extract error = %v, want empty package refusal", err)
		}
	})
}

func TestCovArchifyWriteFileFailures(t *testing.T) {
	t.Run("unreadable entry", func(t *testing.T) {
		reader := covArchifyZipReader(t, []covArchifyZipEntry{{name: "archify/bin/archify.mjs", body: "cli\n"}})
		reader.File[0].Method = 99
		err := writeFile(filepath.Join(t.TempDir(), "out.mjs"), reader.File[0])
		if err == nil || !strings.Contains(err.Error(), "cannot read") {
			t.Fatalf("writeFile error = %v, want entry-open failure", err)
		}
	})
	t.Run("truncated entry", func(t *testing.T) {
		reader := covArchifyZipReader(t, []covArchifyZipEntry{{name: "archify/bin/archify.mjs", body: "cli\n"}})
		reader.File[0].UncompressedSize64++
		err := writeFile(filepath.Join(t.TempDir(), "out.mjs"), reader.File[0])
		if err == nil || !strings.Contains(err.Error(), "cannot write") {
			t.Fatalf("writeFile error = %v, want short-copy failure", err)
		}
	})
	t.Run("existing destination", func(t *testing.T) {
		reader := covArchifyZipReader(t, []covArchifyZipEntry{{name: "archify/bin/archify.mjs", body: "new\n"}})
		destination := filepath.Join(t.TempDir(), "out.mjs")
		covArchifyWriteFixture(t, destination, "old\n")
		err := writeFile(destination, reader.File[0])
		if err == nil || !strings.Contains(err.Error(), "cannot write") {
			t.Fatalf("writeFile error = %v, want exclusive-create failure", err)
		}
		data, readErr := os.ReadFile(destination)
		if readErr != nil || string(data) != "old\n" {
			t.Errorf("existing destination changed to %q, %v", data, readErr)
		}
	})
}

func TestCovArchifyExtractReportsDestinationFailure(t *testing.T) {
	target := filepath.Join(t.TempDir(), "regular-file")
	covArchifyWriteFixture(t, target, "not a directory\n")
	reader := covArchifyZipReader(t, []covArchifyZipEntry{{name: "archify/bin/archify.mjs", body: "cli\n"}})
	if err := extract(reader, target); err == nil {
		t.Fatal("extract succeeded with a regular file as its target")
	}
}
