// Package archify integra in Diagram Studio Archify (https://github.com/tt-a1i/archify,
// Apache-2.0): ne gestisce l'installazione su richiesta, a release pinnata e verificata,
// e l'esecuzione della CLI Node che analizza la codebase e produce il workbench HTML
// interattivo (Atlas, vista 3D, cicli di dipendenze, coupling, hotspot).
//
// Archify non è bundled nell'app: viene scaricato solo dopo conferma esplicita dell'utente
// nella cartella ~/.adomnia/archify, con i suoi file di licenza (LICENSE, LICENSE-MIT,
// NOTICE, THIRD_PARTY_NOTICES.md) al seguito. Per eseguire l'analisi serve Node.js 18+.
package archify

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

const (
	// Repository è il progetto di Archify.
	Repository = "github.com/tt-a1i/archify"
	// Version è la release installata: un asset mobile cambierebbe la CLI senza che l'utente lo veda.
	Version = "v3.4.0"
	// SHA256 è il digest pubblicato da GitHub per l'asset della release pinnata.
	SHA256 = "559015d0ad1e863ad381d6fe42c0b7362a966a5d3ac41b161681603213dfa799"

	markerFile    = ".adomnia-archify.json"
	packageDir    = "archify" // radice dentro lo zip e dentro la cartella di installazione
	cliRelative   = "bin/archify.mjs"
	maxFileBytes  = 32 << 20  // il file più grande della release pinnata è ~10 MB
	maxTotalBytes = 128 << 20 // la release pinnata estrae ~26 MB
)

var assetURL = "https://github.com/tt-a1i/archify/releases/download/" + Version + "/archify.zip"

// Status descrive l'installazione di Archify vista da adOmnia.
type Status struct {
	Installed bool `json:"installed"`
	// Managed: installata da adOmnia (aggiornabile); altrimenti è dell'utente e non va toccata.
	Managed    bool   `json:"managed"`
	Version    string `json:"version,omitempty"`
	Current    bool   `json:"current"`
	Dir        string `json:"dir"`
	PackageDir string `json:"packageDir"`
	CliFile    string `json:"cliFile"`
	// NodeFound: la CLI di Archify è Node; senza Node 18+ non può analizzare.
	NodeFound   bool   `json:"nodeFound"`
	NodeVersion string `json:"nodeVersion,omitempty"`
}

// InstallPlan è ciò che la conferma mostra prima del download.
type InstallPlan struct {
	Command string `json:"command"`
	Note    string `json:"note"`
	Dir     string `json:"dir"`
}

type marker struct {
	Repository string `json:"repository"`
	Version    string `json:"version"`
	SHA256     string `json:"sha256"`
}

// Dir è ~/.adomnia/archify: la cartella di installazione gestita da adOmnia. Il package
// estratto sta in Dir()/archify, il marker della versione installata sta in Dir().
func Dir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot find the home folder: %w", err)
	}
	return filepath.Join(home, ".adomnia", "archify"), nil
}

// CliFile è il path della CLI di Archify dentro l'installazione.
func CliFile(dir string) string {
	return filepath.Join(dir, packageDir, filepath.FromSlash(cliRelative))
}

// Detect legge lo stato senza modificare nulla.
func Detect() (Status, error) {
	dir, err := Dir()
	if err != nil {
		return Status{}, err
	}
	return detect(dir), nil
}

// detect legge lo stato dell'installazione nella cartella data.
func detect(dir string) Status {
	status := Status{Dir: dir, PackageDir: filepath.Join(dir, packageDir), CliFile: CliFile(dir)}
	if node, nodeErr := nodeVersion(); nodeErr == nil {
		status.NodeFound, status.NodeVersion = true, node
	}
	if info, err := os.Stat(status.CliFile); err != nil || !info.Mode().IsRegular() {
		return status
	}
	status.Installed = true
	if data, err := os.ReadFile(filepath.Join(dir, markerFile)); err == nil {
		var installed marker
		if json.Unmarshal(data, &installed) == nil && installed.Version != "" {
			status.Managed, status.Version = true, installed.Version
			status.Current = installed.Version == Version && installed.SHA256 == SHA256
		}
	}
	return status
}

