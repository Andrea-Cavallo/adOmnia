package codestudio

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/git"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/sdk"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

const (
	vcsQueryTimeout    = 10 * time.Second
	maxVCSHistory      = 100
	maxVCSChangedFiles = 2000
)

// VCSFileChange è un file modificato, con percorso relativo al progetto.
type VCSFileChange struct {
	RelativePath string `json:"relativePath"`
	Status       string `json:"status"`
	Staged       bool   `json:"staged"`
	Untracked    bool   `json:"untracked"`
	Conflicted   bool   `json:"conflicted"`
}

// VCSStatus descrive il repository Git che contiene il progetto, se esiste.
type VCSStatus struct {
	Repositories []string `json:"repositories"`
	Available    bool     `json:"available"`
	Reason       string   `json:"reason,omitempty"`
	RepoRoot     string   `json:"repoRoot,omitempty"`
	Branch       string   `json:"branch,omitempty"`
	// Head è l'hash dell'ultimo commit: quando cambia, i contenuti HEAD in cache vanno riletti.
	Head      string          `json:"head,omitempty"`
	Ahead     int             `json:"ahead"`
	Behind    int             `json:"behind"`
	Branches  []string        `json:"branches"`
	Changes   []VCSFileChange `json:"changes"`
	Conflicts int             `json:"conflicts"`
}

// VCSCommit è un commit della cronologia di un file.
type VCSCommit struct {
	Hash     string `json:"hash"`
	FullHash string `json:"fullHash"`
	Author   string `json:"author"`
	Date     string `json:"date"`
	Message  string `json:"message"`
}

// VCSBlameLine è l'autore di una riga del file su disco.
type VCSBlameLine struct {
	GitHubAuthor string `json:"githubAuthor,omitempty"`
	Line         int    `json:"line"`
	Hash         string `json:"hash"`
	Author       string `json:"author"`
	Date         string `json:"date"`
}

// repositoryRoot trova la radice del repository Git che contiene il progetto; stringa vuota se non c'è.
func repositoryRoot(projectRoot string) (string, error) {
	binary, err := exec.LookPath("git")
	if err != nil {
		return "", sdk.MissingTool("git is not installed or not in PATH")
	}
	ctx, cancel := context.WithTimeout(context.Background(), vcsQueryTimeout)
	defer cancel()
	command := procutil.CommandContext(ctx, binary, "rev-parse", "--show-toplevel")
	command.Dir = projectRoot
	configureProcess(command, false)
	output, err := command.Output()
	if err != nil {
		return "", nil
	}
	root := strings.TrimSpace(string(output))
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	return root, nil
}

// vcsPaths converte tra percorsi del progetto e del repository (il progetto può essere una sottocartella).
type vcsPaths struct {
	projectRoot string
	repoRoot    string
}

func (p vcsPaths) toRepo(relativePath string) (string, error) {
	absolute := filepath.Clean(filepath.Join(p.projectRoot, filepath.FromSlash(relativePath)))
	if err := ensureWithinRoot(p.projectRoot, absolute); err != nil {
		return "", err
	}
	if err := ensureWithinRoot(p.repoRoot, absolute); err != nil {
		return "", fmt.Errorf("file belongs to another Git repository")
	}
	owner, err := repositoryRoot(filepath.Dir(absolute))
	if err != nil {
		return "", err
	}
	if owner != "" && !samePath(owner, p.repoRoot) {
		return "", fmt.Errorf("file belongs to another Git repository")
	}
	relative, err := filepath.Rel(p.repoRoot, absolute)
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(relative), nil
}

// toProject restituisce il percorso relativo al progetto, o false se il file è fuori dal progetto.
func (p vcsPaths) toProject(repoPath string) (string, bool) {
	absolute := filepath.Join(p.repoRoot, filepath.FromSlash(repoPath))
	relative, err := filepath.Rel(p.projectRoot, absolute)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(relative), true
}

func (s *Service) vcsPaths(sessionID string) (Session, vcsPaths, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return Session{}, vcsPaths{}, err
	}
	roots, err := s.repositoryRoots(session)
	if err != nil {
		return Session{}, vcsPaths{}, err
	}
	root := s.selectedRepository(session, roots)
	if root == "" {
		return Session{}, vcsPaths{}, fmt.Errorf("the project is not in a Git repository")
	}
	return session, vcsPaths{projectRoot: session.Project.RealPath, repoRoot: root}, nil
}

