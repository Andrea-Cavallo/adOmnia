package codestudio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/languages/golang"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

const baseCoverageTimeout = 10 * time.Minute

// BaseCoverage è la coverage degli stessi package misurata sul merge-base con il branch base,
// per confrontare il totale della pull request con quello di partenza.
type BaseCoverage struct {
	Base       string            `json:"base"`
	MergeBase  string            `json:"mergeBase"`
	Statements int               `json:"statements"`
	Covered    int               `json:"covered"`
	Percent    float64           `json:"percent"`
	Packages   []CoveragePackage `json:"packages"`
	// Missing sono i package che sul branch base non esistono (nuovi nella pull request).
	Missing []string `json:"missing"`
	// TestsFailed segnala test falliti sul base: la coverage resta valida ma va letta con cautela.
	TestsFailed bool `json:"testsFailed"`
}

// BaseBranchCoverage esegue `go test -coverprofile` sui package indicati (cartelle relative al
// progetto, come nel report corrente) in un worktree Git temporaneo al merge-base con base.
// Il working tree dell'utente non viene toccato; il worktree è rimosso alla fine.
func (s *Service) BaseBranchCoverage(sessionID, base string, packageDirs, buildTags []string) (BaseCoverage, error) {
	session, paths, err := s.vcsPaths(sessionID)
	if err != nil {
		return BaseCoverage{}, err
	}
	if session.Project.Authorization != AuthorizationPermitted {
		return BaseCoverage{}, errors.New("explicitly authorize the tools for this project")
	}
	base = strings.TrimSpace(base)
	if base == "" || strings.HasPrefix(base, "-") || strings.ContainsAny(base, " \t\r\n") {
		return BaseCoverage{}, fmt.Errorf("invalid base branch: %q", base)
	}
	if len(packageDirs) == 0 {
		return BaseCoverage{}, errors.New("no package in the coverage report")
	}
	ctx, cancel := context.WithTimeout(context.Background(), baseCoverageTimeout)
	defer cancel()
	mergeBase, err := gitOutput(ctx, paths.repoRoot, "merge-base", base, "HEAD")
	if err != nil {
		return BaseCoverage{}, fmt.Errorf("merge-base with %s not found: %w", base, err)
	}
	worktree, err := baseCoverageWorktreePath()
	if err != nil {
		return BaseCoverage{}, err
	}
	defer os.RemoveAll(filepath.Dir(worktree))
	if _, err := gitOutput(ctx, paths.repoRoot, "worktree", "add", "--detach", "--quiet", worktree, mergeBase); err != nil {
		return BaseCoverage{}, fmt.Errorf("temporary worktree not created: %w", err)
	}
	defer func() {
		_, _ = gitOutput(context.Background(), paths.repoRoot, "worktree", "remove", "--force", worktree)
		_ = os.RemoveAll(filepath.Dir(worktree))
	}()

	projectOffset, err := filepath.Rel(paths.repoRoot, paths.projectRoot)
	if err != nil {
		return BaseCoverage{}, err
	}
	baseProject := filepath.Join(worktree, projectOffset)
	result := BaseCoverage{Base: base, MergeBase: shortHash(mergeBase), Packages: []CoveragePackage{}, Missing: []string{}}
	byModule := map[string][]string{}
	for _, dir := range packageDirs {
		dir = path.Clean(filepath.ToSlash(dir))
		if dir == ".." || strings.HasPrefix(dir, "../") || path.IsAbs(dir) {
			return BaseCoverage{}, fmt.Errorf("package outside the project: %s", dir)
		}
		if !golang.HasGoFiles(filepath.Join(baseProject, filepath.FromSlash(dir))) {
			result.Missing = append(result.Missing, dir)
			continue
		}
		module := moduleForDir(session.Project.RealPath, goLayoutOf(session.Project).Modules, dir)
		byModule[module] = append(byModule[module], dir)
	}
	environment, err := s.toolchain.Environment(SessionID(sessionID), nil)
	if err != nil {
		return BaseCoverage{}, err
	}
	binary, err := s.toolchain.GoBinary(SessionID(sessionID))
	if err != nil {
		return BaseCoverage{}, err
	}
	for module, dirs := range byModule {
		report, failed, err := runBaseCoverage(ctx, binary, environment, baseProject, module, dirs, buildTags)
		if err != nil {
			return BaseCoverage{}, err
		}
		result.TestsFailed = result.TestsFailed || failed
		result.Statements += report.Statements
		result.Covered += report.Covered
		result.Packages = append(result.Packages, report.Packages...)
	}
	result.Percent = percent(result.Covered, result.Statements)
	sort.Slice(result.Packages, func(left, right int) bool {
		return result.Packages[left].ImportPath < result.Packages[right].ImportPath
	})
	sort.Strings(result.Missing)
	return result, nil
}