// PlanInstall descrive il download che Install eseguirà.
func PlanInstall() (InstallPlan, error) {
	dir, err := Dir()
	if err != nil {
		return InstallPlan{}, err
	}
	return InstallPlan{
		Command: fmt.Sprintf("download %s %s archify.zip (sha256 verified) → %s", Repository, Version, dir),
		Note:    "Downloads Archify " + Version + " (Apache-2.0) from the official GitHub release, verifies its SHA-256 digest and extracts the archify package with its license files. Nothing runs during the install; the CLI runs only when you ask for a diagram. Node.js 18 or newer is required to run the analysis.",
		Dir:     dir,
	}, nil
}

// Install scarica la release pinnata, ne verifica il digest e sostituisce solo una copia
// gestita da adOmnia.
func Install(ctx context.Context) (Status, error) {
	current, err := Detect()
	if err != nil {
		return Status{}, err
	}
	if current.Installed && !current.Managed {
		return current, fmt.Errorf("%s already holds an Archify installation that adOmnia did not install; it is used as it is", current.Dir)
	}
	if !current.NodeFound {
		return current, errors.New("Archify needs Node.js 18 or newer on the PATH to run the analysis")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	parent := filepath.Dir(current.Dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return Status{}, fmt.Errorf("cannot create %s: %w", parent, err)
	}
	// Staging accanto alla destinazione: il rename finale resta sullo stesso volume.
	staging, err := os.MkdirTemp(parent, "archify.download-")
	if err != nil {
		return Status{}, fmt.Errorf("cannot prepare the download folder: %w", err)
	}
	defer func() { _ = os.RemoveAll(staging) }() // dopo il rename resta vuota o assente
	if err := downloadAndExtract(ctx, staging); err != nil {
		return Status{}, err
	}
	data, err := json.Marshal(marker{Repository: Repository, Version: Version, SHA256: SHA256})
	if err != nil {
		return Status{}, err
	}
	if err := os.WriteFile(filepath.Join(staging, markerFile), data, 0o644); err != nil {
		return Status{}, fmt.Errorf("cannot record the installed version: %w", err)
	}
	if err := os.RemoveAll(current.Dir); err != nil {
		return Status{}, fmt.Errorf("cannot replace the previous copy: %w", err)
	}
	if err := os.Rename(staging, current.Dir); err != nil {
		return Status{}, fmt.Errorf("cannot install Archify in %s: %w", current.Dir, err)
	}
	return Detect()
}

func downloadAndExtract(ctx context.Context, target string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, nil)
	if err != nil {
		return err
	}
	response, err := netpolicy.Client("archify-install", 0).Do(request)
	if err != nil {
		return fmt.Errorf("cannot download Archify: %w", err)
	}
	defer func() { _ = response.Body.Close() }() // corpo in sola lettura
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("cannot download Archify: GitHub answered %s", response.Status)
	}
	// Il digest va verificato sul file scaricato prima di estrarre qualsiasi cosa.
	archive, err := os.CreateTemp(target, "archify-*.zip")
	if err != nil {
		return fmt.Errorf("cannot stage the download: %w", err)
	}
	defer func() { _ = os.Remove(archive.Name()) }()
	digest := sha256.New()
	if _, err := io.Copy(io.MultiWriter(archive, digest), response.Body); err != nil {
		_ = archive.Close()
		return fmt.Errorf("cannot download Archify: %w", err)
	}
	if err := archive.Close(); err != nil {
		return fmt.Errorf("cannot stage the download: %w", err)
	}
	if sum := hex.EncodeToString(digest.Sum(nil)); sum != SHA256 {
		return fmt.Errorf("the downloaded archive does not match the pinned release digest (got %s)", sum)
	}
	reader, err := zip.OpenReader(archive.Name())
	if err != nil {
		return fmt.Errorf("the downloaded archive is not valid: %w", err)
	}
	defer func() { _ = reader.Close() }()
	return extract(&reader.Reader, target)
}

