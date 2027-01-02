package eclipsepde

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func covPDECleanTargetCache(t *testing.T) {
	t.Helper()
	InvalidateTargetIndex("")
	t.Cleanup(func() { InvalidateTargetIndex("") })
}

func TestCovPDECachedProfileIndexRejectsInvalidProfiles(t *testing.T) {
	covPDECleanTargetCache(t)
	missing := filepath.Join(t.TempDir(), "missing")
	if _, err := cachedProfileIndex(TargetProfile{Kind: TargetLocalDirectory, Path: missing}); err == nil {
		t.Fatal("a missing local target must fail during fingerprinting")
	}
	if _, err := cachedProfileIndex(TargetProfile{Kind: TargetEclipseDefinition, Path: missing}); err == nil {
		t.Fatal("a missing .target must fail during fingerprinting")
	}

	file := filepath.Join(t.TempDir(), "target")
	writeText(t, file, "not a directory")
	if _, err := cachedProfileIndex(TargetProfile{Kind: TargetLocalDirectory, Path: file}); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("local file error = %v", err)
	}

	malformed := filepath.Join(t.TempDir(), "broken.target")
	writeText(t, malformed, "<target")
	if _, err := cachedProfileIndex(TargetProfile{Kind: TargetEclipseDefinition, Path: malformed}); err == nil || !strings.Contains(err.Error(), "malformed .target") {
		t.Fatalf("malformed target error = %v", err)
	}
}

func TestCovPDEProfileFingerprintIncludesMissingDirectoriesAndP2Bundles(t *testing.T) {
	covPDECleanTargetCache(t)
	t.Run("directory location", func(t *testing.T) {
		root := t.TempDir()
		target := filepath.Join(root, "local.target")
		writeText(t, target, `<target><locations><location type="Directory" path="plugins"/></locations></target>`)
		profile := TargetProfile{Kind: TargetEclipseDefinition, Path: target}
		before, err := profileFingerprint(profile)
		if err != nil || before == "" {
			t.Fatalf("missing directory fingerprint = %q %v", before, err)
		}
		writeJar(t, filepath.Join(root, "plugins", "a.jar"), "Bundle-SymbolicName: a\nBundle-Version: 1.0.0\n")
		after, err := profileFingerprint(profile)
		if err != nil {
			t.Fatal(err)
		}
		if before == after {
			t.Fatal("adding a jar to a previously missing location must change the fingerprint")
		}
	})

	t.Run("downloaded p2 bundle", func(t *testing.T) {
		cache := t.TempDir()
		covPDEUseCache(t, cache, nil)
		root := t.TempDir()
		target := filepath.Join(root, "p2.target")
		writeText(t, target, `<target><locations><location type="InstallableUnit"><unit id="a" version="1.0.0"/><repository location="https://repo.test/p2"/></location></locations></target>`)
		jar := filepath.Join(root, "a.jar")
		if err := writeP2Lock(cache, target, p2Lock{Target: target, Bundles: []string{jar}}); err != nil {
			t.Fatal(err)
		}
		profile := TargetProfile{Kind: TargetEclipseDefinition, Path: target}
		before, err := profileFingerprint(profile)
		if err != nil || before == "" {
			t.Fatalf("missing p2 bundle fingerprint = %q %v", before, err)
		}
		writeText(t, jar, "jar")
		after, err := profileFingerprint(profile)
		if err != nil {
			t.Fatal(err)
		}
		if before == after {
			t.Fatal("restoring a missing p2 bundle must change the fingerprint")
		}
	})
}

func TestCovPDEIndexedFileRecognizesOnlyBundleMetadata(t *testing.T) {
	for _, tc := range []struct {
		path string
		name string
		want bool
	}{
		{path: "bundle.JAR", name: "bundle.JAR", want: true},
		{path: "META-INF/manifest.mf", name: "manifest.mf", want: true},
		{path: "META-INF/MANIFEST.MF", name: "MANIFEST.MF", want: true},
		{path: "readme.txt", name: "readme.txt", want: false},
		{path: "manifest.mf.txt", name: "manifest.mf.txt", want: false},
	} {
		if got := indexedFile(tc.path, tc.name); got != tc.want {
			t.Errorf("indexedFile(%q, %q) = %v, want %v", tc.path, tc.name, got, tc.want)
		}
	}
}

