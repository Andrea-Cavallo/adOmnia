package client

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Manifest is written next to the helpers by `wails3 task remote-ssh:build`; the desktop checks
// each helper against it before sending a single byte to a server.
type Manifest struct {
	Version string                 `json:"version"`
	Helpers map[string]HelperEntry `json:"helpers"` // key: linux-amd64, linux-arm64
}

// HelperEntry is one architecture's binary, path relative to the manifest.
type HelperEntry struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Bundle is a verified helper ready to transfer.
type Bundle struct {
	Version  string
	Arch     string
	Path     string // disk location; empty for helpers embedded in the executable
	SHA256   string
	Size     int64
	readFile func() ([]byte, error)
}

// ReadFile returns the exact bytes Install sends; Install re-checks their digest before transfer.
func (b Bundle) ReadFile() ([]byte, error) {
	if b.readFile != nil {
		return b.readFile()
	}
	return os.ReadFile(b.Path)
}

// InstallDir is the per-build directory under the remote home.
func (b Bundle) InstallDir() string { return ".adomnia-server/" + b.Version + "-" + b.SHA256[:12] }

// HelperSource resolves the helper of one server architecture. Disk (dev, tests) and embedded
// (release builds, internal/remotessh/helperbin) sources both implement it.
type HelperSource interface {
	For(arch string) (Bundle, error)
}

// MissingHelperError is the error a build without the helper of arch returns.
func MissingHelperError(arch string) *Error {
	return &Error{Code: CodeInstall, Message: "The Remote SSH helper for linux/" + arch + " is not bundled with this build. Run `wails3 task remote-ssh:build`."}
}

// BundleFromManifest verifies arch's entry against manifestData; open reads a manifest-relative
// path (disk directory or embedded filesystem). The digest is checked here and again in Install.
func BundleFromManifest(manifestData []byte, open func(name string) ([]byte, error), arch string) (Bundle, error) {
	var manifest Manifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return Bundle{}, &Error{Code: CodeInstall, Message: "The Remote SSH helper manifest is corrupt.", Detail: err.Error()}
	}
	entry, ok := manifest.Helpers["linux-"+arch]
	if !ok || len(entry.SHA256) != 64 || manifest.Version == "" {
		return Bundle{}, MissingHelperError(arch)
	}
	data, err := open(entry.Path)
	if err != nil {
		return Bundle{}, MissingHelperError(arch)
	}
	if sum := DigestBytes(data); sum != entry.SHA256 || int64(len(data)) != entry.Size {
		return Bundle{}, &Error{Code: CodeInstall, Message: "The bundled Remote SSH helper does not match its manifest; it was not sent. Rebuild it with `wails3 task remote-ssh:build`."}
	}
	return Bundle{
		Version: manifest.Version, Arch: arch, SHA256: entry.SHA256, Size: entry.Size,
		readFile: func() ([]byte, error) { return open(entry.Path) },
	}, nil
}

// Helpers locates the bundled helpers on disk: next to the executable (wails3 dev and the build
// output) or in ./bin/remote-ssh. Release builds prefer the embedded copy (helperbin.Source).
type Helpers struct{ Dir string }

// DefaultHelpers looks next to the executable, then in ./bin/remote-ssh (wails3 dev).
func DefaultHelpers() Helpers {
	if dir := os.Getenv("ADOMNIA_REMOTE_HELPERS"); dir != "" {
		return Helpers{Dir: dir}
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Join(filepath.Dir(exe), "remote-ssh")
		if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err == nil {
			return Helpers{Dir: dir}
		}
	}
	return Helpers{Dir: filepath.Join("bin", "remote-ssh")}
}

// For returns the helper for arch after checking its size and digest against the manifest.
func (h Helpers) For(arch string) (Bundle, error) {
	data, err := os.ReadFile(filepath.Join(h.Dir, "manifest.json"))
	if err != nil {
		return Bundle{}, MissingHelperError(arch)
	}
	var path string
	bundle, err := BundleFromManifest(data, func(name string) ([]byte, error) {
		path = filepath.Join(h.Dir, filepath.FromSlash(name))
		return os.ReadFile(path)
	}, arch)
	if err != nil {
		return Bundle{}, err
	}
	bundle.Path = path
	return bundle, nil
}

// FileDigest returns the hex SHA-256 and size of a file.
func FileDigest(path string) (string, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = file.Close() }() // read-only handle
	hash := sha256.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(hash.Sum(nil)), size, nil
}

// WriteManifest digests the helpers found under dir and writes dir/manifest.json.
func WriteManifest(dir, version string) error {
	manifest := Manifest{Version: version, Helpers: map[string]HelperEntry{}}
	for _, arch := range []string{"amd64", "arm64"} {
		rel := "linux-" + arch + "/adomnia-remote"
		sum, size, err := FileDigest(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return fmt.Errorf("helper linux/%s: %w", arch, err)
		}
		manifest.Helpers["linux-"+arch] = HelperEntry{Path: rel, SHA256: sum, Size: size}
	}
	data, err := json.Marshal(manifest, json.Deterministic(true))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0o600)
}