// baseCoverageWorktreePath prepara il path del worktree temporaneo: una directory
// temporanea appena creata da noi, con il worktree in un figlio che non esiste ancora.
// git worktree add lo crea lui: niente remove+ricreazione del path, quindi nessun
// altro processo puo' pre-posizionarvi un contenuto che verrebbe adottato (TOCTOU).
func baseCoverageWorktreePath() (string, error) {
	parent, err := os.MkdirTemp("", "adomnia-base-coverage-")
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, "wt"), nil
}

func runBaseCoverage(ctx context.Context, binary string, environment []string, baseProject, module string, dirs, buildTags []string) (CoverageReport, bool, error) {
	moduleDir := filepath.Join(baseProject, filepath.FromSlash(module))
	profile, err := newCoverageProfilePath()
	if err != nil {
		return CoverageReport{}, false, err
	}
	defer os.Remove(profile)
	arguments := []string{"test", "-count=1", "-coverprofile", profile}
	if len(buildTags) > 0 {
		arguments = append(arguments, "-tags", strings.Join(buildTags, ","))
	}
	for _, dir := range dirs {
		relative := strings.TrimPrefix(strings.TrimPrefix(dir, module), "/")
		if relative == "" || relative == "." {
			arguments = append(arguments, ".")
		} else {
			arguments = append(arguments, "./"+relative)
		}
	}
	command := procutil.CommandContext(ctx, binary, arguments...)
	command.Dir = moduleDir
	command.Env = environment
	configureProcess(command, false)
	var output bytes.Buffer
	command.Stdout, command.Stderr = &output, &output
	runErr := command.Run()
	if ctx.Err() != nil {
		return CoverageReport{}, false, errors.New("base branch coverage timed out")
	}
	data, readErr := os.ReadFile(profile)
	if readErr != nil || len(data) == 0 {
		message := strings.TrimSpace(output.String())
		if len(message) > 2000 {
			message = message[len(message)-2000:]
		}
		return CoverageReport{}, false, fmt.Errorf("go test on the base branch produced no coverage: %s", message)
	}
	report, err := buildCoverageReport(baseProject, module, golang.ReadModulePath(filepath.Join(moduleDir, "go.mod")), data)
	return report, runErr != nil, err
}

// moduleForDir restituisce la cartella (relativa al progetto) del modulo più interno che contiene dir.
func moduleForDir(projectRoot string, modules []GoModule, dir string) string {
	best, bestLength := ".", -1
	for _, module := range modules {
		relative := filepath.ToSlash(relativeWithin(projectRoot, module.Path))
		length := len(relative)
		if relative == "" || relative == "." {
			relative, length = ".", 0
		}
		contains := relative == "." || dir == relative || strings.HasPrefix(dir, relative+"/")
		if contains && length > bestLength {
			best, bestLength = relative, length
		}
	}
	return best
}

func gitOutput(ctx context.Context, dir string, arguments ...string) (string, error) {
	command := procutil.CommandContext(ctx, "git", arguments...)
	command.Dir = dir
	configureProcess(command, false)
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("%s", strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

func shortHash(hash string) string {
	if len(hash) > 12 {
		return hash[:12]
	}
	return hash
}
