package k6

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const (
	maxRunFiles      = 32
	maxRunFileBytes  = 16 * 1024 * 1024
	maxRunTotalBytes = 32 * 1024 * 1024
	runDirectoryMode = 0o700
	runFileMode      = 0o600
	summaryFileName  = "summary.json"
	reportFileName   = "report.html"
)

func validatedExportFiles(export ExportResult) ([]ExportFile, error) {
	if export.Error != "" {
		return nil, errors.New("k6 export contains an error")
	}
	if !validExportFilePath(export.FileName) {
		return nil, errors.New("invalid export file path")
	}
	files := export.Files
	if len(files) == 0 {
		files = []ExportFile{{Path: export.FileName, Content: export.Script}}
	}
	if len(files) > maxRunFiles {
		return nil, fmt.Errorf("k6 export exceeds %d files", maxRunFiles)
	}
	seen := make(map[string]bool, len(files))
	foundScript := false
	var totalBytes int64
	for _, file := range files {
		if !validExportFilePath(file.Path) {
			return nil, errors.New("invalid export file path")
		}
		if seen[file.Path] {
			return nil, errors.New("duplicate export file path")
		}
		seen[file.Path] = true
		foundScript = foundScript || file.Path == export.FileName
		if len(file.Content) > maxRunFileBytes {
			return nil, errors.New("k6 export file exceeds 16 MiB")
		}
		totalBytes += int64(len(file.Content))
	}
	if totalBytes > maxRunTotalBytes {
		return nil, errors.New("k6 export exceeds 32 MiB")
	}
	if !foundScript {
		return nil, errors.New("export script file is missing")
	}
	return slices.Clone(files), nil
}

func validExportFilePath(name string) bool {
	if name == "" || strings.TrimSpace(name) != name || strings.ContainsAny(name, "\\:\x00") {
		return false
	}
	clean := path.Clean(name)
	return clean == name && clean != "." && clean != ".." && !path.IsAbs(clean) && !strings.HasPrefix(clean, "../")
}

func createRunDirectory(files []ExportFile) (directory string, err error) {
	directory, err = os.MkdirTemp("", "adomnia-k6-*")
	if err != nil {
		return directory, fmt.Errorf("create k6 run directory: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(directory) // The caller has no run handle on preparation failures
		}
	}()
	if err = os.Chmod(directory, runDirectoryMode); err != nil {
		return directory, fmt.Errorf("secure k6 run directory: %w", err)
	}
	for _, file := range files {
		if err = writeRunFile(directory, file); err != nil {
			return directory, err
		}
	}
	return directory, nil
}

func writeRunFile(directory string, exportFile ExportFile) error {
	name := filepath.Join(directory, filepath.FromSlash(exportFile.Path))
	parent := filepath.Dir(name)
	if err := os.MkdirAll(parent, runDirectoryMode); err != nil {
		return fmt.Errorf("create export directory: %w", err)
	}
	if err := os.Chmod(parent, runDirectoryMode); err != nil {
		return fmt.Errorf("secure export directory: %w", err)
	}
	file, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, runFileMode)
	if err != nil {
		return fmt.Errorf("create export file: %w", err)
	}
	if _, err := io.WriteString(file, exportFile.Content); err != nil {
		_ = file.Close() // Preserve the write error during best-effort cleanup
		return fmt.Errorf("write export file: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close export file: %w", err)
	}
	if err := os.Chmod(name, runFileMode); err != nil {
		return fmt.Errorf("secure export file: %w", err)
	}
	return nil
}

func secureRunArtifacts(directory string) error {
	for _, name := range []string{summaryFileName, reportFileName} {
		artifact := filepath.Join(directory, name)
		info, err := os.Lstat(artifact)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("inspect k6 artifact: %w", err)
		}
		if !info.Mode().IsRegular() {
			return errors.New("k6 artifact is not a regular file")
		}
		if info.Mode().Perm() != runFileMode {
			if err := os.Chmod(artifact, runFileMode); err != nil {
				return fmt.Errorf("secure k6 artifact: %w", err)
			}
		}
	}
	return nil
}
