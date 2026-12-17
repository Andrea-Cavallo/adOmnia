package themes

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

// TestMain points the package-wide bbolt store and the skins directory at a
// throwaway directory, so no test touches the real user configuration.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "adomnia-themes-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := storage.Open(dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	storage.Close()
	_ = os.RemoveAll(dir) // best-effort cleanup of the temp directory
	os.Exit(code)
}

func validTheme(name string) Theme {
	colors := map[string]string{}
	for _, token := range requiredColorTokens {
		colors[token] = "#101010"
	}
	colors["text-1"] = "#FFFFFF"
	return Theme{Name: name, Colors: colors, Fonts: ThemeFonts{Sans: "Inter"}}
}

func TestThemeStoreCRUDAndExportImport(t *testing.T) {
	tm := NewThemeManager()

	if err := tm.SaveTheme(validTheme("Ocean")); err != nil {
		t.Fatalf("save: %v", err)
	}
	themes, err := tm.GetThemes()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	idx := slices.IndexFunc(themes, func(th Theme) bool { return th.Name == "Ocean" })
	if idx < 0 {
		t.Fatalf("saved theme missing from %v", themes)
	}
	saved := themes[idx]
	if !strings.HasPrefix(saved.ID, "theme-") || saved.CreatedAt == "" || saved.UpdatedAt == "" {
		t.Fatalf("save must assign ID and timestamps, got %+v", saved)
	}

	got, err := tm.GetTheme(saved.ID)
	if err != nil || got.Name != "Ocean" || got.Colors["text-1"] != "#FFFFFF" {
		t.Fatalf("get: %+v %v", got, err)
	}

	exported, err := tm.ExportTheme(saved.ID)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if !strings.Contains(exported, "\n  \"") || !strings.Contains(exported, `"Ocean"`) {
		t.Fatalf("export should be indented JSON, got %s", exported)
	}

	imported, err := tm.ImportTheme(exported)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if imported.ID == saved.ID || imported.Name != "Ocean" {
		t.Fatalf("import must assign a fresh ID: %+v", imported)
	}

	path := filepath.Join(t.TempDir(), "theme.json")
	if err := os.WriteFile(path, []byte(exported), 0o600); err != nil {
		t.Fatal(err)
	}
	fromFile, err := tm.ImportThemeFile(path)
	if err != nil || fromFile.Name != "Ocean" {
		t.Fatalf("import file: %+v %v", fromFile, err)
	}

	for _, id := range []string{saved.ID, imported.ID, fromFile.ID} {
		if err := tm.DeleteTheme(id); err != nil {
			t.Fatalf("delete %s: %v", id, err)
		}
	}
	if _, err := tm.GetTheme(saved.ID); err == nil || !strings.Contains(err.Error(), "theme not found") {
		t.Fatalf("deleted theme should be gone, got %v", err)
	}
}

func TestThemeStoreErrors(t *testing.T) {
	tm := NewThemeManager()
	if _, err := tm.ExportTheme("missing"); err == nil {
		t.Fatal("export of a missing theme should fail")
	}
	if _, err := tm.ImportTheme("{not json"); err == nil || !strings.Contains(err.Error(), "parse theme JSON") {
		t.Fatalf("invalid JSON import: %v", err)
	}
	if _, err := tm.ImportThemeFile(filepath.Join(t.TempDir(), "nope.json")); err == nil {
		t.Fatal("missing file import should fail")
	}
	// Deleting an unknown id is a no-op, not an error.
	if err := tm.DeleteTheme("never-existed"); err != nil {
		t.Fatalf("delete unknown: %v", err)
	}
}

func TestActiveThemeIDRoundTrip(t *testing.T) {
	tm := NewThemeManager()
	if err := tm.SetActiveThemeID("builtin-nord"); err != nil {
		t.Fatal(err)
	}
	got, err := tm.GetActiveThemeID()
	if err != nil || got != "builtin-nord" {
		t.Fatalf("active theme = %q, %v", got, err)
	}
}

func TestValidateThemeReportsProblems(t *testing.T) {
	tm := NewThemeManager()

	nilColors := tm.ValidateTheme(Theme{Name: " "})
	if nilColors.Valid || len(nilColors.Errors) != 2 {
		t.Fatalf("empty name + nil colors should give two errors, got %+v", nilColors)
	}

	partial := Theme{Name: "Partial", Colors: map[string]string{"accent": "#fff"}}
	res := tm.ValidateTheme(partial)
	if res.Valid {
		t.Fatal("theme without required tokens must be invalid")
	}
	if !slices.Contains(res.Errors, "missing required color token: surface-0") {
		t.Fatalf("missing token not reported: %v", res.Errors)
	}
	if !slices.Contains(res.Errors, "at least 1 font must be defined (sans, mono, or serif)") {
		t.Fatalf("missing font not reported: %v", res.Errors)
	}
	if !slices.Contains(res.Warnings, "missing optional color token: method-get") {
		t.Fatalf("optional token warning missing: %v", res.Warnings)
	}

	if ok := tm.ValidateTheme(validTheme("Good")); !ok.Valid || len(ok.Errors) != 0 {
		t.Fatalf("valid theme rejected: %+v", ok)
	}
}

