package remotessh

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sshLanguagesBrowseNames(items []BrowseItem) string {
	names := make([]string, len(items))
	for i, item := range items {
		names[i] = item.Name
	}
	return strings.Join(names, ",")
}

func TestSSHLanguagesBrowseDirectorySortsAndPaginates(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"zeta", "Alpha", ".hidden-dir"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"beta.txt", "alpha.txt", ".env"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}

	first, err := BrowseDirectory(real, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := sshLanguagesBrowseNames(first.Entries); got != ".hidden-dir,Alpha" {
		t.Fatalf("first page = %q", got)
	}
	if first.Total != 6 || first.NextOffset != 2 || first.Path != real || first.Parent != filepath.Dir(real) {
		t.Fatalf("first listing = %+v", first)
	}
	if home, err := os.UserHomeDir(); err != nil || first.Home != home {
		t.Fatalf("home = %q, %v", first.Home, err)
	}
	if !first.Entries[0].Hidden || !first.Entries[0].Dir || first.Entries[1].Hidden {
		t.Fatalf("entry metadata = %+v", first.Entries)
	}

	second, err := BrowseDirectory(real, 2, 2)
	if err != nil || sshLanguagesBrowseNames(second.Entries) != "zeta,.env" || second.NextOffset != 4 {
		t.Fatalf("second page = %+v, %v", second, err)
	}
	third, err := BrowseDirectory(real, 4, 2)
	if err != nil || sshLanguagesBrowseNames(third.Entries) != "alpha.txt,beta.txt" || third.NextOffset != 0 {
		t.Fatalf("third page = %+v, %v", third, err)
	}
	if second.Entries[1].Dir || !second.Entries[1].Hidden {
		t.Fatalf("hidden file metadata = %+v", second.Entries[1])
	}

	negative, err := BrowseDirectory(real, -10, 2)
	if err != nil || sshLanguagesBrowseNames(negative.Entries) != ".hidden-dir,Alpha" {
		t.Fatalf("negative offset = %+v, %v", negative, err)
	}
	beyond, err := BrowseDirectory(real, 99, 2)
	if err != nil || len(beyond.Entries) != 0 || beyond.NextOffset != 0 {
		t.Fatalf("offset beyond total = %+v, %v", beyond, err)
	}
	for _, limit := range []int{0, maxBrowsePage + 1} {
		all, err := BrowseDirectory(real, 0, limit)
		if err != nil || len(all.Entries) != 6 || all.NextOffset != 0 {
			t.Fatalf("limit %d = %+v, %v", limit, all, err)
		}
	}
}

func TestSSHLanguagesBrowseDirectoryResolvesHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	project := filepath.Join(home, "project")
	if err := os.Mkdir(project, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		path string
		want string
	}{{"", home}, {"~", home}, {"project", project}, {"~/project", project}} {
		listing, err := BrowseDirectory(test.path, 0, 10)
		if err != nil {
			t.Fatalf("BrowseDirectory(%q): %v", test.path, err)
		}
		want, err := filepath.EvalSymlinks(test.want)
		if err != nil {
			t.Fatal(err)
		}
		if listing.Path != want {
			t.Errorf("BrowseDirectory(%q) path = %q, want %q", test.path, listing.Path, want)
		}
	}
}

func TestSSHLanguagesBrowseDirectoryClassifiesSymlinks(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "actual"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("actual", filepath.Join(root, "linked")); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}
	if err := os.Symlink("missing", filepath.Join(root, "dangling")); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}
	listing, err := BrowseDirectory(root, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	items := make(map[string]BrowseItem, len(listing.Entries))
	for _, item := range listing.Entries {
		items[item.Name] = item
	}
	if !items["linked"].Dir {
		t.Errorf("symlink to a directory = %+v", items["linked"])
	}
	if items["dangling"].Dir {
		t.Errorf("dangling symlink = %+v", items["dangling"])
	}
}

func TestSSHLanguagesBrowseDirectoryRejectsInvalidPaths(t *testing.T) {
	root := t.TempDir()
	if _, err := BrowseDirectory(filepath.Join(root, "missing"), 0, 10); err == nil {
		t.Fatal("missing directory accepted")
	}
	file := filepath.Join(root, "file.txt")
	if err := os.WriteFile(file, []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := BrowseDirectory(file, 0, 10); err == nil {
		t.Fatal("regular file accepted as a directory")
	}
}
