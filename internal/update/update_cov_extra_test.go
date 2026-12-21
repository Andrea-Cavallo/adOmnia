package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type covSwap struct {
	restoreErr error
	restored   bool
	finished   bool
	backedUp   bool
	installErr error
}

func (s *covSwap) backup() error { s.backedUp = true; return nil }
func (s *covSwap) install(string) error {
	return s.installErr
}
func (s *covSwap) restore() error {
	if s.restoreErr != nil {
		return s.restoreErr
	}
	s.restored = true
	return nil
}
func (s *covSwap) finish() { s.finished = true }

func TestUpdateCovExtraPlatformAssetAndFiles(t *testing.T) {
	good := Asset{OS: runtime.GOOS, Arch: runtime.GOARCH, Size: 10, SHA256: strings.Repeat("a", 64)}
	if a, err := platformAsset(Manifest{Assets: []Asset{{OS: "other", Arch: "x"}, good}}); err != nil || a.SHA256 != good.SHA256 {
		t.Fatalf("platformAsset = %+v %v", a, err)
	}
	if _, err := platformAsset(Manifest{Assets: []Asset{{OS: "other"}}}); err == nil || !strings.Contains(err.Error(), "no asset") {
		t.Fatalf("no asset err = %v", err)
	}
	for _, bad := range []Asset{
		{OS: runtime.GOOS, Arch: runtime.GOARCH, Size: 0, SHA256: strings.Repeat("a", 64)},
		{OS: runtime.GOOS, Arch: runtime.GOARCH, Size: 10, SHA256: "short"},
	} {
		if _, err := platformAsset(Manifest{Assets: []Asset{bad}}); err == nil || !strings.Contains(err.Error(), "invalid asset") {
			t.Fatalf("bad asset %+v err = %v", bad, err)
		}
	}
	// copyRegular error and success paths.
	dir := t.TempDir()
	if err := copyRegular(filepath.Join(dir, "missing"), filepath.Join(dir, "out"), 0o600); err == nil {
		t.Fatal("copy missing accepted")
	}
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	_ = os.WriteFile(src, []byte("data"), 0o600)
	if err := copyRegular(src, dst, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := copyRegular(src, dst, 0o600); err == nil {
		t.Fatal("copy over existing accepted")
	}
	content, _ := os.ReadFile(dst)
	if string(content) != "data" {
		t.Fatalf("copied = %q", content)
	}
	// verifyArchiveReader mismatch size and hash; verifyArchive missing.
	if err := verifyArchiveReader(strings.NewReader("abc"), Asset{Size: 2}); err == nil {
		t.Fatal("size mismatch accepted")
	}
	if err := verifyArchiveReader(strings.NewReader("abc"), Asset{Size: 3, SHA256: strings.Repeat("0", 64)}); err == nil {
		t.Fatal("hash mismatch accepted")
	}
	if err := verifyArchive(filepath.Join(dir, "missing.zip"), Asset{}); err == nil {
		t.Fatal("missing archive accepted")
	}

	// extractAndCheck missing executable and success.
	emptyZip := filepath.Join(dir, "empty.zip")
	if err := os.WriteFile(emptyZip, zipOf(t, map[string]string{"readme.txt": "x"}), 0o600); err != nil {
		t.Fatal(err)
	}
	stage := t.TempDir()
	if _, err := extractAndCheck(emptyZip, stage, "app.exe"); err == nil || !strings.Contains(err.Error(), "missing executable") {
		t.Fatalf("missing exe err = %v", err)
	}
	goodZip := filepath.Join(dir, "good.zip")
	if err := os.WriteFile(goodZip, zipOf(t, map[string]string{"app.exe": "binary"}), 0o600); err != nil {
		t.Fatal(err)
	}
	stage2 := t.TempDir()
	source, err := extractAndCheck(goodZip, stage2, "app.exe")
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(source); string(data) != "binary" {
		t.Fatalf("source = %q", data)
	}
	if _, err := extractAndCheck(filepath.Join(dir, "bad.zip"), t.TempDir(), "app"); err == nil {
		t.Fatal("bad zip accepted")
	}
	badZip := filepath.Join(dir, "bad.zip")
	_ = os.WriteFile(badZip, []byte("not a zip"), 0o600)
	if _, err := extractAndCheck(badZip, t.TempDir(), "app"); err == nil {
		t.Fatal("invalid zip accepted")
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestUpdateCovExtraApplyAndRollback(t *testing.T) {
	shortReleaseTimeout(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ADOMNIA_TEST_INSTALLED", "1")

	// StartScheduled error branches.
	missingDir := filepath.Join(t.TempDir(), "missing")
	m := &Manager{dir: missingDir}
	m.state.Scheduled = true
	m.prepared = "verified"
	m.scheduledPlan = "plan"
	m.scheduledHelp = "helper"
	if err := m.StartScheduled(); err == nil {
		t.Fatal("StartScheduled with missing dir succeeded")
	}
	m2 := &Manager{dir: t.TempDir()}
	m2.state.Scheduled = true
	m2.prepared = "verified"
	m2.scheduledPlan = filepath.Join(t.TempDir(), "plan.json")
	m2.scheduledHelp = filepath.Join(t.TempDir(), "missing-helper")
	if err := m2.StartScheduled(); err == nil {
		t.Fatal("StartScheduled with missing helper succeeded")
	}
	// StartScheduled without prepared plan/help.
	m3 := &Manager{dir: t.TempDir()}
	m3.state.Scheduled = true
	m3.prepared = "verified"
	if err := m3.StartScheduled(); err == nil || !strings.Contains(err.Error(), "not prepared") {
		t.Fatalf("missing prepared helper err = %v", err)
	}

	// waitForUserDataRelease empty dir returns nil after delay.
	oldDelay := userDataReleaseDelay
	_ = oldDelay
	if err := waitForUserDataRelease(""); err != nil {
		t.Fatal(err)
	}

	// finalize restores target from backup and reports restart failure.
	dir := t.TempDir()
	backup := filepath.Join(dir, "backup")
	target := filepath.Join(dir, "target")
	_ = os.WriteFile(backup, []byte("old"), 0o600)
	// A finished process stands in for the closed app: PID 0 would be the test's own process group on Unix.
	parent := exec.Command("go", "version")
	if err := parent.Run(); err != nil {
		t.Fatal(err)
	}
	h := &helperRun{plan: applyPlan{Target: target, Backup: backup, Executable: filepath.Join(dir, "missing-app"), Version: "v1.1.0", Parent: parent.Process.Pid}, root: dir, restartAllowed: true}
	runErr := errors.New("install failed")
	h.finalize(&runErr)
	if !strings.Contains(runErr.Error(), "previous version could not be restarted") {
		t.Fatalf("finalize err = %v", runErr)
	}
	if data, _ := os.ReadFile(target); string(data) != "old" {
		t.Fatalf("target restored = %q", data)
	}
	if _, err := os.Stat(filepath.Join(dir, "failed-update.json")); err != nil {
		t.Fatal("failure marker missing")
	}
	// finalize success removes marker.
	okErr := error(nil)
	h.finalize(&okErr)
	if _, err := os.Stat(filepath.Join(dir, "failed-update.json")); !os.IsNotExist(err) {
		t.Fatal("failure marker not removed")
	}

	// rollback restore failure.
	swap := &covSwap{restoreErr: errors.New("restore broke")}
	hb := &helperRun{plan: applyPlan{Target: filepath.Join(dir, "t"), Executable: self}, swap: swap}
	if err := hb.rollback("reason"); err == nil || !strings.Contains(err.Error(), "restore broke") {
		t.Fatalf("rollback restore err = %v", err)
	}
	// rollback success with launcher succeeding.
	swap = &covSwap{}
	hb = &helperRun{plan: applyPlan{Target: filepath.Join(dir, "t"), Executable: self}, swap: swap}
	if err := hb.rollback("reason"); err != nil || !swap.restored || !hb.relaunched {
		t.Fatalf("rollback ok = %v restored=%v relaunched=%v", err, swap.restored, hb.relaunched)
	}
	// rollbackWith returns restore error else cause.
	swap = &covSwap{restoreErr: errors.New("again")}
	hb.swap = swap
	if err := hb.rollbackWith("r", errors.New("cause")); err == nil || err.Error() != "again" {
		t.Fatalf("rollbackWith restore err = %v", err)
	}
	swap = &covSwap{}
	hb.swap = swap
	hb.relaunched = false
	if err := hb.rollbackWith("r", errors.New("cause")); err == nil || err.Error() != "cause" {
		t.Fatalf("rollbackWith cause err = %v", err)
	}
	// rollback restart failure.
	swap = &covSwap{}
	hb = &helperRun{plan: applyPlan{Executable: filepath.Join(dir, "missing"), Target: target}, swap: swap}
	if err := hb.rollback("reason"); err == nil || !strings.Contains(err.Error(), "could not restart") {
		t.Fatalf("rollback restart err = %v", err)
	}

	// confirmStartup removes files and finishes swap.
	swap = &covSwap{}
	archive := filepath.Join(dir, "a.zip")
	manifest := filepath.Join(dir, "m.json")
	planPath := filepath.Join(dir, "plan.json")
	marker := filepath.Join(dir, "started")
	for _, p := range []string{archive, manifest, planPath, marker} {
		_ = os.WriteFile(p, []byte("x"), 0o600)
	}
	hc := &helperRun{plan: applyPlan{Archive: archive, Manifest: manifest}, planPath: planPath, swap: swap}
	if err := hc.confirmStartup(marker); err != nil {
		t.Fatal(err)
	}
	if !swap.finished || hc.plan.Archive == "" {
		t.Fatal("confirmStartup did not finish")
	}
	for _, p := range []string{archive, manifest, planPath, marker} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s not removed", p)
		}
	}

	// awaitStartup: marker already exists -> confirm.
	swap = &covSwap{}
	dir2 := t.TempDir()
	marker2 := filepath.Join(dir2, "pkg.zip.started")
	_ = os.WriteFile(marker2, []byte("ok"), 0o600)
	h2 := &helperRun{plan: applyPlan{Archive: filepath.Join(dir2, "a"), Manifest: filepath.Join(dir2, "m")}, planPath: filepath.Join(dir2, "p"), swap: swap, root: dir2}
	cmd := exec.Command(self, "--update-test-parent")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if err := h2.awaitStartup(cmd, marker2); err != nil || !swap.finished {
		t.Fatalf("awaitStartup confirm err = %v", err)
	}
	// awaitStartup rejected marker -> rollback.
	swap = &covSwap{}
	marker3 := filepath.Join(dir2, "rej.zip.started")
	_ = os.WriteFile(marker3+rejectedSuffix, []byte("bad build"), 0o600)
	h3 := &helperRun{plan: applyPlan{Executable: self}, swap: swap, root: dir2}
	cmd3 := exec.Command(self, "--update-test-parent")
	if err := cmd3.Start(); err != nil {
		t.Fatal(err)
	}
	err = h3.awaitStartup(cmd3, marker3)
	if err == nil || !strings.Contains(err.Error(), "rejected its startup") {
		t.Fatalf("rejected startup err = %v", err)
	}
	if _, err := os.Stat(marker3 + rejectedSuffix); !os.IsNotExist(err) {
		t.Fatal("rejected marker not removed")
	}
	// awaitStartup child exits without marker -> rollback with exit status.
	swap = &covSwap{}
	h4 := &helperRun{plan: applyPlan{Executable: self}, swap: swap, root: dir2}
	cmd4 := exec.Command(self, "--update-test-parent")
	if err := cmd4.Start(); err != nil {
		t.Fatal(err)
	}
	err = h4.awaitStartup(cmd4, filepath.Join(dir2, "never.zip.started"))
	if err == nil || !strings.Contains(err.Error(), "exited before startup confirmation") {
		t.Fatalf("exited startup err = %v", err)
	}
	// launchNewVersion failure with nonexistent executable triggers rollback; restore success but restart fails.
	swap = &covSwap{}
	h5 := &helperRun{plan: applyPlan{Executable: filepath.Join(dir2, "missing-app"), Archive: filepath.Join(dir2, "a.zip"), Version: "v1.1.0"}, swap: swap}
	if _, _, err := h5.launchNewVersion(); err == nil {
		t.Fatal("launchNewVersion with missing exe succeeded")
	}

	// ConfirmStartup invalid marker write error.
	t.Setenv("ADOMNIA_UPDATE_CONFIRM", filepath.Join(dir, "missingdir", "x.zip.started"))
	t.Setenv("ADOMNIA_UPDATE_VERSION", "v1.0.0")
	if err := ConfirmStartup("v1.0.0"); err == nil {
		t.Fatal("ConfirmStartup into missing dir succeeded")
	}

	// clearStaleBackup restore failure when target parent is a file.
	blockedDir := t.TempDir()
	blockedFile := filepath.Join(blockedDir, "blocked")
	_ = os.WriteFile(blockedFile, []byte("x"), 0o600)
	backupFile := filepath.Join(blockedDir, "backup")
	_ = os.WriteFile(backupFile, []byte("old"), 0o600)
	if err := clearStaleBackup(applyPlan{Target: filepath.Join(blockedFile, "target"), Backup: backupFile}); err == nil {
		t.Fatal("clearStaleBackup restore into file path succeeded")
	}
	if _, err := os.Stat(backupFile); err != nil {
		t.Fatalf("the backup must survive: %v", err)
	}
}

func TestUpdateCovExtraSwapFailures(t *testing.T) {
	oldTimeout := fileReleaseTimeout
	fileReleaseTimeout = 50 * time.Millisecond
	t.Cleanup(func() { fileReleaseTimeout = oldTimeout })
	dir := t.TempDir()
	// fileSwap backup failure: target missing.
	if err := (&fileSwap{target: filepath.Join(dir, "missing"), backupPath: filepath.Join(dir, "bak"), mode: 0o600}).backup(); err == nil {
		t.Fatal("backup missing target succeeded")
	}
	// replaceInPlace source missing.
	src, dst := filepath.Join(dir, "missing-src"), filepath.Join(dir, "dst")
	_ = os.WriteFile(dst, []byte("x"), 0o600)
	if err := replaceInPlace(src, dst, 0o600); err == nil {
		t.Fatal("replace missing source succeeded")
	}
	// replaceInPlace rename failure with retry override.
	oldRename := renameFile
	renameFile = func(string, string) error { return errors.New("locked") }
	t.Cleanup(func() { renameFile = oldRename })
	if err := replaceInPlace(dst, filepath.Join(dir, "target2"), 0o600); err == nil || !strings.Contains(err.Error(), "cannot replace") {
		t.Fatalf("rename failure err = %v", err)
	}
	renameFile = oldRename
	if err := renameWithRetry(filepath.Join(dir, "missing"), filepath.Join(dir, "x")); err == nil {
		t.Fatal("renameWithRetry missing succeeded")
	}
	// bundleSwap restore failure: backup missing.
	bundle := &bundleSwap{target: filepath.Join(dir, "target-bundle"), backupPath: filepath.Join(dir, "missing-backup")}
	if err := bundle.restore(); err == nil || !strings.Contains(err.Error(), "cannot restore previous app") {
		t.Fatalf("bundle restore err = %v", err)
	}
	// newInstallSwap on regular file vs directory.
	file := filepath.Join(dir, "regular")
	_ = os.WriteFile(file, []byte("x"), 0o600)
	if _, ok := newInstallSwap(file, filepath.Join(dir, "b1")).(*fileSwap); !ok {
		t.Fatal("regular file should use fileSwap")
	}
	if _, ok := newInstallSwap(dir, filepath.Join(dir, "b2")).(*bundleSwap); !ok {
		t.Fatal("directory should use bundleSwap")
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestUpdateCovExtraPreparedAndManager(t *testing.T) {
	dir := t.TempDir()
	m := NewManager(dir, "v1.0.0")
	if m.reusePrepared(context.Background(), release{Tag: "v1.1.0"}) {
		t.Fatal("reuse with no prepared file succeeded")
	}
	badDir := filepath.Join(t.TempDir(), "file")
	_ = os.WriteFile(badDir, []byte("x"), 0o600)
	mBad := NewManager(badDir, "v1.0.0")
	_ = os.WriteFile(filepath.Join(filepath.Dir(badDir), preparedDownloadFile), []byte("verified-x"), 0o600)
	// OpenRoot on a file fails.
	_ = os.MkdirAll(badDir, 0o755)
	if mBad.reusePrepared(context.Background(), release{Tag: "v1.1.0"}) {
		t.Fatal("reuse on non-directory dir succeeded")
	}
	// Prepare valid signed stage.
	stage := filepath.Join(dir, "verified-cov")
	_ = os.Mkdir(stage, 0o700)
	archive := []byte("archive-bytes")
	hash := sha256.Sum256(archive)
	asset := Asset{Name: "a.zip", URL: "https://github.com/Andrea-Cavallo/adOmnia/releases/download/v1.2.3/a.zip", OS: runtime.GOOS, Arch: runtime.GOARCH, Size: int64(len(archive)), SHA256: hex.EncodeToString(hash[:])}
	raw, key := signedFixture(t, Manifest{Version: "v1.2.3", Assets: []Asset{asset}})
	oldKey := PublicKey
	PublicKey = key
	t.Cleanup(func() { PublicKey = oldKey })
	_ = os.WriteFile(stage+".zip", archive, 0o600)
	_ = os.WriteFile(stage+".json", raw, 0o600)
	_ = os.WriteFile(filepath.Join(dir, preparedDownloadFile), []byte("verified-cov"), 0o600)
	// Missing manifest.
	_ = os.Remove(stage + ".json")
	if NewManager(dir, "v1.0.0").reusePrepared(context.Background(), release{Tag: "v1.2.3"}) {
		t.Fatal("reuse without manifest succeeded")
	}
	_ = os.WriteFile(stage+".json", raw, 0o600)
	// Missing zip.
	_ = os.Rename(stage+".zip", stage+".zip.bak")
	if NewManager(dir, "v1.0.0").reusePrepared(context.Background(), release{Tag: "v1.2.3"}) {
		t.Fatal("reuse without zip succeeded")
	}
	_ = os.Rename(stage+".zip.bak", stage+".zip")
	// Downgrade/current version.
	if NewManager(dir, "v1.5.0").reusePrepared(context.Background(), release{Tag: "v1.2.3"}) {
		t.Fatal("reuse downgrade succeeded")
	}
	// Canceled context.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if NewManager(dir, "v1.0.0").reusePrepared(ctx, release{Tag: "v1.2.3"}) {
		t.Fatal("reuse canceled context succeeded")
	}
	// Invalid manifest payload.
	_ = os.WriteFile(stage+".json", []byte("{bad"), 0o600)
	if NewManager(dir, "v1.0.0").reusePrepared(context.Background(), release{Tag: "v1.2.3"}) {
		t.Fatal("reuse invalid manifest succeeded")
	}
	_ = os.WriteFile(stage+".json", raw, 0o600)
	// Invalid filename in ready-download.
	_ = os.WriteFile(filepath.Join(dir, preparedDownloadFile), []byte("notverified"), 0o600)
	if NewManager(dir, "v1.0.0").reusePrepared(context.Background(), release{Tag: "v1.2.3"}) {
		t.Fatal("reuse bad filename succeeded")
	}
	_ = os.WriteFile(filepath.Join(dir, preparedDownloadFile), []byte("verified-cov"), 0o600)
	// Stage is a file, not dir.
	_ = os.RemoveAll(stage)
	_ = os.WriteFile(stage, []byte("x"), 0o600)
	if NewManager(dir, "v1.0.0").reusePrepared(context.Background(), release{Tag: "v1.2.3"}) {
		t.Fatal("reuse non-directory stage succeeded")
	}

	// Manager cache/failure state loading.
	dir2 := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir2, "failed-update.json"), []byte(`{"version":"v1.1.0","error":"boom"}`), 0o600)
	_ = os.WriteFile(filepath.Join(dir2, "apply.log"), []byte("log"), 0o600)
	_ = os.WriteFile(filepath.Join(dir2, "releases-cache.json"), []byte(`{bad`), 0o600)
	m2 := NewManager(dir2, "v1.0.0")
	st := m2.Status()
	if st.Phase != "rollback" || st.FailedVersion != "v1.1.0" || !st.ApplyLogAvailable || st.FailureReason != "boom" {
		t.Fatalf("failure state = %+v", st)
	}
	// Check invalid channel and dev current.
	if _, err := m2.Check("nightly", false); err == nil {
		t.Fatal("invalid channel accepted")
	}
	dev := NewManager(t.TempDir(), "dev")
	if st, err := dev.Check("stable", false); err != nil || st.Phase != "dev" {
		t.Fatalf("dev check = %+v %v", st, err)
	}
	// Download without signed update.
	if _, err := dev.Download(); err == nil || !strings.Contains(err.Error(), "No signed update") {
		t.Fatalf("Download without update err = %v", err)
	}
	// Cancel no-op.
	dev.Cancel()
	// VerifyEnvelope malformed paths.
	if _, err := VerifyEnvelope([]byte("{bad"), key); err == nil {
		t.Fatal("bad envelope accepted")
	}
	if _, err := VerifyEnvelope([]byte(`{"payload":"!!!","signature":"!!!"}`), key); err == nil {
		t.Fatal("bad base64 envelope accepted")
	}
	if _, err := VerifyEnvelope([]byte(`{"payload":"e30=","signature":"e30="}`), "!!!"); err == nil {
		t.Fatal("bad key accepted")
	}
	// allowedURL.
	for raw, want := range map[string]bool{
		"https://github.com/Andrea-Cavallo/adOmnia/releases/download/v1/x.zip":  true,
		"http://github.com/Andrea-Cavallo/adOmnia/releases/download/v1/x.zip":   false,
		"https://user@github.com/Andrea-Cavallo/adOmnia/releases/download/v1/x": false,
		"https://evil.com/x": false,
	} {
		if got := allowedURL(raw); got != want {
			t.Errorf("allowedURL(%q) = %v want %v", raw, got, want)
		}
	}
	// fetchBody error branches.
	m3 := NewManager(t.TempDir(), "v1.0.0")
	if _, err := m3.fetchBody(context.Background(), "https://evil.com/x", 10); err == nil {
		t.Fatal("untrusted fetchBody url accepted")
	}
	url := "https://github.com/Andrea-Cavallo/adOmnia/releases/download/v1/x"
	m3.client = func(time.Duration) *http.Client {
		return &http.Client{Transport: memoryTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 500, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
		})}
	}
	if _, err := m3.fetchBody(context.Background(), url, 10); err == nil || !strings.Contains(err.Error(), "update endpoint: 500") {
		t.Fatalf("fetchBody 500 err = %v", err)
	}
	m3.client = func(time.Duration) *http.Client {
		return &http.Client{Transport: memoryTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("0123456789")), Header: make(http.Header)}, nil
		})}
	}
	if _, err := m3.fetchBody(context.Background(), url, 3); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("fetchBody too large err = %v", err)
	}
	// Check fetch non-200 and bad json.
	m3.client = func(time.Duration) *http.Client {
		return &http.Client{Transport: memoryTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
		})}
	}
	if _, err := m3.Check("stable", true); err == nil {
		t.Fatal("Check 503 succeeded")
	}
	m3.client = func(time.Duration) *http.Client {
		return &http.Client{Transport: memoryTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{bad")), Header: make(http.Header)}, nil
		})}
	}
	if _, err := m3.Check("stable", true); err == nil {
		t.Fatal("Check bad json succeeded")
	}
	// Download failure paths: manifest fetch non-200, bad version, invalid asset, binary 500, checksum mismatch.
	manifestURL := "https://github.com/Andrea-Cavallo/adOmnia/releases/download/v1.1.0/update-manifest.json"
	releaseOne := release{Tag: "v1.1.0", Assets: []releaseAsset{{Name: "update-manifest.json", URL: manifestURL}}}
	m3.selected = releaseOne
	m3.client = func(time.Duration) *http.Client {
		return &http.Client{Transport: memoryTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
		})}
	}
	if err := m3.download(context.Background(), releaseOne); err == nil {
		t.Fatal("download manifest 404 succeeded")
	}
	// Bad signature envelope.
	m3.client = func(time.Duration) *http.Client {
		return &http.Client{Transport: memoryTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{bad")), Header: make(http.Header)}, nil
		})}
	}
	if err := m3.download(context.Background(), releaseOne); err == nil {
		t.Fatal("download bad manifest succeeded")
	}
	// Version mismatch.
	rawMismatch, mismatchKey := signedFixture(t, Manifest{Version: "v9.9.9"})
	PublicKey = mismatchKey
	m3.client = func(time.Duration) *http.Client {
		return &http.Client{Transport: memoryTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(rawMismatch))), Header: make(http.Header)}, nil
		})}
	}
	if err := m3.download(context.Background(), releaseOne); err == nil || !strings.Contains(err.Error(), "version mismatch") {
		t.Fatalf("version mismatch err = %v", err)
	}
	// Invalid asset URL.
	rawBadAsset, badAssetKey := signedFixture(t, Manifest{Version: "v1.1.0", Assets: []Asset{{OS: runtime.GOOS, Arch: runtime.GOARCH, Size: 1, SHA256: strings.Repeat("a", 64), URL: "https://evil.test/x"}}})
	PublicKey = badAssetKey
	m3.client = func(time.Duration) *http.Client {
		return &http.Client{Transport: memoryTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(rawBadAsset))), Header: make(http.Header)}, nil
		})}
	}
	if err := m3.download(context.Background(), releaseOne); err == nil || !strings.Contains(err.Error(), "No valid update package") {
		t.Fatalf("bad asset err = %v", err)
	}
	// Valid manifest but binary 500.
	goodURL := "https://github.com/Andrea-Cavallo/adOmnia/releases/download/v1.1.0/pkg.zip"
	pkg := []byte("package")
	sum := sha256.Sum256(pkg)
	rawGood, goodKey := signedFixture(t, Manifest{Version: "v1.1.0", Assets: []Asset{{Name: "pkg.zip", URL: goodURL, OS: runtime.GOOS, Arch: runtime.GOARCH, Size: int64(len(pkg)), SHA256: hex.EncodeToString(sum[:])}}})
	PublicKey = goodKey
	m3.client = func(time.Duration) *http.Client {
		return &http.Client{Transport: memoryTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() == manifestURL {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(rawGood))), Header: make(http.Header)}, nil
			}
			return &http.Response{StatusCode: 500, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
		})}
	}
	if err := m3.download(context.Background(), releaseOne); err == nil || !strings.Contains(err.Error(), "download failed: 500") {
		t.Fatalf("binary 500 err = %v", err)
	}
	// Checksum mismatch body.
	m3.client = func(time.Duration) *http.Client {
		return &http.Client{Transport: memoryTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() == manifestURL {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(rawGood))), Header: make(http.Header)}, nil
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("wrong")), Header: make(http.Header)}, nil
		})}
	}
	if err := m3.download(context.Background(), releaseOne); err == nil || !strings.Contains(err.Error(), "checksum rejected") {
		t.Fatalf("checksum err = %v", err)
	}
	// check release selection pieces.
	if r := chooseRelease([]release{{Tag: "v1.1.0-beta.1", Assets: []releaseAsset{{Name: "update-manifest.json"}}}}, "v1.0.0", "stable"); r != nil {
		t.Fatalf("prerelease chosen for stable: %+v", r)
	}
	if r := chooseRelease([]release{{Tag: "v1.1.0", Draft: true, Assets: []releaseAsset{{Name: "update-manifest.json"}}}}, "v1.0.0", "beta"); r != nil {
		t.Fatalf("draft chosen: %+v", r)
	}
	_ = CompareSemver("bad", "v1.0.0")
	_ = os.Remove(filepath.Join(badDir, preparedDownloadFile))
}