func TestCheckContrastLevels(t *testing.T) {
	tm := NewThemeManager()
	theme := Theme{Colors: map[string]string{
		"text-1":    "#FFF", // short hex, white on black = 21:1
		"surface-0": "#000000",
		"surface-1": "#767676",
		"text-2":    "oklch(80% 0 0)",
		"text-3":    "#12345",
		"surface-2": "#000000",
		"accent":    "#GG0000",
	}}
	results := tm.CheckContrast(theme)
	if len(results) != len(contrastPairs) {
		t.Fatalf("expected %d results, got %d", len(contrastPairs), len(results))
	}
	byPair := map[string]ContrastResult{}
	for _, r := range results {
		byPair[r.Pair] = r
	}

	tests := []struct {
		pair  string
		level string
		ratio float64
	}{
		{"text-1/surface-0", "AAA", 21},
		{"text-2/surface-0", "Skipped (non-hex color)", 0},
		{"text-3/surface-2", "Skipped (non-hex color)", 0},
		{"accent/surface-0", "Skipped (non-hex color)", 0},
	}
	for _, tc := range tests {
		got := byPair[tc.pair]
		if got.Level != tc.level || got.Ratio != tc.ratio {
			t.Errorf("%s: got level %q ratio %v, want %q %v", tc.pair, got.Level, got.Ratio, tc.level, tc.ratio)
		}
	}
	white := byPair["text-1/surface-1"]
	if white.Level != "AA" || !white.AANormal || white.AAANormal {
		t.Errorf("white on #767676 should be AA only, got %+v", white)
	}

	missing := tm.CheckContrast(Theme{Colors: map[string]string{}})
	if missing[0].Level != "Unknown" {
		t.Errorf("missing tokens should be Unknown, got %+v", missing[0])
	}

	fail := tm.CheckContrast(Theme{Colors: map[string]string{"text-1": "#111111", "surface-0": "#000000"}})
	if fail[0].Level != "Fail" || fail[0].AALarge {
		t.Errorf("near-black on black should fail, got %+v", fail[0])
	}
}

func TestRelativeLuminanceRejectsBadChannels(t *testing.T) {
	for _, color := range []string{"#zz0000", "#00zz00", "#0000zz", "#1234"} {
		if _, err := relativeLuminance(color); err == nil {
			t.Errorf("%s should be rejected", color)
		}
	}
}

func TestSkinsDirectorySaveAndScan(t *testing.T) {
	tm := NewThemeManager()
	dir := tm.GetSkinsDirectory()
	if filepath.Dir(dir) != storage.DataDir() {
		t.Fatalf("skins dir %s should live under %s", dir, storage.DataDir())
	}

	path, err := tm.SaveSkinToDirectory(validTheme("Saved Skin"))
	if err != nil {
		t.Fatalf("save skin: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })

	noID := filepath.Join(dir, "anonymous.json")
	writeFile(t, noID, `{"name":"Anon"}`)
	writeFile(t, filepath.Join(dir, "broken.json"), `{nope`)
	writeFile(t, filepath.Join(dir, "readme.txt"), `ignored`)
	if err := os.MkdirAll(filepath.Join(dir, "sub.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, name := range []string{"anonymous.json", "broken.json", "readme.txt", "sub.json"} {
			_ = os.RemoveAll(filepath.Join(dir, name))
		}
	})

	skins, err := tm.ScanSkinsDirectory()
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, s := range skins {
		names[s.Name] = s.ID
	}
	if names["Anon"] != "anonymous" {
		t.Errorf("skin without ID should take the file name, got %v", names)
	}
	if _, ok := names["Saved Skin"]; !ok {
		t.Errorf("saved skin missing from scan: %v", names)
	}
	if len(skins) != 2 {
		t.Errorf("only the two valid JSON skins should load, got %d", len(skins))
	}
}

func TestScanThemeDirectoryTagsSource(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "plain.json"), `{"name":"Plain"}`)
	writeFile(t, filepath.Join(dir, "meta.json"), `{"id":"x","name":"Meta","meta":{"mode":"dark"}}`)
	writeFile(t, filepath.Join(dir, "bad.json"), `[`)

	themes, err := scanThemeDirectory(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(themes) != 2 {
		t.Fatalf("want 2 themes, got %d", len(themes))
	}
	for _, th := range themes {
		if th.Meta["source"] != "data/themes" {
			t.Errorf("%s missing source tag: %v", th.Name, th.Meta)
		}
		if th.Name == "Plain" && th.ID != "plain" {
			t.Errorf("ID should default to file name, got %q", th.ID)
		}
		if th.Name == "Meta" && (th.ID != "x" || th.Meta["mode"] != "dark") {
			t.Errorf("existing meta must be kept: %+v", th)
		}
	}

	if _, err := scanThemeDirectory(filepath.Join(dir, "missing")); !os.IsNotExist(err) {
		t.Fatalf("missing dir should be IsNotExist, got %v", err)
	}
}

