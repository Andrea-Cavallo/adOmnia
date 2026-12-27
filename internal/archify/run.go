package archify

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

// AnalysisTimeout è il limite di una analisi: le repo grandi con l'adapter TypeScript
// bundled possono prendere diversi minuti.
const AnalysisTimeout = 15 * time.Minute

// maxHTMLBytes è il tetto della lettura del workbench HTML per il pannello in-app.
const maxHTMLBytes = 64 << 20

// runLock serializza le analisi: due prepare sulla stessa cartella di output si pesterebbero
// i piedi, e una analisi alla volta è comunque il caso d'uso.
var runLock sync.Mutex

// Summary è il riassunto della receipt JSON che la CLI stampa su stdout.
type Summary struct {
	Findings int    `json:"findings"`
	Errors   int    `json:"errors"`
	Warnings int    `json:"warnings"`
	Infos    int    `json:"infos"`
	Language string `json:"language"`
	Adapter  string `json:"adapter"`
	Files    int    `json:"files"`
}

// Result è l'esito di una analisi vista da Diagram Studio.
type Result struct {
	Status     string  `json:"status"`
	HTMLPath   string  `json:"htmlPath"`
	OutDir     string  `json:"outDir"`
	DurationMs int64   `json:"durationMs"`
	Summary    Summary `json:"summary"`
}

