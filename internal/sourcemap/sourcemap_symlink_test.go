package sourcemap

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// waitFor polls until path exists or the deadline passes; Open launches the
// editor asynchronously, so the marker may appear slightly later.
func waitFor(path string) bool {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

// F-5d6195a8ca: a symlink inside a selected root must not let /sourcemap/open
// launch the editor (or the OS open handler) on a file outside the roots, and
// non-regular files must be refused.
func TestOpenRejectsSymlinkEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs extra privileges on Windows")
	}
	root := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.js")
	if err := os.WriteFile(secret, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link.js")
	if err := os.Symlink(secret, link); err != nil {
		t.Skip("symlinks are not available")
	}

	// The editor template records every launch next to the opened path.
	editor := "/usr/bin/touch {file}.pwned"
	if err := Open([]string{root}, link, 1, editor); err == nil {
		t.Error("Open through a symlink escaping the root must fail")
	}
	if _, err := os.Stat(link + ".pwned"); err == nil {
		t.Error("the editor was launched on the symlink target")
	}

	// A symlinked directory inside the root escapes the same way.
	dirLink := filepath.Join(root, "linked")
	if err := os.Symlink(outside, dirLink); err != nil {
		t.Fatal(err)
	}
	escaped := filepath.Join(dirLink, "secret.js")
	if err := Open([]string{root}, escaped, 1, editor); err == nil {
		t.Error("Open through a symlinked directory must fail")
	}
	if _, err := os.Stat(escaped + ".pwned"); err == nil {
		t.Error("the editor was launched through the symlinked directory")
	}

	// Non-regular files inside the root are refused too.
	dir := filepath.Join(root, "folder")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Open([]string{root}, dir, 1, editor); err == nil {
		t.Error("Open on a directory must fail")
	}

	// A regular file inside the root still opens.
	real := filepath.Join(root, "real.js")
	if err := os.WriteFile(real, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Open([]string{root}, real, 1, editor); err != nil {
		t.Errorf("Open on a regular file inside the root = %v", err)
	}
	if !waitFor(real + ".pwned") {
		t.Error("the editor was not launched on the regular file")
	}
}
