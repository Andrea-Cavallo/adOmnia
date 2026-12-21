package codestudio

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

//nolint:gocyclo // linear list of independent assertions
func TestCsc2FlowMoveSymbolTraceProfileGuards(t *testing.T) {
	root := t.TempDir()
	csc2Write(t, root, "go.mod", "module example.test/demo\n\ngo 1.26\n")
	csc2Write(t, root, "main.go", "package main\n\nfunc helper() {}\n\nfunc main() { helper() }\n")
	csc2Write(t, root, "src/PaymentFlow.java", `package com.acme;
public class PaymentFlow {
	@Flow
	public void execute() { authorize(); }
	@Subflow
	public void authorize() {}
}
`)
	csc2Write(t, root, "trace.out", "not a real trace")
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	if _, err := service.FlowOverview("missing", false); err == nil {
		t.Fatal("FlowOverview missing")
	}
	if _, err := service.FlowSearch("missing", "x", "", 10); err == nil {
		t.Fatal("FlowSearch missing")
	}
	if _, err := service.FlowTrace("missing", "x", "downstream", 1); err == nil {
		t.Fatal("FlowTrace missing")
	}
	if _, err := service.FlowFindPaths("missing", "a", "b", 1, 1); err == nil {
		t.Fatal("FlowFindPaths missing")
	}
	if _, err := service.FlowImpact("missing", "x", 1); err == nil {
		t.Fatal("FlowImpact missing")
	}
	if _, err := service.FlowExplain("missing", "x"); err == nil {
		t.Fatal("FlowExplain missing")
	}
	if _, err := service.FlowRuntime("missing"); err == nil {
		t.Fatal("FlowRuntime missing")
	}
	if _, err := service.FlowOverview(id, false); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("FlowOverview untrusted = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.FlowOverview(id, true); err != nil {
		t.Fatal(err)
	}
	// Second call uses the in-memory cache.
	if _, err := service.FlowOverview(id, false); err != nil {
		t.Fatal(err)
	}
	if _, err := service.FlowSearch(id, "PaymentFlow", "", 10); err != nil {
		t.Fatal(err)
	}
	_, _ = service.FlowFindPaths(id, "PaymentFlow.execute", "PaymentFlow.authorize", 3, 5)
	if _, err := service.FlowExplain(id, "PaymentFlow.execute"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.FlowRuntime(id); err == nil || !strings.Contains(err.Error(), "start the runtime") {
		t.Fatalf("FlowRuntime without runtime = %v", err)
	}
	service.invalidateFlow(session.ID)

	// MoveSymbol validation and toolchain guards.
	if _, err := service.MoveSymbol("missing", MoveSymbolRequest{}); err == nil {
		t.Fatal("MoveSymbol missing session")
	}
	untrustedService, untrusted, _ := csc2Project(t, map[string]string{"go.mod": "module x\n"}, false)
	if _, err := untrustedService.MoveSymbol(string(untrusted.ID), MoveSymbolRequest{}); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("MoveSymbol untrusted = %v", err)
	}
	if _, err := service.MoveSymbol(id, MoveSymbolRequest{RelativePath: "../outside.go", TargetDirectory: "."}); err == nil {
		t.Fatal("MoveSymbol source outside must fail")
	}
	if _, err := service.MoveSymbol(id, MoveSymbolRequest{RelativePath: "main.go", TargetDirectory: ""}); err == nil || !strings.Contains(err.Error(), "invalid destination folder") {
		t.Fatalf("MoveSymbol empty target = %v", err)
	}
	if _, err := service.MoveSymbol(id, MoveSymbolRequest{RelativePath: "main.go", TargetDirectory: "../outside"}); err == nil || !strings.Contains(err.Error(), "invalid destination folder") {
		t.Fatalf("MoveSymbol outside target = %v", err)
	}
	originalPath := os.Getenv("PATH")
	t.Setenv("PATH", t.TempDir())
	if _, err := service.MoveSymbol(id, MoveSymbolRequest{RelativePath: "main.go", TargetDirectory: "pkg"}); err == nil {
		t.Fatal("MoveSymbol without Go binary must fail")
	}
	t.Setenv("PATH", originalPath)

	// Trace and profile services.
	if _, err := service.ListTraceFiles("missing"); err == nil {
		t.Fatal("ListTraceFiles missing")
	}
	if _, err := service.LoadTrace("missing", "trace.out"); err == nil {
		t.Fatal("LoadTrace missing")
	}
	if _, err := service.CaptureLiveTrace(context.Background(), LiveProfileRequest{SessionID: "missing"}); err == nil {
		t.Fatal("CaptureLiveTrace missing")
	}
	untrustedService, untrustedSession, _ := csc2Project(t, map[string]string{"go.mod": "module x\n"}, false)
	if _, err := untrustedService.CaptureLiveTrace(context.Background(), LiveProfileRequest{SessionID: string(untrustedSession.ID)}); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("CaptureLiveTrace untrusted = %v", err)
	}
	if _, err := service.ListProfileFiles("missing"); err == nil {
		t.Fatal("ListProfileFiles missing")
	}
	if _, err := service.LoadProfile("missing", "x.pprof"); err == nil {
		t.Fatal("LoadProfile missing")
	}
	if _, err := service.CaptureLiveProfile(context.Background(), LiveProfileRequest{SessionID: "missing"}); err == nil {
		t.Fatal("CaptureLiveProfile missing")
	}
	if _, err := untrustedService.CaptureLiveProfile(context.Background(), LiveProfileRequest{SessionID: string(untrustedSession.ID)}); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("CaptureLiveProfile untrusted = %v", err)
	}
	if files, err := service.ListTraceFiles(id); err != nil {
		t.Fatalf("ListTraceFiles = %v", err)
	} else if len(files) == 0 {
		t.Fatal("trace.out must be listed")
	}
	if _, err := service.LoadTrace(id, "trace.out"); err == nil {
		t.Fatal("invalid trace must fail")
	}
	if _, err := service.LoadTrace(id, "../outside.out"); err == nil {
		t.Fatal("trace outside project must fail")
	}
	if _, err := service.ListProfileFiles(id); err != nil {
		t.Fatal(err)
	}
	if _, err := service.LoadProfile(id, "missing.pprof"); err == nil {
		t.Fatal("missing pprof must fail")
	}
}