// receipt è il JSON che `archify code-analysis prepare` stampa su stdout: una riga sola,
// con status ok e il path del workbench, oppure status error con le diagnostics.
type receipt struct {
	Status      string `json:"status"`
	Command     string `json:"command"`
	HTML        string `json:"html"`
	Diagnostics []struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"diagnostics"`
	Summary struct {
		Counts struct {
			Findings int `json:"findings"`
			Error    int `json:"error"`
			Warning  int `json:"warning"`
			Info     int `json:"info"`
		} `json:"counts"`
		Coverage struct {
			Language string `json:"language"`
			Adapter  string `json:"adapter"`
			Files    struct {
				Analyzed int `json:"analyzed"`
			} `json:"files"`
		} `json:"coverage"`
	} `json:"summary"`
}

// Analyze esegue `archify code-analysis prepare` su repoRoot e scrive il workbench in
// outDir (il file principale è outDir/analysis/repo.analysis.html). Richiede
// l'installazione gestita da adOmnia e Node.js 18+.
func Analyze(ctx context.Context, repoRoot, outDir string) (Result, error) {
	status, err := Detect()
	if err != nil {
		return Result{}, err
	}
	if !status.Installed {
		return Result{}, errors.New("Archify is not installed yet")
	}
	if !status.NodeFound {
		return Result{}, errors.New("Archify needs Node.js 18 or newer on the PATH to run the analysis")
	}
	if strings.TrimSpace(repoRoot) == "" || !filepath.IsAbs(repoRoot) {
		return Result{}, errors.New("select an absolute project folder")
	}
	if info, err := os.Stat(repoRoot); err != nil || !info.IsDir() {
		return Result{}, fmt.Errorf("cannot read the project folder %s", repoRoot)
	}

	runLock.Lock()
	defer runLock.Unlock()

	ctx, cancel := context.WithTimeout(ctx, AnalysisTimeout)
	defer cancel()
	started := time.Now()
	command := procutil.CommandContext(ctx, "node", status.CliFile, "code-analysis", "prepare", repoRoot, "--out", outDir)
	// adOmnia è local-first: il check degli aggiornamenti di Archify e il notice nelle
	// pagine generate restano disattivati quando la CLI gira dietro le quinte.
	command.Env = append(os.Environ(), "ARCHIFY_UPDATE_CHECK_DISABLED=1", "ARCHIFY_UPDATE_NOTICE_DISABLED=1")
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	runErr := command.Run()
	result := Result{OutDir: outDir, DurationMs: time.Since(started).Milliseconds()}
	parsed, parseErr := parseReceipt(stdout.String())
	if parseErr != nil {
		if ctx.Err() != nil {
			return result, fmt.Errorf("the Archify analysis timed out after %s", AnalysisTimeout)
		}
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		if len(detail) > 600 {
			detail = detail[:600] + "…"
		}
		if runErr != nil {
			return result, fmt.Errorf("the Archify analysis failed: %s", detail)
		}
		return result, fmt.Errorf("cannot read the Archify receipt: %w", parseErr)
	}
	if parsed.Status != "ok" {
		messages := make([]string, 0, len(parsed.Diagnostics))
		for _, diagnostic := range parsed.Diagnostics {
			messages = append(messages, diagnostic.Message)
		}
		if len(messages) == 0 {
			messages = append(messages, strings.TrimSpace(stderr.String()))
		}
		return result, fmt.Errorf("the Archify analysis failed: %s", strings.Join(messages, "; "))
	}
	result.Status = parsed.Status
	result.HTMLPath = parsed.HTML
	result.Summary = Summary{
		Findings: parsed.Summary.Counts.Findings,
		Errors:   parsed.Summary.Counts.Error,
		Warnings: parsed.Summary.Counts.Warning,
		Infos:    parsed.Summary.Counts.Info,
		Language: parsed.Summary.Coverage.Language,
		Adapter:  parsed.Summary.Coverage.Adapter,
		Files:    parsed.Summary.Coverage.Files.Analyzed,
	}
	if result.HTMLPath == "" {
		result.HTMLPath = filepath.Join(outDir, "analysis", "repo.analysis.html")
	}
	if _, err := os.Stat(result.HTMLPath); err != nil {
		return result, fmt.Errorf("the Archify analysis completed but the workbench was not written: %w", err)
	}
	return result, nil
}

// parseReceipt legge la receipt JSON dall'output della CLI: l'ultima riga non vuota che
// si decodifica come receipt del comando prepare.
func parseReceipt(output string) (receipt, error) {
	var lastErr error
	for line := range strings.SplitSeq(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var parsed receipt
		if err := json.Unmarshal([]byte(line), &parsed); err != nil {
			lastErr = err
			continue
		}
		if parsed.Command == "prepare" && parsed.Status != "" {
			return parsed, nil
		}
	}
	if lastErr != nil {
		return receipt{}, lastErr
	}
	return receipt{}, errors.New("no receipt found in the CLI output")
}

// ResultHTML legge il workbench HTML prodotto da Analyze dentro outDir. Il path non
// arriva dal frontend: è sempre <outDir>/analysis/repo.analysis.html.
func ResultHTML(outDir string) (string, error) {
	path := filepath.Join(outDir, "analysis", "repo.analysis.html")
	info, err := os.Stat(path)
	if err != nil {
		return "", errors.New("no Archify analysis result yet: run the analysis first")
	}
	if info.Size() > maxHTMLBytes {
		return "", fmt.Errorf("the Archify workbench is too large to show in the app (%d MB); open it from %s", info.Size()>>20, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("cannot read the Archify workbench: %w", err)
	}
	return string(data), nil
}

// OpenResult apre il workbench HTML con il browser predefinito del sistema operativo.
func OpenResult(outDir string) error {
	path := filepath.Join(outDir, "analysis", "repo.analysis.html")
	if _, err := os.Stat(path); err != nil {
		return errors.New("no Archify analysis result yet: run the analysis first")
	}
	var command *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		command = exec.Command("rundll32", "url.dll,FileProtocolHandler", path) // NOSONAR -- browser predefinito avviato per nome tramite PATH; il path è il file che l'utente ha appena generato
	case "darwin":
		command = exec.Command("open", path) // NOSONAR -- come sopra
	default:
		command = exec.Command("xdg-open", path) // NOSONAR -- come sopra
	}
	if err := command.Start(); err != nil {
		return fmt.Errorf("could not open the browser: %w", err)
	}
	go func() { _ = command.Wait() }()
	return nil
}
