package database

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// writeFakeTool installs a fake native client tool on a temp dir prepended to
// PATH. The shell script and the batch variant must produce the same stdout,
// stderr and exit code; argv and one environment variable are captured to files
// so the test can assert what the tool actually received.
func writeFakeTool(t *testing.T, dir, name, shScript, batScript string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if err := os.WriteFile(filepath.Join(dir, name+".bat"), []byte(batScript), 0o755); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(shScript), 0o755); err != nil {
		t.Fatal(err)
	}
}

// fakeToolScripts builds the shell and batch variants of a fake tool: argv is
// captured to capture, the given environment variable to envCapture (skipped
// when envVar is empty), stdoutLines are printed one per line and the script
// exits with exitCode.
func fakeToolScripts(capture, envCapture, envVar string, stdoutLines []string, exitCode int) (string, string) {
	var sh, bat strings.Builder
	sh.WriteString("#!/bin/sh\n")
	fmt.Fprintf(&sh, "printf '%%s\\n' \"$*\" > \"%s\"\n", capture)
	bat.WriteString("@echo off\r\n")
	fmt.Fprintf(&bat, "@echo %%* > \"%s\"\r\n", capture)
	if envVar != "" {
		fmt.Fprintf(&sh, "printf '%%s' \"$%s\" > \"%s\"\n", envVar, envCapture)
		fmt.Fprintf(&bat, "@echo %%%s%% > \"%s\"\r\n", envVar, envCapture)
	}
	if len(stdoutLines) > 0 {
		// Lines go as arguments, not as the format: dash's printf reads a format starting with "--" as an option.
		sh.WriteString("printf '%s\\n'")
		for _, line := range stdoutLines {
			fmt.Fprintf(&sh, " '%s'", line)
		}
		sh.WriteString("\n")
		for _, line := range stdoutLines {
			fmt.Fprintf(&bat, "@echo %s\r\n", line)
		}
	}
	fmt.Fprintf(&sh, "exit %d\n", exitCode)
	fmt.Fprintf(&bat, "@exit /b %d\r\n", exitCode)
	return sh.String(), bat.String()
}

