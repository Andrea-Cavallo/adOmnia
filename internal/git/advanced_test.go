package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorktreeLifecycle(t *testing.T) {
	gitAvailable(t)
	dir := filepath.Join(t.TempDir(), "repo")
	if err := Init(Config{RepoPath: dir, Branch: "main", AuthorName: "T", AuthorEmail: "t@e.com"}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "f.txt"), "x")
	if _, err := CommitAll(dir, "init"); err != nil {
		t.Fatal(err)
	}
	worktree := filepath.Join(t.TempDir(), "feature-tree")
	if err := AddWorktree(dir, worktree, "feature", true); err != nil {
		t.Fatalf("AddWorktree: %v", err)
	}
	items, err := ListWorktrees(dir)
	if err != nil || len(items) != 2 {
		t.Fatalf("ListWorktrees: %v %+v", err, items)
	}
	if err := RemoveWorktree(dir, worktree, false); err != nil {
		t.Fatalf("RemoveWorktree: %v", err)
	}
}

func TestSparseCheckoutLifecycle(t *testing.T) {
	gitAvailable(t)
	dir := filepath.Join(t.TempDir(), "repo")
	if err := Init(Config{RepoPath: dir, Branch: "main", AuthorName: "T", AuthorEmail: "t@e.com"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "one"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "two"), 0755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "one", "a.txt"), "a")
	writeFile(t, filepath.Join(dir, "two", "b.txt"), "b")
	if _, err := CommitAll(dir, "init"); err != nil {
		t.Fatal(err)
	}
	if err := SetSparseCheckout(dir, []string{"one"}, true); err != nil {
		t.Fatalf("SetSparseCheckout: %v", err)
	}
	paths, err := SparseCheckoutList(dir)
	if err != nil || len(paths) != 1 || paths[0] != "one" {
		t.Fatalf("SparseCheckoutList: %v %v", err, paths)
	}
	if err := DisableSparseCheckout(dir); err != nil {
		t.Fatalf("DisableSparseCheckout: %v", err)
	}
}

func TestSubmoduleLifecycle(t *testing.T) {
	gitAvailable(t)
	source := filepath.Join(t.TempDir(), "module")
	if err := Init(Config{RepoPath: source, Branch: "main", AuthorName: "T", AuthorEmail: "t@e.com"}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(source, "module.txt"), "module")
	if _, err := CommitAll(source, "module init"); err != nil {
		t.Fatal(err)
	}
	host := filepath.Join(t.TempDir(), "host")
	if err := Init(Config{RepoPath: host, Branch: "main", AuthorName: "T", AuthorEmail: "t@e.com"}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(host, "host.txt"), "host")
	if _, err := CommitAll(host, "host init"); err != nil {
		t.Fatal(err)
	}
	if err := AddSubmodule(host, source, "vendor/module", ""); err != nil {
		t.Fatalf("AddSubmodule: %v", err)
	}
	items, err := ListSubmodules(host)
	if err != nil || len(items) != 1 || items[0].Path != "vendor/module" {
		t.Fatalf("ListSubmodules: %v %+v", err, items)
	}
	// Gli URL del .gitmodules arrivano dal contenuto del repository (non fidato):
	// un path locale li' non e' allowlistato, anche se l'add diretto lo consente.
	if err := UpdateSubmodules(host, "vendor/module"); err == nil {
		t.Fatal("UpdateSubmodules con URL locale in .gitmodules deve essere refusato")
	}
	if err := RemoveSubmodule(host, "vendor/module"); err != nil {
		t.Fatalf("RemoveSubmodule: %v", err)
	}
}

func TestAddSubmoduleRejectsDangerousSchemes(t *testing.T) {
	gitAvailable(t)
	source := filepath.Join(t.TempDir(), "module")
	if err := Init(Config{RepoPath: source, Branch: "main", AuthorName: "T", AuthorEmail: "t@e.com"}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(source, "module.txt"), "module")
	if _, err := CommitAll(source, "module init"); err != nil {
		t.Fatal(err)
	}
	host := filepath.Join(t.TempDir(), "host")
	if err := Init(Config{RepoPath: host, Branch: "main", AuthorName: "T", AuthorEmail: "t@e.com"}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(host, "host.txt"), "host")
	if _, err := CommitAll(host, "host init"); err != nil {
		t.Fatal(err)
	}

	// file:// verso un repository reale: con protocol.file.allow=always verrebbe clonata.
	if err := AddSubmodule(host, "file://"+filepath.ToSlash(source), "vendor/mod", ""); err == nil {
		t.Fatal("un URL file:// deve essere refusato")
	}
	// ext:: esegue un comando: non deve nemmeno essere provato.
	marker := filepath.Join(t.TempDir(), "pwned")
	if err := AddSubmodule(host, "ext::touch "+filepath.ToSlash(marker), "vendor/mod", ""); err == nil {
		t.Fatal("un URL ext:: deve essere refusato")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("un URL ext:: non deve essere eseguito")
	}
	// Un URL che sembra un'opzione di git.
	if err := AddSubmodule(host, "--upload-pack=touch", "vendor/mod", ""); err == nil {
		t.Fatal("un URL che inizia con - deve essere refusato")
	}
}

func TestUpdateSubmodulesRejectsFileSchemeURLs(t *testing.T) {
	gitAvailable(t)
	source := filepath.Join(t.TempDir(), "module")
	if err := Init(Config{RepoPath: source, Branch: "main", AuthorName: "T", AuthorEmail: "t@e.com"}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(source, "module.txt"), "module")
	if _, err := CommitAll(source, "module init"); err != nil {
		t.Fatal(err)
	}
	sha, err := runGit(source, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	host := filepath.Join(t.TempDir(), "host")
	if err := Init(Config{RepoPath: host, Branch: "main", AuthorName: "T", AuthorEmail: "t@e.com"}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(host, "host.txt"), "host")
	// .gitmodules crafted con URL file:// e gitlink corrispondente, come lo lascerebbe
	// un repository malevolo clonato.
	writeFile(t, filepath.Join(host, ".gitmodules"), "[submodule \"mod\"]\n\tpath = vendor/mod\n\turl = file://"+filepath.ToSlash(source)+"\n")
	if _, err := runGit(host, "update-index", "--add", "--cacheinfo", "160000,"+strings.TrimSpace(sha)+",vendor/mod"); err != nil {
		t.Fatal(err)
	}
	if _, err := CommitAll(host, "host init"); err != nil {
		t.Fatal(err)
	}
	if err := UpdateSubmodules(host, ""); err == nil {
		t.Fatal("un URL file:// nel .gitmodules deve essere refusato")
	}
}
