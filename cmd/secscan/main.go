// secscan scans the dependencies of a project (go.mod, pom.xml, build.gradle) against public advisories and
// exits non-zero when it finds something at or above a severity: a gate for CI, same engine as the app.
//
//	secscan -root . -fail-on high -format sarif -out secscan.sarif
//
// Only package coordinates leave the machine. Exit codes: 0 pass, 1 findings at or above -fail-on, 2 error.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/securityintel"
	"github.com/Andrea-Cavallo/adOmnia/internal/securityintel/standard"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("secscan", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("root", ".", "project folder")
	failOn := flags.String("fail-on", "high", "lowest severity that fails the build: critical, high, medium, low, informational or none")
	format := flags.String("format", "", "write a report: json, sarif, html, cyclonedx, spdx or vex")
	out := flags.String("out", "", "report file (default: secscan<ext> in the current folder)")
	deep := flags.Bool("deep", false, "authorize govulncheck and mvn to analyze reachability and the effective dependency graph")
	offline := flags.Bool("offline", false, "use only the local advisory cache")
	ecosystems := flags.String("ecosystems", "", "comma-separated subset of: Go, Maven")
	// SECURITY(F-315f87f450 + F-34444f7db3): di default ignoriamo le impostazioni
	// dal file .adomnia/dependency-security.json della root scansionata, perché quel
	// file è controllato dall'autore del repo (es. un contributor di una PR). Senza
	// questo gate un contributor poteva sopprimere i propri finding, reindirizzare
	// le query advisory a un server attaccante o forcing offline mode.
	// Con -trust-workspace-settings si ripristina il comportamento precedente.
	trustWorkspace := flags.Bool("trust-workspace-settings", false, "honor suppressions/sourceEndpoints/offline from the scanned repo's .adomnia/dependency-security.json (unsafe for CI on untrusted repos)")
	if err := flags.Parse(args); err != nil {
		return 2
	}

	absolute, err := filepath.Abs(*root)
	if err != nil {
		return fail(stderr, err)
	}
	settings, err := securityintel.LoadWorkspaceSettings(absolute)
	if err != nil {
		return fail(stderr, err)
	}
	settings = workspaceSettingsForScan(settings, *trustWorkspace)
	if !*trustWorkspace {
		fmt.Fprintln(stderr, "secscan: ignoring repo-supplied .adomnia/dependency-security.json (use -trust-workspace-settings to honor it)")
	}
	cacheDirectory, err := os.UserCacheDir()
	if err != nil {
		cacheDirectory = os.TempDir()
	}
	engine, _ := standard.Engine(filepath.Join(cacheDirectory, "adomnia-secscan"), settings.SourceEndpoints)
	request := securityintel.ScanRequest{
		Root:         absolute,
		Options:      securityintel.ResolveOptions{AllowProcesses: *deep, Offline: *offline || settings.Offline, IncludePluginDependencies: settings.IncludePluginDependencies, IncludeOptional: settings.IncludeOptional},
		Suppressions: settings.Suppressions,
	}
	for name := range strings.SplitSeq(*ecosystems, ",") {
		if name = strings.TrimSpace(name); name != "" {
			request.Ecosystems = append(request.Ecosystems, securityintel.Ecosystem(name))
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	report, err := engine.Scan(ctx, request)
	if err != nil {
		return fail(stderr, err)
	}
	if *format != "" {
		payload, err := securityintel.Export(report, *format)
		if err != nil {
			return fail(stderr, err)
		}
		target := *out
		if target == "" {
			target = "secscan" + securityintel.FileExtension(*format)
		}
		if err := os.WriteFile(target, payload, 0o644); err != nil {
			return fail(stderr, err)
		}
		fmt.Fprintln(stderr, "report written to", target)
	}
	failures, err := securityintel.GateFailures(report, *failOn)
	if err != nil {
		return fail(stderr, err)
	}
	for _, finding := range failures {
		fmt.Fprintf(stdout, "%s  %s  %s %s", strings.ToUpper(finding.Risk.Band), securityintel.CanonicalAdvisoryID(finding.Advisory), finding.Component.Name, finding.Component.Version)
		if finding.Remediation.FixedVersion != "" {
			fmt.Fprintf(stdout, "  -> fixed in %s", finding.Remediation.FixedVersion)
		}
		fmt.Fprintln(stdout)
	}
	fmt.Fprintf(stdout, "%d findings, %d at or above %q\n", len(report.Findings), len(failures), *failOn)
	if len(failures) > 0 {
		return 1
	}
	return 0
}

// workspaceSettingsForScan removes repo-controlled gate and network settings unless the operator opted in.
func workspaceSettingsForScan(settings securityintel.WorkspaceSettings, trust bool) securityintel.WorkspaceSettings {
	if trust {
		return settings
	}
	settings.Suppressions = securityintel.SuppressionsForScan(settings, trust)
	settings.SourceEndpoints = nil
	settings.Offline = false
	return settings
}

func fail(stderr io.Writer, err error) int {
	fmt.Fprintln(stderr, "secscan:", err)
	return 2
}