// extract copia i file regolari di <radice>/archify/ in target/archify, con percorsi e
// dimensioni controllati. I file di licenza viaggiano con la copia.
func extract(reader *zip.Reader, target string) error {
	total := int64(0)
	files := 0
	for _, entry := range reader.File {
		relative, ok, err := packagePath(entry.Name)
		if err != nil {
			return err
		}
		if !ok || entry.Mode()&os.ModeType != 0 {
			continue
		}
		if entry.UncompressedSize64 > maxFileBytes || total+int64(entry.UncompressedSize64) > maxTotalBytes {
			return fmt.Errorf("the downloaded archive is larger than expected (%s)", relative)
		}
		total += int64(entry.UncompressedSize64)
		destination := filepath.Join(target, packageDir, filepath.FromSlash(relative))
		if inside, err := filepath.Rel(filepath.Join(target, packageDir), destination); err != nil || !filepath.IsLocal(inside) {
			return fmt.Errorf("the downloaded archive has an unsafe path (%s)", relative)
		}
		if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
			return err
		}
		if err := writeFile(destination, entry); err != nil {
			return err
		}
		files++
	}
	if _, err := os.Stat(filepath.Join(target, packageDir, filepath.FromSlash(cliRelative))); err != nil {
		return fmt.Errorf("the downloaded archive does not contain archify/%s", cliRelative)
	}
	if files == 0 {
		return errors.New("the downloaded archive is empty")
	}
	return nil
}

// packagePath tiene solo i file dentro la radice archify/ dello zip e restituisce il
// percorso relativo a quella radice. Fuori dalla radice si salta (false, nil); un path
// pericoloso dentro la radice è un errore, non un file da saltare in silenzio.
func packagePath(name string) (string, bool, error) {
	clean := strings.TrimPrefix(strings.ReplaceAll(name, "\\", "/"), "./")
	parts := strings.SplitN(clean, "/", 2)
	if len(parts) != 2 || parts[0] != packageDir {
		return "", false, nil
	}
	relative := parts[1]
	if relative == "" || strings.HasPrefix(relative, "/") || relative == ".." || strings.HasPrefix(relative, "../") || strings.Contains(relative, "/../") || strings.HasSuffix(relative, "/..") {
		return "", false, fmt.Errorf("the downloaded archive has an unsafe path (%s)", name)
	}
	return relative, true, nil
}

func writeFile(destination string, entry *zip.File) error {
	source, err := entry.Open()
	if err != nil {
		return fmt.Errorf("cannot read %s from the archive: %w", entry.Name, err)
	}
	defer func() { _ = source.Close() }()
	file, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("cannot write %s: %w", filepath.Base(destination), err)
	}
	if _, err := io.CopyN(file, source, int64(entry.UncompressedSize64)); err != nil {
		_ = file.Close() // il file incompleto sparisce con la cartella di staging
		return fmt.Errorf("cannot write %s: %w", filepath.Base(destination), err)
	}
	return file.Close()
}

// nodeVersion restituisce la versione di Node.js sul PATH, solo se è almeno 18.
func nodeVersion() (string, error) {
	path, err := exec.LookPath("node")
	if err != nil {
		return "", err
	}
	output, err := procutil.Command(path, "--version").Output()
	if err != nil {
		return "", err
	}
	return parseNodeVersion(string(output))
}

// parseNodeVersion valida l'output di `node --version`: serve Node.js 18 o più recente.
func parseNodeVersion(output string) (string, error) {
	version := strings.TrimSpace(output)
	major, _, _ := strings.Cut(strings.TrimPrefix(version, "v"), ".")
	n, err := strconv.Atoi(major)
	if err != nil || n < 18 {
		return "", fmt.Errorf("Node.js 18 or newer is required (found %s)", version)
	}
	return version, nil
}
