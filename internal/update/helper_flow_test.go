package update

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func appEntry() string {
	if runtime.GOOS == "windows" {
		return "adomnia.exe"
	}
	return "adomnia"
}

// exitedPID restituisce il pid di un processo figlio già terminato: waitForParent lo considera chiuso.
func exitedPID(t *testing.T) int {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, "--update-test-parent")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

// removeWhenReleased attende che i processi avviati da path lo rilascino (Windows blocca l'eseguibile).
func removeWhenReleased(t *testing.T, path string) {
	t.Cleanup(func() {
		deadline := time.Now().Add(15 * time.Second)
		for {
			err := os.Remove(path)
			if err == nil || os.IsNotExist(err) || time.Now().After(deadline) {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
}

func shortReleaseTimeout(t *testing.T) {
	old := fileReleaseTimeout
	fileReleaseTimeout = 200 * time.Millisecond
	t.Cleanup(func() { fileReleaseTimeout = old })
}

func TestLoadHelperPlanValidation(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if _, _, err := loadHelperPlan(filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("missing plan accepted")
	}
	if _, _, err := loadHelperPlan(write("bad.json", "{")); err == nil {
		t.Fatal("corrupt plan accepted")
	}
	if _, _, err := loadHelperPlan(write("noparent.json", `{"archive":"a"}`)); err == nil || !strings.Contains(err.Error(), "parent") {
		t.Fatalf("plan without parent err = %v", err)
	}
	// The helper runs from its own folder: a plan elsewhere is outside it.
	if _, _, err := loadHelperPlan(write("outside.json", `{"parent":1,"archive":"a","manifest":"m"}`)); err == nil || !strings.Contains(err.Error(), "outside the updater folder") {
		t.Fatalf("plan outside the helper folder err = %v", err)
	}
}

func TestVerifyManifestChecksVersionAndDowngrade(t *testing.T) {
	dir := t.TempDir()
	asset := Asset{OS: runtime.GOOS, Arch: runtime.GOARCH, Size: 1, SHA256: strings.Repeat("a", 64)}
	cases := []struct {
		name, version, current, errPart string
		manifest                        *Manifest
	}{
		{name: "missing file", version: "v1.1.0", current: "v1.0.0", errPart: "no such file|cannot find"},
		{name: "mismatch", version: "v1.2.0", current: "v1.0.0", manifest: &Manifest{Version: "v1.1.0", Assets: []Asset{asset}}, errPart: "invalid update version"},
		{name: "downgrade", version: "v1.1.0", current: "v1.1.0", manifest: &Manifest{Version: "v1.1.0", Assets: []Asset{asset}}, errPart: "downgrade"},
		{name: "ok", version: "v1.1.0", current: "v1.0.0", manifest: &Manifest{Version: "v1.1.0", Assets: []Asset{asset}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, tc.name+".json")
			if tc.manifest != nil {
				raw, key := signedFixture(t, *tc.manifest)
				useKey(t, key)
				if err := os.WriteFile(path, raw, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			h := &helperRun{plan: applyPlan{Manifest: path, Version: tc.version}}
			got, err := h.verifyManifest(tc.current)
			if tc.errPart == "" {
				if err != nil || got.SHA256 != asset.SHA256 {
					t.Fatalf("asset = %+v err = %v", got, err)
				}
				return
			}
			if err == nil || !containsAny(strings.ToLower(err.Error()), strings.Split(tc.errPart, "|")) {
				t.Fatalf("err = %v, want %q", err, tc.errPart)
			}
		})
	}
	if err := verifyArchive(filepath.Join(dir, "missing.zip"), asset); err == nil {
		t.Fatal("missing archive accepted")
	}
}

func containsAny(s string, parts []string) bool {
	for _, p := range parts {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

func TestClearStaleBackup(t *testing.T) {
	dir := t.TempDir()
	target, backup := filepath.Join(dir, "app"), filepath.Join(dir, "previous-install")
	if err := clearStaleBackup(applyPlan{Target: target, Backup: backup}); err != nil {
		t.Fatalf("no backup: %v", err)
	}
	if err := os.WriteFile(backup, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := clearStaleBackup(applyPlan{Target: target, Backup: backup}); err != nil || content(t, target) != "old" {
		t.Fatalf("an interrupted run must restore the app from its backup: %v", err)
	}
	if err := os.WriteFile(backup, []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := clearStaleBackup(applyPlan{Target: target, Backup: backup}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(backup); !os.IsNotExist(err) || content(t, target) != "old" {
		t.Fatal("a stale backup next to a live app must be removed")
	}
}

func TestMovePathFallsBackToCopy(t *testing.T) {
	shortReleaseTimeout(t)
	old := renameFile
	renameFile = func(string, string) error { return errors.New("cross-device link") }
	t.Cleanup(func() { renameFile = old })
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := movePath(file, filepath.Join(dir, "moved")); err != nil || content(t, filepath.Join(dir, "moved")) != "data" {
		t.Fatalf("file move: %v", err)
	}
	tree := filepath.Join(dir, "tree", "nested")
	if err := os.MkdirAll(tree, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tree, "f"), []byte("deep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := movePath(filepath.Join(dir, "tree"), filepath.Join(dir, "tree2")); err != nil {
		t.Fatal(err)
	}
	if content(t, filepath.Join(dir, "tree2", "nested", "f")) != "deep" {
		t.Fatal("directory not copied")
	}
	if _, err := os.Stat(filepath.Join(dir, "tree")); !os.IsNotExist(err) {
		t.Fatal("source directory not removed")
	}
	if err := movePath(filepath.Join(dir, "missing"), filepath.Join(dir, "x")); err == nil {
		t.Fatal("missing source accepted")
	}
}

func TestBundleSwapRoundTrip(t *testing.T) {
	shortReleaseTimeout(t)
	root := t.TempDir()
	bundle := filepath.Join(root, "adomnia.app")
	backup := filepath.Join(root, "previous-install")
	source := filepath.Join(root, "stage", "adomnia.app")
	for path, body := range map[string]string{filepath.Join(bundle, "v"): "old", filepath.Join(source, "v"): "new"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	swap := newInstallSwap(bundle, backup)
	if err := swap.backup(); err != nil {
		t.Fatal(err)
	}
	if err := swap.install(source); err != nil || content(t, filepath.Join(bundle, "v")) != "new" {
		t.Fatalf("install: %v", err)
	}
	if err := swap.restore(); err != nil || content(t, filepath.Join(bundle, "v")) != "old" {
		t.Fatalf("restore: %v", err)
	}
	if err := swap.backup(); err != nil {
		t.Fatal(err)
	}
	swap.finish()
	if _, err := os.Stat(backup); !os.IsNotExist(err) {
		t.Fatal("finish must delete the backup")
	}
	if err := swap.restore(); err == nil {
		t.Fatal("restore without a backup accepted")
	}
}

func TestWaitHelpers(t *testing.T) {
	if err := waitForParent(exitedPID(t), time.Second); err != nil {
		t.Fatalf("exited parent: %v", err)
	}
	if err := waitForParent(os.Getpid(), 100*time.Millisecond); err == nil {
		t.Fatal("a live parent must time out")
	}
	shortReleaseTimeout(t)
	if err := waitForUserDataRelease(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("an unusable data folder must fail")
	}
	if err := removeWithRetry(filepath.Join(t.TempDir(), "absent"), time.Millisecond); err != nil {
		t.Fatal(err)
	}
}

func TestConfirmStartupMarkers(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "pkg.zip.started")
	t.Setenv("ADOMNIA_UPDATE_CONFIRM", "")
	if err := ConfirmStartup("v1.0.0"); err != nil {
		t.Fatalf("no marker: %v", err)
	}
	t.Setenv("ADOMNIA_UPDATE_CONFIRM", "relative.zip.started")
	if err := ConfirmStartup("v1.0.0"); err == nil {
		t.Fatal("relative marker accepted")
	}
	t.Setenv("ADOMNIA_UPDATE_CONFIRM", marker)
	t.Setenv("ADOMNIA_UPDATE_VERSION", "v1.1.0")
	if err := ConfirmStartup("v1.0.9"); err == nil {
		t.Fatal("wrong build confirmed")
	}
	if !strings.Contains(content(t, marker+rejectedSuffix), "v1.0.9") {
		t.Fatal("rejection reason not written for the helper")
	}
	if err := ConfirmStartup("1.1.0"); err != nil || content(t, marker) != "1.1.0" {
		t.Fatalf("confirm: %v", err)
	}
	if os.Getenv("ADOMNIA_UPDATE_CONFIRM") != "" {
		t.Fatal("confirmation must clear its environment")
	}
	if err := OpenApplyLog(dir); err == nil {
		t.Fatal("missing apply log opened")
	}
}

func TestInstallTargetAndDetectInstall(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope", appEntry())
	if _, _, err := installTarget(missing); err == nil {
		t.Fatal("missing executable accepted")
	}
	if got := DetectInstall(missing); got.Kind != InstallManaged || got.SelfUpdate {
		t.Fatalf("install = %+v", got)
	}
	if err := syncInstallRecord(missing, "v1.0.0"); err != nil {
		t.Fatalf("an unregistered copy has nothing to sync: %v", err)
	}
	if exitStatus(nil) != "exit code 0" || exitStatus(errors.New("x")) != "x" {
		t.Fatal("exitStatus")
	}
}

func TestScheduleAndStartScheduled(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("macOS schedules an .app bundle")
	}
	dir := t.TempDir()
	m := NewManager(dir, "v1.0.0")
	if _, err := m.Schedule(true); err == nil {
		t.Fatal("schedule without a verified update accepted")
	}
	if err := m.StartScheduled(); err != nil {
		t.Fatalf("nothing scheduled: %v", err)
	}
	stage := filepath.Join(dir, "verified-1")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	m.prepared = stage
	m.state.Version = "v1.1.0"
	if _, err := m.Schedule(true); err == nil || !strings.Contains(err.Error(), "does not contain") {
		t.Fatalf("package without the app err = %v", err)
	}
	if err := os.WriteFile(filepath.Join(stage, appEntry()), []byte("app"), 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := m.Schedule(true)
	if err != nil || !s.Scheduled {
		t.Fatalf("schedule: %+v %v", s, err)
	}
	removeWhenReleased(t, m.scheduledHelp)
	var plan applyPlan
	raw, err := os.ReadFile(m.scheduledPlan)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &plan); err != nil || plan.Version != "v1.1.0" || plan.Archive != stage+".zip" || plan.Parent != os.Getpid() {
		t.Fatalf("plan = %+v err = %v", plan, err)
	}
	if s, _ = m.Check("stable", false); !s.Scheduled {
		t.Fatal("a scheduled update must not be re-checked")
	}
	// Without its plan the helper (a copy of this test binary) stops at once: nothing is replaced.
	if err := os.Remove(m.scheduledPlan); err != nil {
		t.Fatal(err)
	}
	if err := m.StartScheduled(); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(dir, "apply.log")
	deadline := time.Now().Add(15 * time.Second)
	for {
		if data, _ := os.ReadFile(logPath); strings.Contains(string(data), "helper:") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("helper never reported its failure")
		}
		time.Sleep(50 * time.Millisecond)
	}
	m.state.Scheduled = true
	m.scheduledPlan = ""
	if err := m.StartScheduled(); err == nil {
		t.Fatal("start without a prepared helper accepted")
	}
	if s, _ = m.Schedule(false); s.Scheduled {
		t.Fatal("unschedule ignored")
	}
}

// helperFixture prepara un'installazione isolata: l'"app" è una copia di questo binario di test,
// che in TestMain conferma o rifiuta l'avvio secondo le variabili d'ambiente.
func helperFixture(t *testing.T, tamper bool) *helperRun {
	t.Helper()
	root, appDir := t.TempDir(), t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(appDir, appEntry())
	if err := copyRegular(self, target, 0o700); err != nil {
		t.Fatal(err)
	}
	removeWhenReleased(t, target)
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	pkg := zipOf(t, map[string]string{appEntry(): string(append(data, []byte("fixture-v1.1.0")...))})
	archive := filepath.Join(root, "pkg.zip")
	if err := os.WriteFile(archive, pkg, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(pkg)
	if tamper {
		sum[0] ^= 0xff
	}
	raw, key := signedFixture(t, Manifest{Version: "v1.1.0", Assets: []Asset{{OS: runtime.GOOS, Arch: runtime.GOARCH, Size: int64(len(pkg)), SHA256: hex.EncodeToString(sum[:])}}})
	useKey(t, key)
	manifest := filepath.Join(root, "manifest.json")
	if err := os.WriteFile(manifest, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ADOMNIA_TEST_INSTALLED", "1") // a relaunched previous version exits at once
	return &helperRun{root: root, planPath: filepath.Join(root, "plan.json"), plan: applyPlan{
		Target: target, Executable: target, Archive: archive, Manifest: manifest, Version: "v1.1.0",
		Parent: exitedPID(t), UserData: t.TempDir(), Backup: filepath.Join(root, "previous-install"),
	}}
}

func runHelper(h *helperRun) error {
	err := h.install("v1.0.0")
	h.finalize(&err)
	return err
}

func TestHelperInstallInProcess(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("macOS bundle/codesign acceptance requires a packaged app")
	}
	t.Run("confirmed", func(t *testing.T) {
		t.Setenv("ADOMNIA_TEST_UPDATE_IMMEDIATE_EXIT", "1")
		h := helperFixture(t, false)
		if err := runHelper(h); err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(content(t, h.plan.Target), "fixture-v1.1.0") {
			t.Fatal("new version not installed")
		}
		for _, leftover := range []string{h.plan.Backup, h.plan.Archive, filepath.Join(h.root, "failed-update.json")} {
			if _, err := os.Stat(leftover); !os.IsNotExist(err) {
				t.Errorf("%s left behind", leftover)
			}
		}
	})
	t.Run("startup failure rolls back", func(t *testing.T) {
		t.Setenv("ADOMNIA_TEST_UPDATE_FAIL", "1")
		h := helperFixture(t, false)
		if err := runHelper(h); err == nil || !strings.Contains(err.Error(), "restored previous version") {
			t.Fatalf("err = %v", err)
		}
		if strings.HasSuffix(content(t, h.plan.Target), "fixture-v1.1.0") {
			t.Fatal("failed version kept")
		}
		if !strings.Contains(content(t, filepath.Join(h.root, "failed-update.json")), "v1.1.0") {
			t.Fatal("failure not recorded")
		}
	})
	t.Run("checksum rejected restarts previous", func(t *testing.T) {
		h := helperFixture(t, true)
		if err := runHelper(h); err == nil || !strings.Contains(err.Error(), "checksum") || !h.relaunched {
			t.Fatalf("err = %v relaunched = %v", err, h.relaunched)
		}
	})
	t.Run("wrong destination", func(t *testing.T) {
		h := helperFixture(t, false)
		h.plan.Target = filepath.Join(t.TempDir(), appEntry())
		if err := runHelper(h); err == nil || !strings.Contains(err.Error(), "invalid update destination") || h.relaunched {
			t.Fatalf("err = %v", err)
		}
	})
}