// readCapture reads a fake tool capture file.
func readCapture(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestRunBackupNativePostgresWithFakeTools runs a full native PostgreSQL backup
// against fake pg_dump/pg_restore executables: the dump streams into the file,
// the password travels in the environment and never in argv, and verification
// runs the engine's own pg_restore --list check.
func TestRunBackupNativePostgresWithFakeTools(t *testing.T) {
	dir := t.TempDir()
	binDir := t.TempDir()
	argvCapture := filepath.Join(dir, "argv.txt")
	envCapture := filepath.Join(dir, "env.txt")
	sh, bat := fakeToolScripts(argvCapture, envCapture, "PGPASSWORD", []string{"FAKE-PG-DUMP"}, 0)
	writeFakeTool(t, binDir, "pg_dump", sh, bat)
	writeFakeTool(t, binDir, "pg_restore", "#!/bin/sh\nexit 0\n", "@exit /b 0\r\n")
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	cfg := dbConnectionRequest{Driver: "postgres", Host: "127.0.0.1", Port: 1, Database: "shop", User: "alice", Password: "pw123"}
	res, err := runBackup(context.Background(), dbQueryRequest{Connection: cfg}, "shop db", backupOptions{Folder: dir})
	if err != nil {
		t.Fatalf("backup: %v", err)
	}
	if res.Manifest.Engine != "postgres" || res.Manifest.Kind != "native" || res.Manifest.Compressed {
		t.Fatalf("manifest = %+v", res.Manifest)
	}
	if !strings.Contains(res.Verified, "pg_restore --list") {
		t.Fatalf("verified = %q", res.Verified)
	}
	if !strings.HasSuffix(res.Path, ".dump") {
		t.Fatalf("path = %q", res.Path)
	}
	if _, err := os.Stat(res.Path + ".manifest.json"); err != nil {
		t.Fatalf("manifest file: %v", err)
	}

	// The password reaches the tool through PGPASSWORD, never through argv.
	argv := readCapture(t, argvCapture)
	if !strings.Contains(argv, "-Fc") || !strings.Contains(argv, "--no-password") {
		t.Fatalf("pg_dump argv = %q", argv)
	}
	if strings.Contains(argv, "pw123") {
		t.Fatalf("password leaked into argv: %q", argv)
	}
	if got := strings.TrimSpace(readCapture(t, envCapture)); got != "pw123" {
		t.Fatalf("PGPASSWORD = %q", got)
	}
}

// TestRunBackupNativeMysqlWithFakeTool runs a compressed native MySQL backup
// against a fake mysqldump: the gzip stream and the dump trailer are both
// verified, and MYSQL_PWD stays out of argv.
func TestRunBackupNativeMysqlWithFakeTool(t *testing.T) {
	dir := t.TempDir()
	binDir := t.TempDir()
	argvCapture := filepath.Join(dir, "argv.txt")
	envCapture := filepath.Join(dir, "env.txt")
	sh, bat := fakeToolScripts(argvCapture, envCapture, "MYSQL_PWD", []string{"-- MySQL dump", "-- Dump completed"}, 0)
	writeFakeTool(t, binDir, "mysqldump", sh, bat)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	cfg := dbConnectionRequest{Driver: "mysql", Host: "127.0.0.1", Port: 1, Database: "shop", User: "alice", Password: "pw123"}
	res, err := runBackup(context.Background(), dbQueryRequest{Connection: cfg}, "shop", backupOptions{Folder: dir, Kind: "native", Compress: true})
	if err != nil {
		t.Fatalf("backup: %v", err)
	}
	if !res.Manifest.Compressed || !strings.HasSuffix(res.Path, ".sql.gz") {
		t.Fatalf("manifest = %+v path = %q", res.Manifest, res.Path)
	}
	if !strings.Contains(res.Verified, "gzip stream") || !strings.Contains(res.Verified, "complete dump") {
		t.Fatalf("verified = %q", res.Verified)
	}
	argv := readCapture(t, argvCapture)
	if !strings.Contains(argv, "--single-transaction") || strings.Contains(argv, "pw123") {
		t.Fatalf("mysqldump argv = %q", argv)
	}
	if got := strings.TrimSpace(readCapture(t, envCapture)); got != "pw123" {
		t.Fatalf("MYSQL_PWD = %q", got)
	}
}

// TestRunBackupMysqlTruncatedDumpFailsVerification verifies that a mysqldump
// output without its trailer is caught: the backup is written but the run
// fails verification instead of reporting success.
func TestRunBackupMysqlTruncatedDumpFailsVerification(t *testing.T) {
	dir := t.TempDir()
	binDir := t.TempDir()
	argvCapture := filepath.Join(dir, "argv.txt")
	envCapture := filepath.Join(dir, "env.txt")
	sh, bat := fakeToolScripts(argvCapture, envCapture, "MYSQL_PWD", []string{"-- MySQL dump"}, 0)
	writeFakeTool(t, binDir, "mysqldump", sh, bat)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	cfg := dbConnectionRequest{Driver: "mysql", Host: "127.0.0.1", Port: 1, Database: "shop", User: "alice", Password: "pw123"}
	_, err := runBackup(context.Background(), dbQueryRequest{Connection: cfg}, "shop", backupOptions{Folder: dir, Kind: "native"})
	if err == nil || !strings.Contains(err.Error(), "failed verification") || !strings.Contains(err.Error(), "truncated") {
		t.Fatalf("truncated dump = %v", err)
	}
}

// TestRunBackupNativeMongoWithFakeTool runs a native MongoDB backup against a
// fake mongodump: the credential-bearing URI travels in a temporary config
// file referenced by --config, never in argv.
func TestRunBackupNativeMongoWithFakeTool(t *testing.T) {
	dir := t.TempDir()
	binDir := t.TempDir()
	argvCapture := filepath.Join(dir, "argv.txt")
	envCapture := filepath.Join(dir, "env.txt")
	sh, bat := fakeToolScripts(argvCapture, envCapture, "", []string{"FAKE-ARCHIVE"}, 0)
	writeFakeTool(t, binDir, "mongodump", sh, bat)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	cfg := dbConnectionRequest{Driver: "mongodb", Host: "db.example.com", Port: 27017, Database: "shop", User: "alice", Password: "pw123"}
	res, err := runBackup(context.Background(), dbQueryRequest{Connection: cfg}, "shop", backupOptions{Folder: dir, Kind: "native"})
	if err != nil {
		t.Fatalf("backup: %v", err)
	}
	if res.Manifest.Engine != "mongodb" || !strings.HasSuffix(res.Path, ".archive") {
		t.Fatalf("manifest = %+v path = %q", res.Manifest, res.Path)
	}
	if res.Verified != "SHA-256" {
		t.Fatalf("verified = %q", res.Verified)
	}
	argv := readCapture(t, argvCapture)
	if !strings.Contains(argv, "--archive") || !strings.Contains(argv, "--config") {
		t.Fatalf("mongodump argv = %q", argv)
	}
	if strings.Contains(argv, "pw123") || strings.Contains(argv, "mongodb://") {
		t.Fatalf("credential leaked into argv: %q", argv)
	}

	// The compressed variant adds --gzip to the tool arguments.
	compressed := filepath.Join(dir, "compressed.archive")
	man := &backupManifest{Engine: "mongodb", Kind: "native", Compressed: true}
	if err := writeBackupFile(context.Background(), cfg, dbQueryRequest{}, "mongodb", compressed, man); err != nil {
		t.Fatalf("compressed write: %v", err)
	}
	if argv := readCapture(t, argvCapture); !strings.Contains(argv, "--gzip") {
		t.Fatalf("compressed mongodump argv = %q", argv)
	}
}

// TestRunToolFailureSurfacesStderr verifies a failing native tool: the error
// carries the tool name and its clipped stderr, and the partial file is
// discarded instead of being left behind as a backup.
func TestRunToolFailureSurfacesStderr(t *testing.T) {
	dir := t.TempDir()
	binDir := t.TempDir()
	writeFakeTool(t, binDir, "pg_dump",
		"#!/bin/sh\nprintf 'boom error\\n' >&2\nexit 1\n",
		"@echo boom error 1>&2\r\n@exit /b 1\r\n")
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	path := filepath.Join(dir, "out.dump")
	err := runTool(context.Background(), path, false, "pg_dump", nil, "-Fc")
	if err == nil || !strings.Contains(err.Error(), "pg_dump failed") || !strings.Contains(err.Error(), "boom error") {
		t.Fatalf("runTool error = %v", err)
	}
	if _, statErr := os.Stat(path); statErr == nil {
		t.Fatal("a failed tool run must not leave a backup file")
	}
	if _, statErr := os.Stat(path + ".partial"); statErr == nil {
		t.Fatal("a failed tool run must not leave the partial file")
	}
}