func TestScanProjectThemesDirectoryReadsCwdData(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "data", "themes", "local.json"), `{"name":"Local"}`)
	t.Chdir(dir)

	dirs := projectThemeDirectories()
	if !slices.Contains(dirs, filepath.Join(dir, "data", "themes")) {
		t.Fatalf("cwd data/themes missing from %v", dirs)
	}

	themes, err := NewThemeManager().ScanProjectThemesDirectory()
	if err != nil {
		t.Fatal(err)
	}
	// The relative "data/themes" and "<cwd>/data/themes" are deduplicated by
	// their cleaned path only, so the same folder can be read through both.
	count := 0
	for _, th := range themes {
		if th.Name == "Local" {
			count++
		}
	}
	if count < 1 || count > 2 {
		t.Fatalf("Local theme should be found via cwd, got %d in %v", count, themes)
	}
}

func TestImportSkinFromURL(t *testing.T) {
	good := validTheme("Remote")
	good.ID = "remote-skin"
	body, err := jsonutil.Marshal(good)
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/good":
			_, _ = w.Write(body)
		case "/invalid":
			_, _ = w.Write([]byte(`{"name":""}`))
		case "/garbage":
			_, _ = w.Write([]byte(`<html>`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	tm := NewThemeManager()
	theme, err := tm.ImportSkinFromURL(srv.URL + "/good")
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	saved := filepath.Join(tm.GetSkinsDirectory(), "remote-skin.json")
	t.Cleanup(func() { _ = os.Remove(saved) })
	if theme.Name != "Remote" {
		t.Fatalf("unexpected theme %+v", theme)
	}
	if _, err := os.Stat(saved); err != nil {
		t.Fatalf("imported skin not written: %v", err)
	}

	tests := []struct{ path, want string }{
		{"/missing", "status 404"},
		{"/invalid", "imported skin is invalid"},
		{"/garbage", "parse skin JSON"},
	}
	for _, tc := range tests {
		if _, err := tm.ImportSkinFromURL(srv.URL + tc.path); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want %q, got %v", tc.path, tc.want, err)
		}
	}
	if _, err := tm.ImportSkinFromURL("http://127.0.0.1:1/unreachable"); err == nil {
		t.Error("unreachable URL should fail")
	}
}

func TestWatcherDetectsNewModifiedAndDeletedSkins(t *testing.T) {
	tm := NewThemeManager()
	_ = tm.StopWatching()
	if err := tm.StartWatching(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tm.StopWatching() })
	if !tm.IsWatching() {
		t.Fatal("watcher should be active")
	}
	if err := tm.StartWatching(); err == nil {
		t.Fatal("second start must report the watcher is already active")
	}
	if got := tm.GetChangedSkins(); len(got) != 0 {
		t.Fatalf("no changes expected yet, got %v", got)
	}

	dir := tm.GetSkinsDirectory()
	path := filepath.Join(dir, "watched.json")
	writeFile(t, path, `{"name":"W"}`)
	tm.checkForChanges(dir)
	if got := tm.GetChangedSkins(); !slices.Contains(got, "watched") {
		t.Fatalf("new skin not reported: %v", got)
	}

	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, future, future); err != nil {
		t.Fatal(err)
	}
	tm.checkForChanges(dir)
	if got := tm.GetChangedSkins(); !slices.Contains(got, "watched") {
		t.Fatalf("modified skin not reported: %v", got)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	tm.checkForChanges(dir)
	if got := tm.GetChangedSkins(); !slices.Contains(got, "watched") {
		t.Fatalf("deleted skin not reported: %v", got)
	}

	if err := tm.StopWatching(); err != nil || tm.IsWatching() {
		t.Fatalf("stop: %v active=%v", err, tm.IsWatching())
	}
}

func TestTokenNamespaceCoversRequiredTokens(t *testing.T) {
	ns := NewThemeManager().GetTokenNamespace()
	colors := ns["color"]
	for _, token := range requiredColorTokens {
		idx := slices.IndexFunc(colors, func(d TokenDefinition) bool { return d.Key == token })
		if idx < 0 {
			t.Errorf("required token %s undocumented", token)
			continue
		}
		if !colors[idx].Required {
			t.Errorf("token %s should be documented as required", token)
		}
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
