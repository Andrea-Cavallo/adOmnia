package adomniacli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/securityintel"
	"github.com/Andrea-Cavallo/adOmnia/internal/securityintel/standard"
)

// projectScanDependencies checks the project's manifests (go.mod, pom.xml, Cargo.toml, Python) against
// public advisories with the engine of the app and of cmd/secscan. It starts no process, and, like
// secscan, ignores the repo's .adomnia/dependency-security.json: the agent may be scanning code it wrote.
func (s *mcpServer) projectScanDependencies(project string, offline bool) (string, error) {
	root, report, err := scanProjectDependencies(project, offline)
	if err != nil {
		return "", err
	}
	return jsonText(map[string]any{
		"project":  root,
		"summary":  report.Summary,
		"findings": len(report.Findings),
		"report":   securityintel.MarkdownReport(report),
	})
}

// collectionRunReport returns the run with its Markdown verification report; with a project it
// also scans the project's dependencies and lists the findings in the report.
func (s *mcpServer) collectionRunReport(summary RunSummary, project string, offline bool) (string, error) {
	dependencies := ""
	if strings.TrimSpace(project) != "" {
		_, report, err := scanProjectDependencies(project, offline)
		if err != nil {
			return "", fmt.Errorf("dependency scan: %w", err)
		}
		dependencies = securityintel.MarkdownSummary(report, "#### Findings")
	}
	return jsonText(map[string]any{
		"summary": summary,
		"report":  renderMarkdownReport(summary, dependencies),
	})
}

func scanProjectDependencies(project string, offline bool) (string, securityintel.ScanReport, error) {
	root := strings.TrimSpace(project)
	if root == "" {
		return "", securityintel.ScanReport{}, fmt.Errorf("project is required")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return "", securityintel.ScanReport{}, err
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return "", securityintel.ScanReport{}, fmt.Errorf("project is not a folder: %s", root)
	}
	cacheDirectory, err := os.UserCacheDir()
	if err != nil {
		cacheDirectory = os.TempDir()
	}
	engine, _ := standard.Engine(filepath.Join(cacheDirectory, "adomnia-secscan"), nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	report, err := engine.Scan(ctx, securityintel.ScanRequest{Root: root, Options: securityintel.ResolveOptions{Offline: offline}})
	return root, report, err
}
