package git

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type SubmoduleInfo struct {
	Path  string `json:"path"`
	Hash  string `json:"hash"`
	State string `json:"state"`
}

func ListSubmodules(repoPath string) ([]SubmoduleInfo, error) {
	out, err := runGit(repoPath, "submodule", "status", "--recursive")
	if err != nil {
		// A repository without .gitmodules is a valid empty result.
		if !pathExists(repoPath + "/.gitmodules") {
			return []SubmoduleInfo{}, nil
		}
		return nil, err
	}
	items := []SubmoduleInfo{}
	for _, line := range splitLines(out) {
		if len(line) < 2 {
			continue
		}
		prefix := line[0]
		fields := strings.Fields(strings.TrimSpace(line[1:]))
		if len(fields) < 2 {
			continue
		}
		state := "ready"
		switch prefix {
		case '-':
			state = "uninitialized"
		case '+':
			state = "modified"
		case 'U':
			state = "conflict"
		}
		items = append(items, SubmoduleInfo{Path: fields[1], Hash: fields[0], State: state})
	}
	return items, nil
}

// validateSubmoduleURL rifiuta gli URL che git tratterebbe come opzioni o che usano
// transport pericolosi (file://, ext::). Con allowLocal sono ammessi anche i path
// locali, scelti direttamente dall'utente; gli URL letti dal .gitmodules del repository
// (contenuto non fidato), passati con allowLocal=false, accettano solo scheme di rete.
func validateSubmoduleURL(remoteURL string, allowLocal bool) error {
	remoteURL = strings.TrimSpace(remoteURL)
	if remoteURL == "" {
		return fmt.Errorf("submodule URL is empty")
	}
	if strings.HasPrefix(remoteURL, "-") {
		return fmt.Errorf("invalid submodule URL %q", remoteURL)
	}
	if scheme, _, found := strings.Cut(remoteURL, "://"); found {
		switch scheme {
		case "https", "http", "ssh", "git":
			return nil
		}
		return fmt.Errorf("unsupported submodule URL %q: use https://, ssh:// or git://", remoteURL)
	}
	if strings.Contains(remoteURL, "::") {
		return fmt.Errorf("unsupported submodule URL %q", remoteURL)
	}
	// Forma scp git@host:path.
	if at := strings.Index(remoteURL, "@"); at > 0 && strings.Contains(remoteURL[at:], ":") {
		return nil
	}
	if allowLocal {
		return nil
	}
	return fmt.Errorf("unsupported submodule URL %q: use https://, ssh:// or git://", remoteURL)
}

// submoduleURLs legge gli URL dichiarati nel .gitmodules del repository.
func submoduleURLs(repoPath string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(repoPath, ".gitmodules"))
	if err != nil {
		return nil, err
	}
	var urls []string
	for line := range strings.SplitSeq(string(data), "\n") {
		key, value, found := strings.Cut(strings.TrimSpace(line), "=")
		if !found || strings.TrimSpace(key) != "url" {
			continue
		}
		urls = append(urls, strings.TrimSpace(value))
	}
	return urls, nil
}

func AddSubmodule(repoPath, remoteURL, path, branch string) error {
	remoteURL, path, branch = strings.TrimSpace(remoteURL), strings.TrimSpace(path), strings.TrimSpace(branch)
	if remoteURL == "" || path == "" {
		return fmt.Errorf("submodule URL and path are required")
	}
	// L'URL e' scelto dall'utente: sono ammessi anche path locali (per quelli serve
	// protocol.file.allow=always su git recenti), mai scheme pericolosi o falsi flag.
	if err := validateSubmoduleURL(remoteURL, true); err != nil {
		return err
	}
	args := []string{"-c", "protocol.file.allow=always", "submodule", "add"}
	if branch != "" {
		args = append(args, "-b", branch)
	}
	_, err := runGit(repoPath, append(args, "--", remoteURL, path)...)
	return err
}

