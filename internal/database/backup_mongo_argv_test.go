package database

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// F-77c59c2e08: the MongoDB password must travel to mongodump/mongorestore
// through a non-argv channel (a temporary 0600 config file), never on the
// command line, where any local user could read it from the process list.
// Fake tools on PATH capture the argv they actually receive.
func TestMongoNativeToolsKeepPasswordOffArgv(t *testing.T) {
	dir := t.TempDir()
	capture := filepath.Join(dir, "argv.txt")
	// Line 1 records the raw argv; line 2 gives runTool some stdout to stream.
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" > \"" + capture + "\"\nprintf 'fake-tool-stdout\\n'\n"
	if runtime.GOOS == "windows" {
		script = "@echo %* > \"" + capture + "\"\r\n@echo fake-tool-stdout\r\n"
	}
	for _, tool := range []string{"mongodump", "mongorestore"} {
		name := tool
		if runtime.GOOS == "windows" {
			name += ".bat"
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	cfg := dbConnectionRequest{Driver: "mongodb", Host: "db.example.com", Port: 27017, Database: "shop", User: "alice", Password: "s3cretP@ssw0rd"}
	ctx := context.Background()

	readArgv := func() string {
		data, err := os.ReadFile(capture)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	// Native backup streams the tool stdout into the archive file.
	backupPath := filepath.Join(dir, "backup.archive")
	man := &backupManifest{Engine: "mongodb", Kind: "native"}
	if err := writeBackupFile(ctx, cfg, dbQueryRequest{}, "mongodb", backupPath, man); err != nil {
		t.Fatal(err)
	}
	argv := readArgv()
	if strings.Contains(argv, "s3cretP@ssw0rd") || strings.Contains(argv, "mongodb://") {
		t.Fatalf("mongodb credential leaked into mongodump argv: %s", argv)
	}
	if !strings.Contains(argv, "--config") {
		t.Fatalf("mongodump argv does not reference a config file: %s", argv)
	}

	// Native restore builds its argv the same way.
	if err := restoreFile(ctx, restoreRequest{File: backupPath}, cfg, backupManifest{Engine: "mongodb", Kind: "native"}); err != nil {
		t.Fatal(err)
	}
	argv = readArgv()
	if strings.Contains(argv, "s3cretP@ssw0rd") || strings.Contains(argv, "mongodb://") {
		t.Fatalf("mongodb credential leaked into mongorestore argv: %s", argv)
	}
	if !strings.Contains(argv, "--config") {
		t.Fatalf("mongorestore argv does not reference a config file: %s", argv)
	}
}

// The config file must carry the full credential-bearing URI so the tool can
// still connect, and must not be readable by other local users.
func TestMongoConfigFileCarriesURIAndIsPrivate(t *testing.T) {
	cfg := dbConnectionRequest{Driver: "mongodb", Host: "db.example.com", Port: 27017, Database: "shop", User: "alice", Password: "s3cret'P@ss"}
	path, err := mongoConfigFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	if !strings.Contains(content, "mongodb://alice:s3cret''P@ss@db.example.com:27017/shop") {
		t.Fatalf("config file does not carry the URI (with YAML quote escaping): %q", content)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("config file mode = %o, want 600", info.Mode().Perm())
		}
	}

	// A raw DSN is passed through as-is.
	dsnCfg := dbConnectionRequest{Driver: "mongodb", DSN: "mongodb://bob:pw@other.example.com:27018/other"}
	dsnPath, err := mongoConfigFile(dsnCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(dsnPath)
	dsnData, err := os.ReadFile(dsnPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(dsnData), "mongodb://bob:pw@other.example.com:27018/other") {
		t.Fatalf("config file does not carry the DSN: %q", dsnData)
	}
}