func TestCovPDEInvalidateTargetIndexScopesPathAndKind(t *testing.T) {
	covPDECleanTargetCache(t)
	first := t.TempDir()
	second := t.TempDir()
	firstLocal := TargetProfile{Name: "first", Kind: TargetLocalDirectory, Path: first}
	firstEclipse := TargetProfile{Name: "first", Kind: TargetEclipseDefinition, Path: first}
	secondLocal := TargetProfile{Name: "second", Kind: TargetLocalDirectory, Path: second}
	for _, profile := range []TargetProfile{firstLocal, firstEclipse, secondLocal} {
		targetIndexCache.put(cacheKeyOf(profile), cachedIndex{fingerprint: "fingerprint", index: NewBundleIndex()})
	}
	InvalidateTargetIndex(first)
	targetIndexCache.mu.Lock()
	defer targetIndexCache.mu.Unlock()
	if len(targetIndexCache.entries) != 1 || len(targetIndexCache.order) != 1 {
		t.Fatalf("cache entries = %v order = %v", targetIndexCache.entries, targetIndexCache.order)
	}
	if _, ok := targetIndexCache.entries[cacheKeyOf(secondLocal)]; !ok {
		t.Fatal("invalidating one path must preserve other targets")
	}
}

func TestCovPDETargetPlatformValidatesProfilesAndCachesIndexes(t *testing.T) {
	covPDECleanTargetCache(t)
	platform := NewTargetPlatform()
	if err := platform.Add(TargetProfile{}); err == nil || !strings.Contains(err.Error(), "needs a name") {
		t.Fatalf("empty profile error = %v", err)
	}
	if _, err := platform.Validate(nil); err == nil || !strings.Contains(err.Error(), "no active") {
		t.Fatalf("Validate without an active profile error = %v", err)
	}

	first := t.TempDir()
	second := t.TempDir()
	writeJar(t, filepath.Join(first, "a.jar"), "Bundle-SymbolicName: a\nBundle-Version: 1.0.0\n")
	if err := platform.Add(TargetProfile{Name: "first", Kind: TargetLocalDirectory, Path: first}); err != nil {
		t.Fatal(err)
	}
	if err := platform.Add(TargetProfile{Name: "second", Kind: TargetLocalDirectory, Path: second}); err != nil {
		t.Fatal(err)
	}
	if err := platform.SetActive("first"); err != nil {
		t.Fatal(err)
	}
	index, err := platform.Index()
	if err != nil {
		t.Fatal(err)
	}
	cached, err := platform.Index()
	if err != nil || cached != index {
		t.Fatalf("second Index = %p %v, want cached %p", cached, err, index)
	}
	if err := platform.Remove("second"); err != nil {
		t.Fatal(err)
	}
	if platform.Active != "first" {
		t.Fatalf("removing an inactive profile changed Active to %q", platform.Active)
	}

	file := filepath.Join(t.TempDir(), "file")
	writeText(t, file, "file")
	for _, tc := range []struct {
		path string
		want bool
	}{
		{path: first, want: true},
		{path: file, want: false},
		{path: filepath.Join(first, "missing"), want: false},
	} {
		if got := (TargetProfile{Path: tc.path}).IsUsable(); got != tc.want {
			t.Errorf("IsUsable(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestCovPDETargetPlatformIndexWarningsAndErrors(t *testing.T) {
	covPDECleanTargetCache(t)
	missing := filepath.Join(t.TempDir(), "missing.target")
	if _, err := indexProfile(TargetProfile{Kind: TargetEclipseDefinition, Path: missing}); err == nil {
		t.Fatal("indexProfile must propagate a missing .target")
	}
	malformed := filepath.Join(t.TempDir(), "broken.target")
	writeText(t, malformed, "<target")
	if _, err := indexProfile(TargetProfile{Kind: TargetEclipseDefinition, Path: malformed}); err == nil {
		t.Fatal("indexProfile must propagate a malformed .target")
	}

	root := t.TempDir()
	target := filepath.Join(root, "warnings.target")
	writeText(t, target, `<target><locations><location type="Directory" path="missing"/><location type="Feature"><feature id="feature" version="1.0.0"/></location></locations></target>`)
	index, err := indexProfile(TargetProfile{Kind: TargetEclipseDefinition, Path: target})
	if err != nil {
		t.Fatal(err)
	}
	if len(index.Problems) != 2 || !strings.Contains(index.Problems[0].Message, "target location is not available") || !strings.Contains(index.Problems[1].Message, "1 feature locations") {
		t.Fatalf("problems = %+v", index.Problems)
	}

	absolute := t.TempDir()
	definition := &TargetDefinition{Locations: []TargetLocation{{Kind: "Directory", Path: "relative"}, {Kind: "Directory", Path: absolute}}}
	directories := definitionDirectories(target, definition)
	if len(directories) != 2 || directories[0] != filepath.Join(root, "relative") || directories[1] != absolute {
		t.Fatalf("definitionDirectories = %v", directories)
	}

	file := filepath.Join(t.TempDir(), "file")
	writeText(t, file, "file")
	platform := NewTargetPlatform()
	if err := platform.Add(TargetProfile{Name: "file", Kind: TargetLocalDirectory, Path: file}); err != nil {
		t.Fatal(err)
	}
	if err := platform.SetActive("file"); err != nil {
		t.Fatal(err)
	}
	if _, err := platform.Validate(nil); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("Validate index error = %v", err)
	}
}

func TestCovPDEIndexP2BundlesReportsMissingFilesAndLockProblems(t *testing.T) {
	covPDECleanTargetCache(t)
	cache := t.TempDir()
	covPDEUseCache(t, cache, nil)
	root := t.TempDir()
	target := filepath.Join(root, "p2.target")
	writeText(t, target, `<target/>`)
	validJar := filepath.Join(root, "valid.jar")
	missingJar := filepath.Join(root, "missing.jar")
	writeJar(t, validJar, "Bundle-SymbolicName: valid\nBundle-Version: 1.0.0\n")
	lock := p2Lock{Target: target, Bundles: []string{validJar, missingJar}, Problems: []string{"checksum mismatch"}}
	if err := writeP2Lock(cache, target, lock); err != nil {
		t.Fatal(err)
	}
	index := NewBundleIndex()
	indexP2Bundles(index, target, &TargetDefinition{P2: []P2Location{{}}})
	if len(index.All()) != 1 || index.All()[0].Bundle.SymbolicName != "valid" {
		t.Fatalf("indexed bundles = %+v", index.All())
	}
	if len(index.Problems) != 2 || !strings.Contains(index.Problems[0].Message, "missing from the cache") || !strings.Contains(index.Problems[1].Message, "p2: checksum mismatch") {
		t.Fatalf("problems = %+v", index.Problems)
	}

	empty := NewBundleIndex()
	indexP2Bundles(empty, target, &TargetDefinition{})
	if len(empty.Problems) != 0 {
		t.Fatalf("a target without p2 locations produced problems: %+v", empty.Problems)
	}
}

func TestCovPDELocalCacheEntryReplacementDoesNotGrowLRUOrder(t *testing.T) {
	cache := &indexCache{entries: map[string]cachedIndex{}}
	first := cachedIndex{fingerprint: "one", index: NewBundleIndex()}
	second := cachedIndex{fingerprint: "two", index: NewBundleIndex()}
	cache.put("key", first)
	if _, ok := cache.get("key", "two"); ok {
		t.Fatal("a different fingerprint must not hit the cache")
	}
	cache.put("key", second)
	got, ok := cache.get("key", "two")
	if !ok || got != second.index || len(cache.order) != 1 {
		t.Fatalf("replacement = %p %v order = %v", got, ok, cache.order)
	}
}

func TestCovPDEReadFileCappedReportsMissingFiles(t *testing.T) {
	if _, err := readFileCapped(filepath.Join(t.TempDir(), "missing"), 10); !os.IsNotExist(err) {
		t.Fatalf("readFileCapped error = %v", err)
	}
}