func TestCsc2JavaJDKAndNativeLibrariesGuards(t *testing.T) {
	root := t.TempDir()
	csc2Write(t, root, "CMakeLists.txt", `
cmake_minimum_required(VERSION 3.20)
project(demo CXX)
find_package(fmt REQUIRED)
FetchContent_Declare(fmt GIT_REPOSITORY https://example.invalid/fmt GIT_TAG 10.2.1)
FetchContent_MakeAvailable(fmt)
find_package(ZLIB REQUIRED)
`)
	csc2Write(t, root, "build/_deps/fmt-src/src/format.h", "#pragma once\n")
	csc2Write(t, root, "build/_deps/fmt-src/CMakeLists.txt", "# cmake\n")
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	if home := service.projectJavaHome("missing"); home != "" {
		t.Fatalf("projectJavaHome missing = %q", home)
	}
	if _, err := service.JavaJDKs("missing"); err == nil {
		t.Fatal("JavaJDKs missing session")
	}
	if err := service.SetJavaJDK("missing", ""); err == nil {
		t.Fatal("SetJavaJDK missing session")
	}
	report, err := service.JavaJDKs(id)
	if err != nil {
		t.Fatal(err)
	}
	if report.Selected != "" {
		t.Fatalf("unexpected selected JDK: %+v", report)
	}
	jdkHome := jcovJDK(t, "21.0.1")
	if err := service.SetJavaJDK(id, jdkHome); err != nil {
		t.Fatal(err)
	}
	report, err = service.JavaJDKs(id)
	if err != nil {
		t.Fatal(err)
	}
	if report.Selected == "" {
		t.Fatalf("selected JDK missing: %+v", report)
	}

	if _, err := service.NativeLibraries("missing"); err == nil {
		t.Fatal("NativeLibraries missing session")
	}
	if _, err := service.NativeLibrarySource("missing", "fmt", ""); err == nil {
		t.Fatal("NativeLibrarySource missing session")
	}
	result, err := service.NativeLibraries(id)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]LanguageLibrary{}
	for _, library := range result.Libraries {
		found[library.Name] = library
	}
	fmtLib, ok := found["fmt"]
	if !ok || !fmtLib.Available || fmtLib.Directory == "" || fmtLib.Version != "10.2.1" {
		t.Fatalf("fmt = %+v (all %+v)", fmtLib, result.Libraries)
	}
	if zlib, ok := found["ZLIB"]; !ok || zlib.Available || zlib.Note == "" {
		t.Fatalf("ZLIB = %+v", zlib)
	}
	for _, bad := range []string{"", "../x", "a/b", "..", "a\\b"} {
		if _, err := service.NativeLibrarySource(id, bad, ""); err == nil || !strings.Contains(err.Error(), "invalid C/C++ dependency name") {
			t.Fatalf("invalid native name %q = %v", bad, err)
		}
	}
	if source, err := service.NativeLibrarySource(id, "fmt", "other-module"); err != nil || !source.Found {
		t.Fatalf("module mismatch fallback = %+v, %v", source, err)
	}
	if source, err := service.NativeLibrarySource(id, "ZLIB", ""); err != nil || source.Found || !strings.Contains(source.Reason, "declared") {
		t.Fatalf("system library = %+v, %v", source, err)
	}
	if source, err := service.NativeLibrarySource(id, "no-such", ""); err != nil || source.Found {
		t.Fatalf("unknown library = %+v, %v", source, err)
	}
	if roots := service.nativeExternalRoots(session); len(roots) != 1 {
		t.Fatalf("native roots = %v", roots)
	}
	emptyService, empty, _ := csc2Project(t, map[string]string{"go.mod": "module x\n"}, false)
	if roots := emptyService.nativeExternalRoots(empty); roots != nil {
		t.Fatalf("non-native roots = %v", roots)
	}
	if entry := nativeEntryPath(DependencySource{Files: []DependencySourceFile{{Path: "README.md"}, {Path: "CMakeLists.txt"}}}); entry != "" {
		t.Fatalf("nativeEntryPath with no sources = %q", entry)
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestCsc2DocumentsAndSessionStateCoverage(t *testing.T) {
	root := t.TempDir()
	csc2Write(t, root, "dir/file.txt", "hello\n")
	csc2Write(t, root, "binary.bin", "a\x00b")
	csc2Write(t, root, "large.txt", strings.Repeat("x", 300<<10))
	imageBytes, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pixel.png"), imageBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	if _, err := service.ListDirectory("missing", ".", false); err == nil {
		t.Fatal("ListDirectory missing")
	}
	if _, err := service.OpenDocument("missing", "dir/file.txt"); err == nil {
		t.Fatal("OpenDocument missing")
	}
	if _, err := service.ReadFileDataURL("missing", "pixel.png"); err == nil {
		t.Fatal("ReadFileDataURL missing")
	}
	if _, err := service.ReadTextFile("missing", "dir/file.txt"); err == nil {
		t.Fatal("ReadTextFile missing")
	}
	if _, err := service.SaveDocument("missing", "d", "x", "", false); err == nil {
		t.Fatal("SaveDocument missing")
	}
	if _, err := service.CheckDocument("missing", "d", ""); err == nil {
		t.Fatal("CheckDocument missing")
	}
	if err := service.CloseDocument("missing", "d"); err == nil {
		t.Fatal("CloseDocument missing")
	}
	if _, err := service.QuickOpen("missing", "file", 10); err == nil {
		t.Fatal("QuickOpen missing")
	}

	if _, err := service.ReadFileDataURL(id, "dir/file.txt"); err == nil || !strings.Contains(err.Error(), "not a supported image") {
		t.Fatalf("non-image data url = %v", err)
	}
	if dataURL, err := service.ReadFileDataURL(id, "pixel.png"); err != nil || !strings.HasPrefix(dataURL, "data:image/png;base64,") {
		t.Fatalf("image data url = %q, %v", dataURL, err)
	}
	if _, err := service.ReadTextFile(id, "."); err == nil {
		t.Fatal("reading a folder must fail")
	}
	if _, err := service.ReadTextFile(id, "large.txt"); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("large text = %v", err)
	}
	if _, err := service.ReadTextFile(id, "binary.bin"); err == nil || !strings.Contains(err.Error(), "not a UTF-8") {
		t.Fatalf("binary text = %v", err)
	}
	if content, err := service.ReadTextFile(id, "dir/file.txt"); err != nil || content != "hello\n" {
		t.Fatalf("text content = %q, %v", content, err)
	}
	if _, err := service.ReadTextFile(id, "../outside.txt"); err == nil {
		t.Fatal("ReadTextFile outside must fail")
	}
	if entries, err := service.ListDirectory(id, ".", false); err != nil || len(entries) == 0 {
		t.Fatalf("ListDirectory = %+v, %v", entries, err)
	}
	// QuickOpen may fail before the index is warmed; the call must not panic.
	_, _ = service.QuickOpen(id, "file", 10)

	// Session view persistence and sanitization.
	if _, err := service.GetSessionView("missing"); err == nil {
		t.Fatal("GetSessionView missing")
	}
	if err := service.SaveSessionView("missing", SessionView{}); err == nil {
		t.Fatal("SaveSessionView missing")
	}
	if err := service.RememberBuffer("missing", "dir/file.txt", "x", ""); err == nil {
		t.Fatal("RememberBuffer missing")
	}
	if err := service.ForgetBuffer("missing", "dir/file.txt"); err == nil {
		t.Fatal("ForgetBuffer missing")
	}
	if _, err := service.ListRecoveredBuffers("missing"); err == nil {
		t.Fatal("ListRecoveredBuffers missing")
	}
	if _, err := service.FindSessionsForPath("missing", "dir/file.txt"); err == nil {
		t.Fatal("FindSessionsForPath missing")
	}
	if err := service.CreateFiles("missing", nil); err == nil {
		t.Fatal("CreateFiles missing")
	}
	if err := service.CreateDirectory("missing", "x"); err == nil {
		t.Fatal("CreateDirectory missing")
	}
	if err := service.MovePath("missing", "a", "b"); err == nil {
		t.Fatal("MovePath missing")
	}
	if err := service.DuplicatePath("missing", "a", "b"); err == nil {
		t.Fatal("DuplicatePath missing")
	}
	if err := service.DeletePath("missing", "a"); err == nil {
		t.Fatal("DeletePath missing")
	}
	if err := service.RevealPath("missing", "."); err == nil {
		t.Fatal("RevealPath missing")
	}
	if _, err := service.ListLocalHistory("missing", "dir/file.txt"); err == nil {
		t.Fatal("ListLocalHistory missing")
	}
	if _, err := service.LocalHistoryContent("missing", "dir/file.txt", "rev"); err == nil {
		t.Fatal("LocalHistoryContent missing")
	}
	if _, err := service.WatcherStatus("missing"); err == nil {
		t.Fatal("WatcherStatus missing")
	}
	if err := service.ConfigureHistoryStore(nil); err == nil {
		t.Fatal("nil history store must fail")
	}

	manyPaths := make([]string, 0, maxRestoredTabs+10)
	manyPaths = append(manyPaths, "", "dir/file.txt", "dir/file.txt")
	for i := range maxRestoredTabs + 10 {
		manyPaths = append(manyPaths, "p"+strings.Repeat("x", i%3)+string(rune('a'+i%26))+string(rune('a'+(i/26)%26)))
	}
	bookmarks := make([]Bookmark, maxBookmarks+5)
	navigation := make([]NavigationEntry, maxNavigationEntries+5)
	view := SessionView{
		OpenPaths: manyPaths,
		Cursors: []CursorPosition{
			{Path: "", Line: 1, Column: 1},
			{Path: "dir/file.txt", Line: 0, Column: 1},
			{Path: "dir/file.txt", Line: 1, Column: 1},
		},
		Split:           &SplitView{Orientation: "diagonal", ActivePath: "dir/file.txt"},
		Bookmarks:       bookmarks,
		Navigation:      navigation,
		NavigationIndex: 999,
	}
	if err := service.SaveSessionView(id, view); err != nil {
		t.Fatal(err)
	}
	saved, err := service.GetSessionView(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.OpenPaths) != maxRestoredTabs || len(saved.Cursors) != 1 || saved.Split != nil || len(saved.Bookmarks) != maxBookmarks || len(saved.Navigation) != maxNavigationEntries || saved.NavigationIndex != maxNavigationEntries-1 {
		t.Fatalf("sanitized view = open=%d cursors=%d split=%v bookmarks=%d nav=%d idx=%d",
			len(saved.OpenPaths), len(saved.Cursors), saved.Split, len(saved.Bookmarks), len(saved.Navigation), saved.NavigationIndex)
	}
	validSplit := SessionView{
		Split:     &SplitView{Orientation: "right", ActivePath: "dir/file.txt", Paths: manyPaths},
		Bookmarks: make([]Bookmark, 3),
	}
	if err := service.SaveSessionView(id, validSplit); err != nil {
		t.Fatal(err)
	}
	saved, _ = service.GetSessionView(id)
	if saved.Split == nil || len(saved.Split.Paths) != maxRestoredTabs {
		t.Fatalf("valid split = %+v", saved.Split)
	}

	// Recovery buffers: safe, already-applied, conflict and missing.
	diskPath := filepath.Join(root, "dir/file.txt")
	_, _, oldToken, readErr := readTextFile(diskPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if err := service.RememberBuffer(id, "dir/file.txt", "unsaved edit", oldToken); err != nil {
		t.Fatal(err)
	}
	if err := service.RememberBuffer(id, "../outside.txt", "x", ""); err == nil {
		t.Fatal("RememberBuffer outside must fail")
	}
	if err := service.ForgetBuffer(id, "dir/file.txt"); err != nil {
		t.Fatalf("ForgetBuffer = %v", err)
	}
	buffers, err := service.ListRecoveredBuffers(id)
	if err != nil {
		t.Fatal(err)
	}
	_ = buffers
	// Safe case: disk is still the snapshot the buffer started from.
	if err := service.RememberBuffer(id, "dir/file.txt", "unsaved edit", oldToken); err != nil {
		t.Fatal(err)
	}
	buffers, err = service.ListRecoveredBuffers(id)
	if err != nil {
		t.Fatal(err)
	}
	safeFound := false
	for _, buffer := range buffers {
		if buffer.RelativePath == "dir/file.txt" && buffer.Status == "safe" && !buffer.DiskChanged {
			safeFound = true
		}
	}
	if !safeFound {
		t.Fatalf("expected a safe recovered buffer: %+v", buffers)
	}
	// Already applied: disk content equals the buffered content.
	appliedPath := filepath.Join(root, "applied.txt")
	if err := os.WriteFile(appliedPath, []byte("same\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, appliedToken, err := readTextFile(appliedPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.RememberBuffer(id, "applied.txt", "same\n", appliedToken); err != nil {
		t.Fatal(err)
	}
	// Conflict: the disk changed after the buffer snapshot.
	if err := os.WriteFile(diskPath, []byte("changed on disk\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gonePath := filepath.Join(root, "gone.txt")
	if err := os.WriteFile(gonePath, []byte("gone\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, goneToken, err := readTextFile(gonePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.RememberBuffer(id, "gone.txt", "content", goneToken); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(gonePath); err != nil {
		t.Fatal(err)
	}
	buffers, err = service.ListRecoveredBuffers(id)
	if err != nil {
		t.Fatal(err)
	}
	statuses := map[string]string{}
	for _, buffer := range buffers {
		statuses[buffer.RelativePath] = buffer.Status
	}
	if statuses["dir/file.txt"] != "conflict" || statuses["applied.txt"] != "already-applied" || statuses["gone.txt"] != "missing" {
		t.Fatalf("recovery statuses = %+v (all %+v)", statuses, buffers)
	}
	if _, err := service.FindSessionsForPath(id, "dir/file.txt"); err != nil {
		t.Fatal(err)
	}
	if err := service.CreateFiles(id, []NewFile{{RelativePath: "created.txt", Content: "x"}}); err != nil {
		t.Fatal(err)
	}
	if err := service.CreateDirectory(id, "newdir"); err != nil {
		t.Fatal(err)
	}
	if err := service.DuplicatePath(id, "created.txt", "copy.txt"); err != nil {
		t.Fatal(err)
	}
	if err := service.MovePath(id, "copy.txt", "moved.txt"); err != nil {
		t.Fatal(err)
	}
	if err := service.DeletePath(id, "moved.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ListLocalHistory(id, "dir/file.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.WatcherStatus(id); err != nil {
		t.Fatal(err)
	}
	_ = os.Getenv
}

func TestCsc2RunConfigurationCoverage(t *testing.T) {
	root := t.TempDir()
	csc2Write(t, root, "go.mod", "module example.test/demo\n\ngo 1.26\n")
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	if _, err := service.ListRunConfigurations("missing"); err == nil {
		t.Fatal("ListRunConfigurations missing")
	}
	if _, err := service.SaveRunConfiguration("missing", RunConfiguration{}); err == nil {
		t.Fatal("SaveRunConfiguration missing")
	}
	if _, err := service.DuplicateRunConfiguration("missing", "x"); err == nil {
		t.Fatal("DuplicateRunConfiguration missing")
	}
	if _, err := service.RenameRunConfiguration("missing", "x", "y"); err == nil {
		t.Fatal("RenameRunConfiguration missing")
	}
	if _, err := service.ReorderRunConfigurations("missing", nil); err == nil {
		t.Fatal("ReorderRunConfigurations missing")
	}
	if err := service.DeleteRunConfiguration("missing", "x"); err == nil {
		t.Fatal("DeleteRunConfiguration missing")
	}
	if _, err := service.StartConfiguredRun("missing", "x", nil); err == nil {
		t.Fatal("StartConfiguredRun missing")
	}
	if _, err := service.StartConfiguredBuild("missing", "x"); err == nil {
		t.Fatal("StartConfiguredBuild missing")
	}
	if _, ok := service.RunRequestFor("missing-run"); ok {
		t.Fatal("RunRequestFor unknown run must be false")
	}

	if _, err := service.SaveRunConfiguration(id, RunConfiguration{Name: "bad", Language: "no-such", Kind: RunKindBuild}); err == nil {
		t.Fatal("unknown language must be rejected")
	}
	if _, err := service.SaveRunConfiguration(id, RunConfiguration{Name: "bad", Language: "go", Kind: RunKindBuild, WorkingDirectory: "../outside"}); err == nil {
		t.Fatal("outside working directory must be rejected")
	}
	if _, err := service.SaveRunConfiguration(id, RunConfiguration{Name: "bad", Language: "go", Kind: RunKindBuild, Target: "../outside"}); err == nil {
		t.Fatal("outside target must be rejected")
	}
	if _, err := service.DuplicateRunConfiguration(id, "missing"); err == nil {
		t.Fatal("duplicate missing config must fail")
	}
	if _, err := service.RenameRunConfiguration(id, "missing", "new"); err == nil {
		t.Fatal("rename missing config must fail")
	}
	if err := service.DeleteRunConfiguration(id, "missing"); err == nil {
		t.Fatal("delete missing config must fail")
	}
	if _, err := service.StartConfiguredRun(id, "missing", nil); err == nil {
		t.Fatal("start missing run config must fail")
	}
	if _, err := service.StartConfiguredBuild(id, "missing"); err == nil {
		t.Fatal("build missing run config must fail")
	}
	for _, cfg := range []RunConfiguration{
		{Name: "files", Language: "go", Kind: RunKindFiles, Files: []string{"../outside"}},
		{Name: "binary", Language: "go", Kind: RunKindBinary, BinaryPath: "../outside"},
		{Name: "command", Language: "go", Kind: RunKindCommand, Target: "../outside"},
	} {
		if _, err := service.SaveRunConfiguration(id, cfg); err == nil {
			t.Fatalf("configuration %q must be rejected", cfg.Name)
		}
	}
	savedPkg, err := service.SaveRunConfiguration(id, RunConfiguration{
		Name: "pkg", Language: "go", Kind: RunKindPackage, Target: ".",
		Environment: []EnvironmentEntry{{Key: "TOKEN", Secret: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartConfiguredRun(id, savedPkg.ID, nil); err == nil || !strings.Contains(err.Error(), "secret") {
		t.Fatalf("missing secret = %v", err)
	}
	savedCmd, err := service.SaveRunConfiguration(id, RunConfiguration{Name: "echo", Language: "go", Kind: RunKindCommand, Target: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartConfiguredBuild(id, savedCmd.ID); err == nil || !strings.Contains(err.Error(), "build is available") {
		t.Fatalf("build of a command = %v", err)
	}
	if _, err := service.buildRunRequest(session, RunConfiguration{Kind: RunKindCompound}, nil); err == nil {
		t.Fatal("compound buildRunRequest must fail")
	}
	if _, err := service.buildRunRequest(session, RunConfiguration{
		Language: "go", Kind: RunKindBuild, Target: ".", Environment: []EnvironmentEntry{{Key: "SECRET", Secret: true}},
	}, nil); err == nil || !strings.Contains(err.Error(), "secret") {
		t.Fatalf("buildRunRequest missing secret = %v", err)
	}
	if value, err := resolveEntryValue(EnvironmentEntry{Key: "A", Value: "v"}, nil); err != nil || value != "v" {
		t.Fatalf("resolve plain = %q, %v", value, err)
	}
	if value, err := resolveEntryValue(EnvironmentEntry{Key: "S", Secret: true}, map[string]string{"S": "x"}); err != nil || value != "x" {
		t.Fatalf("resolve secret = %q, %v", value, err)
	}
	if _, err := resolveEntryValue(EnvironmentEntry{Key: "S", Secret: true}, nil); err == nil {
		t.Fatal("missing secret must fail")
	}
}