// VCSStatus reads branch, changed files and local branches; it never performs network operations.
// It does not load history: `git log --all` on every save cost seconds for data only the Git panel
// shows (git.GetOverview).
func (s *Service) VCSStatus(sessionID string) (VCSStatus, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return VCSStatus{}, err
	}
	roots, err := s.repositoryRoots(session)
	if err != nil {
		return VCSStatus{Reason: err.Error(), Branches: []string{}, Changes: []VCSFileChange{}}, nil
	}
	root := s.selectedRepository(session, roots)
	if root == "" {
		return VCSStatus{Reason: "Not a Git repository", Branches: []string{}, Changes: []VCSFileChange{}}, nil
	}
	state, err := git.BranchState(root)
	if err != nil {
		return VCSStatus{}, err
	}
	paths := vcsPaths{projectRoot: session.Project.RealPath, repoRoot: root}
	status := VCSStatus{
		Repositories: roots,
		Available:    true, RepoRoot: root, Branch: state.Status.Branch, Head: state.Head,
		Ahead: state.Status.AheadCount, Behind: state.Status.BehindCount,
		Branches: []string{}, Changes: []VCSFileChange{},
	}
	status.Branches = state.Branches
	if status.Branches == nil {
		status.Branches = []string{}
	}
	for _, change := range state.Changes {
		if change.Conflicted {
			status.Conflicts++
		}
		relative, inside := paths.toProject(change.Path)
		if !inside || len(status.Changes) >= maxVCSChangedFiles {
			continue
		}
		status.Changes = append(status.Changes, VCSFileChange{
			RelativePath: relative, Status: change.Status, Staged: strings.TrimSpace(change.Index) != "" && change.Index != "?",
			Untracked: change.Index == "?", Conflicted: change.Conflicted,
		})
	}
	return status, nil
}

// VCSFileAtRevision restituisce il contenuto del file a una revisione (HEAD per il gutter diff); vuoto se non esisteva.
// Any other failure of Git is an error: an empty file would read as "this file has no history".
func (s *Service) VCSFileAtRevision(sessionID, relativePath, revision string) (string, error) {
	_, paths, err := s.vcsPathsForFile(sessionID, relativePath)
	if err != nil {
		return "", err
	}
	repoPath, err := paths.toRepo(relativePath)
	if err != nil {
		return "", err
	}
	if revision = strings.TrimSpace(revision); revision == "" || strings.HasPrefix(revision, "-") {
		return "", fmt.Errorf("invalid revision")
	}
	content, err := git.FileAtCommit(paths.repoRoot, revision, repoPath)
	if err != nil || content != "" || git.FileExistsAtCommit(paths.repoRoot, revision, repoPath) {
		return content, err
	}
	return "", git.ConfirmAbsentAtCommit(paths.repoRoot, revision, repoPath)
}

// VCSFileHistory elenca i commit che hanno toccato il file, seguendo i rename.
func (s *Service) VCSFileHistory(sessionID, relativePath string) ([]VCSCommit, error) {
	_, paths, err := s.vcsPathsForFile(sessionID, relativePath)
	if err != nil {
		return nil, err
	}
	repoPath, err := paths.toRepo(relativePath)
	if err != nil {
		return nil, err
	}
	commits, err := git.FileHistory(paths.repoRoot, repoPath, maxVCSHistory)
	if err != nil {
		return nil, err
	}
	return vcsCommits(commits), nil
}

// VCSLineHistory elenca i commit che hanno modificato le righe start..end (1-based) del file salvato.
func (s *Service) VCSLineHistory(sessionID, relativePath string, start, end int) ([]VCSCommit, error) {
	_, paths, err := s.vcsPathsForFile(sessionID, relativePath)
	if err != nil {
		return nil, err
	}
	repoPath, err := paths.toRepo(relativePath)
	if err != nil {
		return nil, err
	}
	commits, err := git.LineHistory(paths.repoRoot, repoPath, start, end, maxVCSHistory)
	if err != nil {
		return nil, err
	}
	return vcsCommits(commits), nil
}

func vcsCommits(commits []git.CommitInfo) []VCSCommit {
	result := make([]VCSCommit, 0, len(commits))
	for _, commit := range commits {
		result = append(result, VCSCommit{Hash: commit.Hash, FullHash: commit.FullHash, Author: commit.Author, Date: commit.Date, Message: commit.Message})
	}
	return result
}

// VCSPatchLines restituisce, per file Go del progetto, le righe aggiunte o modificate dal merge-base
// con base (incluse le modifiche non committate): il perimetro di una pull request. Le sole
// cancellazioni non hanno righe da coprire e vengono omesse.
func (s *Service) VCSPatchLines(sessionID, base string) (map[string][]git.LineRange, error) {
	_, paths, err := s.vcsPaths(sessionID)
	if err != nil {
		return nil, err
	}
	changed, err := git.ChangedLinesSince(paths.repoRoot, base)
	if err != nil {
		return nil, err
	}
	result := map[string][]git.LineRange{}
	for repoPath, ranges := range changed {
		relative, ok := paths.toProject(repoPath)
		if !ok {
			continue
		}
		for _, changedRange := range ranges {
			if !changedRange.Deletion {
				result[relative] = append(result[relative], changedRange)
			}
		}
	}
	return result, nil
}

// GitHub noreply addresses encode a public user ID or, on older commits,
// just a login. Do not send personal email addresses to the webview.
var githubNoreply = regexp.MustCompile(`(?i)^(?:([1-9][0-9]{0,19})\+)?([a-z0-9][a-z0-9-]{0,38})(?:\[bot\])?@users\.noreply\.github\.com$`)

