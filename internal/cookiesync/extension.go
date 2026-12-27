package cookiesync

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	extensionassets "github.com/Andrea-Cavallo/adOmnia/internal/cookiesync/extension"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

// ExtensionInstallResult describes one prepared browser extension directory.
type ExtensionInstallResult struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	Browser string `json:"browser"`
	Error   string `json:"error,omitempty"`
}

// ExtensionInstaller writes embedded MV3 assets below BaseDir. Reveal is an
// optional desktop-owned callback, keeping file-manager integration out of this
// package.
type ExtensionInstaller struct {
	BaseDir string
	Version string
	Reveal  func(string) error
}

// NewExtensionInstaller creates an installer rooted at the application's local
// data directory. The version is stamped into each generated manifest.
func NewExtensionInstaller(baseDir, version string) *ExtensionInstaller {
	return &ExtensionInstaller{BaseDir: baseDir, Version: version}
}

// Install prepares a Chromium or Firefox copy and optionally reveals it using
// the desktop owner's file-manager callback.
func (i *ExtensionInstaller) Install(ctx context.Context, browser string) ExtensionInstallResult {
	ctx = installerContext(ctx)
	browser = strings.ToLower(strings.TrimSpace(browser))
	result := ExtensionInstallResult{Browser: browser, Version: extensionVersion(i.version())}
	dir, err := i.write(ctx, browser)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	result.Path = dir
	if i.Reveal != nil {
		if err := i.Reveal(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
			result.Error = fmt.Sprintf("the extension is ready in %s, but the folder could not be opened: %v", dir, err)
		}
	}
	return result
}

// RefreshInstalled rewrites only browser copies that already contain a
// manifest. A browser the user never installed is not created during startup.
func (i *ExtensionInstaller) RefreshInstalled(ctx context.Context) error {
	ctx = installerContext(ctx)
	var result error
	for _, browser := range []string{"chromium", "firefox"} {
		if err := ctx.Err(); err != nil {
			return err
		}
		dir, err := i.directory(browser)
		if err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			result = errors.Join(result, err)
			continue
		}
		if _, err := i.write(ctx, browser); err != nil {
			result = errors.Join(result, err)
		}
	}
	return result
}

func installerContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func (i *ExtensionInstaller) version() string {
	if i == nil {
		return ""
	}
	return i.Version
}

func (i *ExtensionInstaller) directory(browser string) (string, error) {
	if i == nil || strings.TrimSpace(i.BaseDir) == "" {
		return "", errors.New("the extension data directory is not configured")
	}
	if browser != "chromium" && browser != "firefox" {
		return "", fmt.Errorf("unknown browser %q", browser)
	}
	base, err := filepath.Abs(i.BaseDir)
	if err != nil {
		return "", fmt.Errorf("resolve the extension data directory: %w", err)
	}
	dir := filepath.Join(base, "browser-extension", browser)
	relative, err := filepath.Rel(base, dir)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", errors.New("the extension directory escapes its data directory")
	}
	return dir, nil
}

func (i *ExtensionInstaller) write(ctx context.Context, browser string) (string, error) {
	ctx = installerContext(ctx)
	dir, err := i.directory(browser)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := os.RemoveAll(dir); err != nil {
		return "", fmt.Errorf("clear the old extension copy: %w", err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create the extension directory: %w", err)
	}
	manifestSource := "manifest.json"
	if browser == "firefox" {
		manifestSource = "manifest.firefox.json"
	}
	err = fs.WalkDir(extensionassets.Files, ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() || name == "manifest.json" || name == "manifest.firefox.json" {
			return nil
		}
		if !fs.ValidPath(name) || path.Clean(name) != name {
			return fmt.Errorf("invalid embedded extension path %q", name)
		}
		data, err := extensionassets.Files.ReadFile(name)
		if err != nil {
			return err
		}
		target := filepath.Join(dir, filepath.FromSlash(name))
		relative, err := filepath.Rel(dir, target)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return errors.New("an extension asset escapes its destination")
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("create the extension asset directory: %w", err)
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return fmt.Errorf("write extension asset %s: %w", name, err)
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("copy the extension assets: %w", err)
	}
	raw, err := extensionassets.Files.ReadFile(path.Clean(manifestSource))
	if err != nil {
		return "", fmt.Errorf("read the extension manifest: %w", err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return "", fmt.Errorf("decode the extension manifest: %w", err)
	}
	manifest["version"] = extensionVersion(i.version())
	stamped, err := jsonutil.Marshal(manifest, jsontext.WithIndent("  "))
	if err != nil {
		return "", fmt.Errorf("encode the extension manifest: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), append(stamped, '\n'), 0o644); err != nil {
		return "", fmt.Errorf("write the extension manifest: %w", err)
	}
	return dir, nil
}

var extensionVersionPattern = regexp.MustCompile(`^\d+(\.\d+){0,3}`)

func extensionVersion(version string) string {
	clean := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if match := extensionVersionPattern.FindString(clean); match != "" {
		return match
	}
	return "0.0.0"
}