func UpdateSubmodules(repoPath, path string) error {
	// Gli URL arrivano dal .gitmodules del repository, contenuto non fidato: solo
	// scheme di rete, mai file://, ext:: o path locali. Niente override di protocol:
	// resta la protezione di default di git.
	urls, err := submoduleURLs(repoPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read .gitmodules: %w", err)
	}
	for _, url := range urls {
		if err := validateSubmoduleURL(url, false); err != nil {
			return err
		}
	}
	args := []string{"submodule", "update", "--init", "--recursive"}
	if path = strings.TrimSpace(path); path != "" {
		args = append(args, "--", path)
	}
	_, err = runGit(repoPath, args...)
	return err
}

func RemoveSubmodule(repoPath, path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("submodule path is required")
	}
	if _, err := runGit(repoPath, "submodule", "deinit", "-f", "--", path); err != nil {
		return err
	}
	_, err := runGit(repoPath, "rm", "-f", "--", path)
	return err
}

type WorktreeInfo struct {
	Path     string `json:"path"`
	Head     string `json:"head"`
	Branch   string `json:"branch"`
	Bare     bool   `json:"bare"`
	Detached bool   `json:"detached"`
}

func ListWorktrees(repoPath string) ([]WorktreeInfo, error) {
	out, err := runGit(repoPath, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	items := []WorktreeInfo{}
	current := WorktreeInfo{}
	flush := func() {
		if current.Path != "" {
			items = append(items, current)
			current = WorktreeInfo{}
		}
	}
	for line := range strings.SplitSeq(out, "\n") {
		if line == "" {
			flush()
			continue
		}
		switch {
		case strings.HasPrefix(line, "worktree "):
			current.Path = strings.TrimPrefix(line, "worktree ")
		case strings.HasPrefix(line, "HEAD "):
			current.Head = strings.TrimPrefix(line, "HEAD ")
		case strings.HasPrefix(line, "branch "):
			current.Branch = strings.TrimPrefix(line, "branch refs/heads/")
		case line == "bare":
			current.Bare = true
		case line == "detached":
			current.Detached = true
		}
	}
	flush()
	return items, nil
}

func AddWorktree(repoPath, path, branch string, createBranch bool) error {
	path, branch = strings.TrimSpace(path), strings.TrimSpace(branch)
	if path == "" {
		return fmt.Errorf("worktree path is required")
	}
	args := []string{"worktree", "add"}
	if createBranch {
		if branch == "" {
			return fmt.Errorf("new branch name is required")
		}
		args = append(args, "-b", branch, path)
	} else {
		args = append(args, path)
		if branch != "" {
			args = append(args, branch)
		}
	}
	_, err := runGit(repoPath, args...)
	return err
}

// AddDetachedWorktree checks ref out in a detached worktree at path (read-only analyses of
// another commit or branch, even one already checked out elsewhere).
func AddDetachedWorktree(repoPath, path, ref string) error {
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, " \t\n") {
		return fmt.Errorf("invalid revision %q", ref)
	}
	_, err := runGit(repoPath, "worktree", "add", "--detach", path, ref)
	return err
}

func RemoveWorktree(repoPath, path string, force bool) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("worktree path is required")
	}
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	_, err := runGit(repoPath, append(args, path)...)
	return err
}

func SparseCheckoutList(repoPath string) ([]string, error) {
	out, err := runGit(repoPath, "sparse-checkout", "list")
	if err != nil {
		return []string{}, nil
	}
	return splitLines(out), nil
}

func SetSparseCheckout(repoPath string, paths []string, cone bool) error {
	clean := []string{}
	for _, path := range paths {
		if path = strings.TrimSpace(path); path != "" {
			clean = append(clean, path)
		}
	}
	if len(clean) == 0 {
		return fmt.Errorf("at least one sparse path is required")
	}
	mode := "--no-cone"
	if cone {
		mode = "--cone"
	}
	if _, err := runGit(repoPath, "sparse-checkout", "init", mode); err != nil {
		return err
	}
	_, err := runGit(repoPath, append([]string{"sparse-checkout", "set", "--"}, clean...)...)
	return err
}

func DisableSparseCheckout(repoPath string) error {
	_, err := runGit(repoPath, "sparse-checkout", "disable")
	return err
}