func githubAuthor(email string) string {
	match := githubNoreply.FindStringSubmatch(email)
	if match == nil {
		return ""
	}
	if match[1] != "" {
		return "id:" + match[1]
	}
	if strings.Contains(email, "[") {
		return ""
	}
	return "login:" + match[2]
}

// VCSBlame restituisce autore, commit e data di ogni riga del file salvato.
func (s *Service) VCSBlame(sessionID, relativePath string) ([]VCSBlameLine, error) {
	_, paths, err := s.vcsPathsForFile(sessionID, relativePath)
	if err != nil {
		return nil, err
	}
	repoPath, err := paths.toRepo(relativePath)
	if err != nil {
		return nil, err
	}
	lines, err := git.BlameLines(paths.repoRoot, repoPath)
	if err != nil {
		return nil, err
	}
	result := make([]VCSBlameLine, 0, len(lines))
	authors := make(map[string]string)
	for _, line := range lines {
		identity, ok := authors[line.Email]
		if !ok {
			identity = githubAuthor(line.Email)
			authors[line.Email] = identity
		}
		result = append(result, VCSBlameLine{GitHubAuthor: identity, Line: line.LineNumber, Hash: line.Hash, Author: line.Author, Date: line.Date})
	}
	return result, nil
}

// VCSCommitFiles registra solo i file indicati del progetto, dopo conferma esplicita nell'interfaccia.
func (s *Service) VCSCommitFiles(sessionID, message string, relativePaths []string) (git.CommitResult, error) {
	_, paths, err := s.vcsPaths(sessionID)
	if err != nil {
		return git.CommitResult{}, err
	}
	repoPaths := make([]string, 0, len(relativePaths))
	for _, relativePath := range relativePaths {
		repoPath, err := paths.toRepo(relativePath)
		if err != nil {
			return git.CommitResult{}, err
		}
		repoPaths = append(repoPaths, repoPath)
	}
	return git.CommitPaths(paths.repoRoot, message, repoPaths)
}

// VCSCheckout passa a un branch locale esistente; Git rifiuta se le modifiche locali andrebbero perse.
func (s *Service) VCSCheckout(sessionID, branch string) error {
	_, paths, err := s.vcsPaths(sessionID)
	if err != nil {
		return err
	}
	branch = strings.TrimSpace(branch)
	if branch == "" || strings.HasPrefix(branch, "-") {
		return fmt.Errorf("invalid branch name")
	}
	// Solo branch locali esistenti: "git checkout <nome>" su un nome di file ripristinerebbe il file.
	state, err := git.BranchState(paths.repoRoot)
	if err != nil {
		return err
	}
	if slices.Contains(state.Branches, branch) {
		return git.CheckoutBranch(paths.repoRoot, branch)
	}
	return fmt.Errorf("local branch %q not found", branch)
}

// VCSStage aggiunge o rimuove dall'index i percorsi selezionati, senza committare.
func (s *Service) VCSStage(sessionID string, relativePaths []string, staged bool) error {
	_, paths, err := s.vcsPaths(sessionID)
	if err != nil {
		return err
	}
	if len(relativePaths) == 0 {
		return fmt.Errorf("no file selected")
	}
	for _, relativePath := range relativePaths {
		repoPath, err := paths.toRepo(relativePath)
		if err != nil {
			return err
		}
		if staged {
			err = git.StageFile(paths.repoRoot, repoPath)
		} else {
			err = git.UnstageFile(paths.repoRoot, repoPath)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// VCSRevert ripristina i file tracciati da HEAD e rimuove i nuovi file dopo averli salvati
// nella Local History. La UI chiede conferma prima di chiamare questa operazione distruttiva.
func (s *Service) VCSRevert(sessionID string, relativePaths []string) error {
	_, paths, err := s.vcsPaths(sessionID)
	if err != nil {
		return err
	}
	if len(relativePaths) == 0 {
		return fmt.Errorf("no file selected")
	}
	for _, relativePath := range relativePaths {
		repoPath, err := paths.toRepo(relativePath)
		if err != nil {
			return err
		}
		existedAtHead := git.FileExistsAtCommit(paths.repoRoot, "HEAD", repoPath)
		_ = git.UnstageFile(paths.repoRoot, repoPath)
		if !existedAtHead {
			if err := s.DeletePath(sessionID, relativePath); err != nil {
				return err
			}
			continue
		}
		if err := git.RestoreFile(paths.repoRoot, repoPath); err != nil {
			return err
		}
	}
	return nil
}

// VCSPull aggiorna il branch corrente con rebase+autostash. È chiamato solo da un gesto esplicito.
func (s *Service) VCSPull(sessionID string) error {
	_, paths, err := s.vcsPaths(sessionID)
	if err != nil {
		return err
	}
	return git.Pull(paths.repoRoot, "")
}

// VCSPush pubblica il branch corrente su origin. È chiamato solo da un gesto esplicito.
func (s *Service) VCSPush(sessionID string) error {
	_, paths, err := s.vcsPaths(sessionID)
	if err != nil {
		return err
	}
	return git.Push(paths.repoRoot, "")
}
