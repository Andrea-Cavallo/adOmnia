package codestudio

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/languages/declared/blood"
)

const bloodTestManifest = "Package {\n    name: \"shop\"\n    version: \"0.1.0\"\n    toolchain: \"0.0.29\"\n}\n"

// fakeBloodOnPath makes body the blood command of this machine.
func fakeBloodOnPath(t *testing.T, body string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake command is a shell script")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "blood"), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// fakeBloodVersions answers the two questions of the version dialog.
func fakeBloodVersions(list, running string) string {
	return "case \"$1\" in --version) echo 'blood " + running + " (store vintage #1)';; *) printf '" + list + "';; esac"
}

func openBloodProject(t *testing.T, trusted bool) (*Service, Session) {
	t.Helper()
	root := t.TempDir()
	writeFixtureFile(t, root, "apps/shop/package.blood", bloodTestManifest)
	writeFixtureFile(t, root, "apps/shop/src/main.blood", "module shop\n")
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if trusted {
		if session, err = service.SetToolAuthorization(string(session.ID), true); err != nil {
			t.Fatal(err)
		}
	}
	return service, session
}

func waitRun(t *testing.T, service *Service, started Execution) Execution {
	t.Helper()
	if !service.processes.WaitStopped(started.ID, 20*time.Second) {
		t.Fatal("the run did not finish")
	}
	finished, _ := service.processes.Execution(started.ID)
	return finished
}

func TestBloodToolchainsNeedsTrustAndRunsNothingWithoutIt(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	fakeBloodOnPath(t, "touch '"+marker+"'")
	service, session := openBloodProject(t, false)
	id := string(session.ID)
	for name, run := range map[string]func() error{
		"list":    func() error { _, err := service.BloodToolchains(t.Context(), id); return err },
		"install": func() error { _, err := service.InstallBloodToolchain(id, "0.0.30", true); return err },
		"use": func() error {
			_, err := service.UseBloodToolchain(id, "apps/shop", "0.0.30", "package.blood")
			return err
		},
	} {
		if err := run(); err == nil || !strings.Contains(err.Error(), "trust the project") {
			t.Errorf("%s = %v", name, err)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("blood ran in an untrusted project")
	}
}

func TestBloodToolchainChangesNeedConfirmation(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	fakeBloodOnPath(t, "touch '"+marker+"'")
	service, session := openBloodProject(t, true)
	id := string(session.ID)
	if _, err := service.InstallBloodToolchain(id, "0.0.30", false); err == nil || !strings.Contains(err.Error(), "confirmation") {
		t.Errorf("install = %v", err)
	}
	if _, err := service.UseBloodToolchain(id, "apps/shop", "0.0.30", ""); err == nil || !strings.Contains(err.Error(), "confirmation") {
		t.Errorf("use = %v", err)
	}
	if _, err := service.UseBloodToolchain(id, "apps/shop", "0.0.30; touch x", "package.blood"); err == nil {
		t.Error("an invalid version was accepted")
	}
	if _, err := service.UseBloodToolchain(id, "apps/other", "0.0.30", "package.blood"); err == nil || !strings.Contains(err.Error(), "apps/other") {
		t.Errorf("unknown module = %v", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("blood ran without a confirmation")
	}
}

func TestBloodToolchainsReportsVersionsAndProjects(t *testing.T) {
	fakeBloodOnPath(t, fakeBloodVersions("  0.0.29\\n* 0.0.30 (default)\\n", "0.0.30"))
	service, session := openBloodProject(t, true)
	report, err := service.BloodToolchains(t.Context(), string(session.ID))
	if err != nil {
		t.Fatal(err)
	}
	if !report.Installed || report.Running != "0.0.30" || report.Error != "" || len(report.Toolchains) != 2 || !report.Toolchains[0].Pinned || !report.Toolchains[1].Active {
		t.Fatalf("report = %+v", report)
	}
	want := BloodProjectToolchain{Module: "apps/shop", Manifest: filepath.Join(session.Project.RealPath, "apps", "shop", "package.blood"), Pinned: "0.0.29"}
	if len(report.Projects) != 1 || report.Projects[0] != want {
		t.Fatalf("projects = %+v, want %+v", report.Projects, want)
	}
}

func TestUseBloodToolchainRunsInTheChosenProject(t *testing.T) {
	fakeBloodOnPath(t, `printf '%s' "$*" >used.txt`)
	service, session := openBloodProject(t, true)
	id := string(session.ID)
	use, err := service.PreviewBloodToolchainUse(id, "apps/shop", "0.0.30")
	if err != nil || use.Manifest != filepath.Join(session.Project.RealPath, "apps", "shop", "package.blood") {
		t.Fatalf("preview = %+v, %v", use, err)
	}
	started, err := service.UseBloodToolchain(id, "apps/shop", "0.0.30", use.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	if finished := waitRun(t, service, started); finished.Status != "exited" || finished.Command != "blood toolchain use 0.0.30" {
		t.Fatalf("run = %+v", finished)
	}
	if got, err := os.ReadFile(filepath.Join(session.Project.RealPath, "apps", "shop", "used.txt")); err != nil || string(got) != "toolchain use 0.0.30" {
		t.Fatalf("arguments = %q, %v", got, err)
	}
}

func TestInstallRunStopsAtItsTimeout(t *testing.T) {
	fakeBloodOnPath(t, "sleep 30")
	service, session := openBloodProject(t, true)
	started, err := service.runInstallPlan(session, ServerInstallPreview{Executable: "sleep", Arguments: []string{"30"}, Directory: t.TempDir(), Timeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if finished := waitRun(t, service, started); finished.Status != "stopped" {
		t.Fatalf("status = %q", finished.Status)
	}
}

// Without Blood the editor notice must offer the install, and the dialog must say what is missing.
func TestMissingBloodIsInstallable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("BLOOD_HOME", filepath.Join(home, "none"))
	t.Setenv("LOCALAPPDATA", home)
	t.Setenv("PATH", t.TempDir())
	if _, err := blood.InstallPlan(home, ""); err != nil {
		t.Skip(err)
	}
	service, session := openBloodProject(t, true)
	service.toolsRoot = t.TempDir()
	id := string(session.ID)
	servers, err := service.ProvidedLanguageServers(id)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, server := range servers {
		if server.Language == blood.ID {
			found = true
			if server.Available || !server.Installable {
				t.Errorf("server = %+v", server)
			}
		}
	}
	if !found {
		t.Error("no Blood server")
	}
	report, err := service.BloodToolchains(t.Context(), id)
	if err != nil || report.Installed || report.Toolchains == nil || len(report.Projects) != 1 {
		t.Errorf("report = %+v, %v", report, err)
	}
	preview, err := service.PreviewBloodToolchainInstall(id, "")
	if err != nil || !strings.Contains(preview.Command, "install") {
		t.Errorf("preview = %+v, %v", preview, err)
	}
}

// Every first install on Windows is outside the folder `blood toolchain list` reads.
func TestBloodOutsideTheToolchainsFolderIsListed(t *testing.T) {
	fakeBloodOnPath(t, fakeBloodVersions("no toolchains installed\\n", "0.0.29"))
	service, session := openBloodProject(t, true)
	report, err := service.BloodToolchains(t.Context(), string(session.ID))
	want := blood.Toolchain{Version: "0.0.29", Active: true, Pinned: true}
	if err != nil || report.Running != "0.0.29" || len(report.Toolchains) != 1 || report.Toolchains[0] != want {
		t.Fatalf("report = %+v, %v", report, err)
	}
}

func TestBloodListErrorKeepsTheRestOfTheReport(t *testing.T) {
	fakeBloodOnPath(t, `case "$1" in --version) echo 'blood 0.0.30 (x)';; *) echo 'blood: must be a directory'; exit 2;; esac`)
	service, session := openBloodProject(t, true)
	report, err := service.BloodToolchains(t.Context(), string(session.ID))
	if err != nil || !report.Installed || !strings.Contains(report.Error, "must be a directory") || len(report.Toolchains) != 1 || len(report.Projects) != 1 {
		t.Fatalf("report = %+v, %v", report, err)
	}
}

func TestUseBloodToolchainRefusesAnotherManifestThanTheConfirmedOne(t *testing.T) {
	fakeBloodOnPath(t, "touch ran.txt")
	service, session := openBloodProject(t, true)
	id, root := string(session.ID), session.Project.RealPath
	use, err := service.PreviewBloodToolchainUse(id, "apps/shop", "0.0.30")
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, root, "workspace.blood", "Workspace { members: [\"apps/*\"] }\n")
	if _, err := service.UseBloodToolchain(id, "apps/shop", "0.0.30", use.Manifest); err == nil || !strings.Contains(err.Error(), "workspace.blood") {
		t.Fatalf("use = %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "apps", "shop", "ran.txt")); err == nil {
		t.Fatal("blood edited a file nobody confirmed")
	}
}

func TestOneInstallAtATimePerToolFolder(t *testing.T) {
	fakeBloodOnPath(t, "sleep 30")
	service, session := openBloodProject(t, true)
	folder := t.TempDir()
	plan := ServerInstallPreview{Executable: "sleep", Arguments: []string{"30"}, Directory: folder, Folder: folder}
	prepared := 0
	plan.Prepare = func() error { prepared++; return nil }
	first, err := service.runInstallPlan(session, plan)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.runInstallPlan(session, plan); err == nil || !strings.Contains(err.Error(), "running") || prepared != 1 {
		t.Fatalf("second install = %v, prepared %d times", err, prepared)
	}
	if err := service.processes.Stop(first.ID); err != nil {
		t.Fatal(err)
	}
	waitRun(t, service, first)
	// A failed start must not keep the folder reserved.
	broken := plan
	broken.Executable = filepath.Join(folder, "missing")
	if _, err := service.runInstallPlan(session, broken); err == nil {
		t.Fatal("a missing program started")
	}
	again, err := service.runInstallPlan(session, plan)
	if err != nil {
		t.Fatalf("after the first ended: %v", err)
	}
	_ = service.processes.Stop(again.ID)
}

func TestInstallPlanEnvironmentWinsOverTheOneOfTheUser(t *testing.T) {
	fakeBloodOnPath(t, `printf '%s' "$BLOOD_TOOLCHAIN_REPO" >repo.txt`)
	t.Setenv("BLOOD_TOOLCHAIN_REPO", "someone/else")
	t.Setenv("BLOOD_RELEASE_REPO", "someone/else")
	service, session := openBloodProject(t, true)
	service.toolsRoot = t.TempDir()
	started, err := service.InstallBloodToolchain(string(session.ID), "0.0.29", true)
	if err != nil {
		t.Skip(err) // no Blood package for this host
	}
	waitRun(t, service, started)
	if got, err := os.ReadFile(filepath.Join(service.toolsRoot, "repo.txt")); err != nil || string(got) != "anomalyco/blood" {
		t.Fatalf("repository = %q, %v", got, err)
	}
}
