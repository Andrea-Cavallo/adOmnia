package eclipsepde

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type covPDEFetcher struct {
	fetchFunc    func(context.Context, string, int64) ([]byte, error)
	downloadFunc func(context.Context, string, int64, io.Writer) error
}

func (f covPDEFetcher) fetch(ctx context.Context, location string, limit int64) ([]byte, error) {
	if f.fetchFunc == nil {
		return nil, errP2NotFound
	}
	return f.fetchFunc(ctx, location, limit)
}

func (f covPDEFetcher) download(ctx context.Context, location string, limit int64, destination io.Writer) error {
	if f.downloadFunc == nil {
		return errors.New("unexpected download")
	}
	return f.downloadFunc(ctx, location, limit, destination)
}

type covPDERoundTripFunc func(*http.Request) (*http.Response, error)

func (f covPDERoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func covPDEUseCache(t *testing.T, cache string, err error) {
	t.Helper()
	original := p2CacheRoot
	p2CacheRoot = func() (string, error) { return cache, err }
	InvalidateTargetIndex("")
	t.Cleanup(func() {
		p2CacheRoot = original
		InvalidateTargetIndex("")
	})
}

func covPDETargetRoot(t *testing.T, body string) (string, string) {
	t.Helper()
	root := t.TempDir()
	target := filepath.Join(root, "p2.target")
	writeText(t, target, body)
	settings := TargetSettings{
		Active: "p2",
		Profiles: []TargetProfile{{
			Name: "p2", Kind: TargetEclipseDefinition, Path: "p2.target",
		}},
	}
	if err := SaveTargetSettings(root, settings); err != nil {
		t.Fatal(err)
	}
	return root, target
}

func covPDERepositoryFetcher(content, artifacts string) covPDEFetcher {
	const repository = "https://repo.test/p2"
	return covPDEFetcher{fetchFunc: func(_ context.Context, location string, _ int64) ([]byte, error) {
		switch location {
		case repository + "/content.xml":
			return []byte(content), nil
		case repository + "/artifacts.xml":
			return []byte(artifacts), nil
		default:
			return nil, errP2NotFound
		}
	}}
}

func TestCovPDEActiveTargetRejectsInvalidSettingsAndDefinitions(t *testing.T) {
	t.Run("malformed settings", func(t *testing.T) {
		root := t.TempDir()
		writeText(t, filepath.Join(root, filepath.FromSlash(TargetSettingsFile)), "{")
		if _, err := PreviewTargetP2(root); err == nil || !strings.Contains(err.Error(), "invalid") {
			t.Fatalf("PreviewTargetP2 error = %v", err)
		}
	})

	t.Run("no active profile", func(t *testing.T) {
		if _, _, err := activeTargetDefinition(t.TempDir()); err == nil || !strings.Contains(err.Error(), "not a .target file") {
			t.Fatalf("activeTargetDefinition error = %v", err)
		}
	})

	t.Run("active profile is a directory", func(t *testing.T) {
		root := t.TempDir()
		settings := TargetSettings{Active: "local", Profiles: []TargetProfile{{Name: "local", Kind: TargetLocalDirectory, Path: "."}}}
		if err := SaveTargetSettings(root, settings); err != nil {
			t.Fatal(err)
		}
		if _, _, err := activeTargetDefinition(root); err == nil || !strings.Contains(err.Error(), "not a .target file") {
			t.Fatalf("activeTargetDefinition error = %v", err)
		}
	})

	t.Run("missing target", func(t *testing.T) {
		root, target := covPDETargetRoot(t, `<target/>`)
		if err := os.Remove(target); err != nil {
			t.Fatal(err)
		}
		if _, err := PreviewTargetP2(root); err == nil {
			t.Fatal("a missing active target must fail")
		}
	})

	t.Run("malformed target", func(t *testing.T) {
		root, _ := covPDETargetRoot(t, `<target`)
		if _, err := PreviewTargetP2(root); err == nil || !strings.Contains(err.Error(), "malformed .target") {
			t.Fatalf("PreviewTargetP2 error = %v", err)
		}
	})
}

func TestCovPDEDownloadValidatesLocationsAndCacheRoot(t *testing.T) {
	root, _ := covPDETargetRoot(t, `<target><locations><location type="Directory" path="plugins"/></locations></target>`)
	if _, err := DownloadTargetP2(t.Context(), root, nil); err == nil || !strings.Contains(err.Error(), "no p2") {
		t.Fatalf("DownloadTargetP2 without p2 error = %v", err)
	}

	root, target := covPDETargetRoot(t, `<target><locations><location type="InstallableUnit"><unit id="a" version="1.0.0"/><repository location="https://repo.test/p2"/></location></locations></target>`)
	cacheErr := errors.New("cache unavailable")
	covPDEUseCache(t, "", cacheErr)
	if _, err := DownloadTargetP2(t.Context(), root, nil); !errors.Is(err, cacheErr) {
		t.Fatalf("DownloadTargetP2 cache error = %v", err)
	}
	if _, ok := readP2Lock(target); ok {
		t.Fatal("a cache root failure must not produce a lock")
	}
	if bundles := downloadedP2Bundles(target); bundles != nil {
		t.Fatalf("downloadedP2Bundles = %v", bundles)
	}
}

func TestCovPDEPreviewDeduplicatesRepositoriesAndKeysLockToTargetContent(t *testing.T) {
	cache := t.TempDir()
	covPDEUseCache(t, cache, nil)
	body := `<target><locations>
<location type="InstallableUnit"><repository location=" https://repo.test/a/ "/><repository location="https://repo.test/shared"/><unit id="a" version="1.0.0"/></location>
<location type="InstallableUnit"><repository location="https://repo.test/shared"/><repository location="https://repo.test/b"/><unit id="b"/><unit id="c"/></location>
</locations></target>`
	root, target := covPDETargetRoot(t, body)
	preview, err := PreviewTargetP2(root)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Locations != 2 || preview.Units != 3 || strings.Join(preview.Repositories, ",") != "https://repo.test/a/,https://repo.test/shared,https://repo.test/b" {
		t.Fatalf("preview = %+v", preview)
	}
	if preview.Downloaded {
		t.Fatal("preview reports a download before a lock exists")
	}

	wantBundles := []string{"a.jar", "b.jar"}
	if err := writeP2Lock(cache, target, p2Lock{Target: target, Bundles: wantBundles}); err != nil {
		t.Fatal(err)
	}
	preview, err = PreviewTargetP2(root)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Downloaded || preview.Bundles != 2 || strings.Join(downloadedP2Bundles(target), ",") != "a.jar,b.jar" {
		t.Fatalf("locked preview = %+v bundles = %v", preview, downloadedP2Bundles(target))
	}

	writeText(t, target, body+" ")
	preview, err = PreviewTargetP2(root)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Downloaded || downloadedP2Bundles(target) != nil {
		t.Fatal("editing the target must invalidate its content-keyed lock")
	}
}

func TestCovPDEPlanP2LocationReportsRepositoryAndArtifactProblems(t *testing.T) {
	const repository = "https://repo.test/p2"
	if wanted, problems, err := planP2Location(t.Context(), covPDEFetcher{}, P2Location{}); err != nil || len(wanted) != 0 || len(problems) != 1 || !strings.Contains(problems[0], "no repository") {
		t.Fatalf("empty location = %v %v %v", wanted, problems, err)
	}

	transportErr := errors.New("metadata transport failed")
	failing := covPDEFetcher{fetchFunc: func(context.Context, string, int64) ([]byte, error) { return nil, transportErr }}
	if _, _, err := planP2Location(t.Context(), failing, P2Location{Repositories: []string{repository}}); !errors.Is(err, transportErr) {
		t.Fatalf("content error = %v", err)
	}

	artifactsFailing := covPDEFetcher{fetchFunc: func(_ context.Context, location string, _ int64) ([]byte, error) {
		if strings.Contains(location, "Artifacts") || strings.Contains(location, "artifacts") {
			return nil, transportErr
		}
		if location == repository+"/content.xml" {
			return []byte(`<repository/>`), nil
		}
		return nil, errP2NotFound
	}}
	if _, _, err := planP2Location(t.Context(), artifactsFailing, P2Location{Repositories: []string{repository}}); !errors.Is(err, transportErr) {
		t.Fatalf("artifacts error = %v", err)
	}

	content := `<repository><units><unit id="a.bundle" version="1.0.0"><artifacts><artifact classifier="osgi.bundle" id="a.bundle" version="1.0.0"/></artifacts></unit></units></repository>`
	artifacts := `<repository><mappings><rule filter="(classifier=osgi.bundle)" output="${repoUrl}/plugins/${id}_${version}.jar"/></mappings><artifacts/></repository>`
	location := P2Location{Repositories: []string{repository}, Units: []P2Unit{{ID: "a.bundle", Version: "1.0.0"}}}
	wanted, problems, err := planP2Location(t.Context(), covPDERepositoryFetcher(content, artifacts), location)
	if err != nil {
		t.Fatal(err)
	}
	if len(wanted) != 0 || len(problems) != 1 || !strings.Contains(problems[0], "in no artifact repository") {
		t.Fatalf("wanted = %v problems = %v", wanted, problems)
	}
}

func TestCovPDELocateArtifactSkipsMissingKeysAndUnmappedRepositories(t *testing.T) {
	key := p2ArtifactKey{Classifier: "osgi.bundle", ID: "a.bundle", Version: "1.0.0"}
	bundleFilter, err := parseLDAPFilter("(classifier=osgi.bundle)")
	if err != nil {
		t.Fatal(err)
	}
	otherFilter, err := parseLDAPFilter("(classifier=other)")
	if err != nil {
		t.Fatal(err)
	}
	unmapped := &p2ArtifactRepository{
		URL:       "https://repo.test/unmapped",
		rules:     []p2MappingRule{{filter: otherFilter, output: "unused"}},
		artifacts: map[p2ArtifactKey]map[string]string{key: {"source": "unmapped"}},
	}
	mapped := &p2ArtifactRepository{
		URL:       "https://repo.test/mapped",
		rules:     []p2MappingRule{{filter: bundleFilter, output: "${repoUrl}/${classifier}/${id}_${version}.jar"}},
		artifacts: map[p2ArtifactKey]map[string]string{key: {"source": "mapped"}},
	}
	empty := &p2ArtifactRepository{artifacts: map[p2ArtifactKey]map[string]string{}}
	wanted, ok := locateArtifact([]*p2ArtifactRepository{empty, unmapped, mapped}, key)
	if !ok || wanted.url != "https://repo.test/mapped/osgi.bundle/a.bundle_1.0.0.jar" || wanted.properties["source"] != "mapped" {
		t.Fatalf("locateArtifact = %+v %v", wanted, ok)
	}
	if _, ok := locateArtifact([]*p2ArtifactRepository{unmapped}, key); ok {
		t.Fatal("an artifact without a matching mapping rule must not be located")
	}
	if _, ok := locateArtifact(nil, key); ok {
		t.Fatal("an empty repository list must not locate an artifact")
	}
}

func TestCovPDEFetchP2BundlesValidatesCacheDeduplicatesAndHonorsCancellation(t *testing.T) {
	t.Run("cache directory cannot be created", func(t *testing.T) {
		cache := filepath.Join(t.TempDir(), "file")
		writeText(t, cache, "not a directory")
		job := p2Job{cache: cache, fetcher: covPDEFetcher{}}
		if _, err := fetchP2Bundles(t.Context(), job, nil, &P2DownloadResult{}); err == nil {
			t.Fatal("a file used as the cache root must fail")
		}
	})

	t.Run("duplicate keys download once", func(t *testing.T) {
		cache := t.TempDir()
		downloads := 0
		fetcher := covPDEFetcher{downloadFunc: func(_ context.Context, _ string, _ int64, destination io.Writer) error {
			downloads++
			_, err := io.WriteString(destination, "jar")
			return err
		}}
		var progress []P2Progress
		job := p2Job{cache: cache, fetcher: fetcher, progress: func(update P2Progress) { progress = append(progress, update) }}
		item := p2Wanted{key: p2ArtifactKey{ID: "a.bundle", Version: "1.0.0"}, url: "https://repo.test/a.jar"}
		result := &P2DownloadResult{Problems: []string{}}
		bundles, err := fetchP2Bundles(t.Context(), job, []p2Wanted{item, item}, result)
		if err != nil {
			t.Fatal(err)
		}
		if downloads != 1 || result.Downloaded != 1 || len(bundles) != 1 || len(result.Problems) != 0 {
			t.Fatalf("downloads = %d result = %+v bundles = %v", downloads, result, bundles)
		}
		if len(progress) != 1 || progress[0].Done != 1 {
			t.Fatalf("progress = %+v", progress)
		}
	})

	t.Run("cancelled context stops the batch", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		fetcher := covPDEFetcher{downloadFunc: func(ctx context.Context, _ string, _ int64, _ io.Writer) error { return ctx.Err() }}
		job := p2Job{cache: t.TempDir(), fetcher: fetcher}
		item := p2Wanted{key: p2ArtifactKey{ID: "a.bundle", Version: "1.0.0"}, url: "https://repo.test/a.jar"}
		if _, err := fetchP2Bundles(ctx, job, []p2Wanted{item}, &P2DownloadResult{Problems: []string{}}); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation error = %v", err)
		}
	})
}

func TestCovPDEFetchP2BundleRejectsUnsafeNamesAndCleansFailedDownloads(t *testing.T) {
	for _, item := range []p2Wanted{
		{key: p2ArtifactKey{ID: "../outside", Version: "1.0.0"}},
		{key: p2ArtifactKey{ID: "a.bundle", Version: "1/2"}},
		{key: p2ArtifactKey{ID: "", Version: "1.0.0"}},
	} {
		if _, _, err := fetchP2Bundle(t.Context(), covPDEFetcher{}, t.TempDir(), item); err == nil || !strings.Contains(err.Error(), "unsafe bundle name") {
			t.Errorf("item %+v error = %v", item.key, err)
		}
	}

	item := p2Wanted{key: p2ArtifactKey{ID: "a.bundle", Version: "1.0.0"}, url: "https://repo.test/a.jar"}
	if _, _, err := fetchP2Bundle(t.Context(), covPDEFetcher{}, filepath.Join(t.TempDir(), "missing"), item); err == nil {
		t.Fatal("a missing temporary directory must fail")
	}

	t.Run("download error removes temporary and final files", func(t *testing.T) {
		directory := t.TempDir()
		downloadErr := errors.New("download failed")
		fetcher := covPDEFetcher{downloadFunc: func(_ context.Context, _ string, _ int64, destination io.Writer) error {
			_, _ = io.WriteString(destination, "partial")
			return downloadErr
		}}
		if _, _, err := fetchP2Bundle(t.Context(), fetcher, directory, item); !errors.Is(err, downloadErr) {
			t.Fatalf("download error = %v", err)
		}
		entries, err := os.ReadDir(directory)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Fatalf("failed download left files: %v", entries)
		}
	})

	t.Run("rename failure does not replace a directory", func(t *testing.T) {
		directory := t.TempDir()
		final := filepath.Join(directory, "a.bundle_1.0.0.jar")
		if err := os.Mkdir(final, 0o755); err != nil {
			t.Fatal(err)
		}
		fetcher := covPDEFetcher{downloadFunc: func(_ context.Context, _ string, _ int64, destination io.Writer) error {
			_, err := io.WriteString(destination, "jar")
			return err
		}}
		if _, _, err := fetchP2Bundle(t.Context(), fetcher, directory, item); err == nil {
			t.Fatal("renaming over a directory must fail")
		}
		info, err := os.Stat(final)
		if err != nil || !info.IsDir() {
			t.Fatalf("final path = %v %v", info, err)
		}
		entries, err := os.ReadDir(directory)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 1 || entries[0].Name() != filepath.Base(final) {
			t.Fatalf("rename failure left temporary files: %v", entries)
		}
	})
}

func TestCovPDEFetchP2BundlePrefersSHA256OverMD5(t *testing.T) {
	data := []byte("verified jar")
	sum := sha256.Sum256(data)
	item := p2Wanted{
		key: p2ArtifactKey{ID: "a.bundle", Version: "1.0.0"},
		url: "https://repo.test/a.jar",
		properties: map[string]string{
			"download.checksum.sha-256": strings.ToUpper(hex.EncodeToString(sum[:])),
			"download.md5":              strings.Repeat("0", 32),
		},
	}
	fetcher := covPDEFetcher{downloadFunc: func(_ context.Context, _ string, _ int64, destination io.Writer) error {
		_, err := destination.Write(data)
		return err
	}}
	directory := t.TempDir()
	file, reused, err := fetchP2Bundle(t.Context(), fetcher, directory, item)
	if err != nil || reused {
		t.Fatalf("fetchP2Bundle = %q %v %v", file, reused, err)
	}
	got, err := os.ReadFile(file)
	if err != nil || string(got) != string(data) {
		t.Fatalf("downloaded data = %q %v", got, err)
	}
}

func TestCovPDECachedBundleMatchesValidatesChecksumsAndSizes(t *testing.T) {
	directory := t.TempDir()
	file := filepath.Join(directory, "a.jar")
	data := []byte("abc")
	writeText(t, file, string(data))
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])

	cases := []struct {
		name       string
		path       string
		properties map[string]string
		want       bool
	}{
		{name: "missing file", path: filepath.Join(directory, "missing.jar"), want: false},
		{name: "no repository metadata", path: file, properties: map[string]string{}, want: false},
		{name: "malformed size", path: file, properties: map[string]string{"download.size": "large"}, want: false},
		{name: "matching size", path: file, properties: map[string]string{"download.size": "3"}, want: true},
		{name: "wrong size", path: file, properties: map[string]string{"download.size": "4"}, want: false},
		{name: "matching sha256", path: file, properties: map[string]string{"download.checksum.sha-256": strings.ToUpper(sha)}, want: true},
		{name: "wrong sha256", path: file, properties: map[string]string{"download.checksum.sha-256": strings.Repeat("0", 64)}, want: false},
		{name: "directory is not a cached jar", path: directory, properties: map[string]string{"download.checksum.sha-256": sha}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := cachedBundleMatches(tc.path, tc.properties); got != tc.want {
				t.Fatalf("cachedBundleMatches = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCovPDEP2LockFailuresAreContained(t *testing.T) {
	target := filepath.Join(t.TempDir(), "p2.target")
	writeText(t, target, `<target/>`)
	cache := t.TempDir()
	if _, err := lockPath(cache, filepath.Join(t.TempDir(), "missing.target")); err == nil {
		t.Fatal("lockPath must fail for a missing target")
	}
	if err := writeP2Lock(cache, filepath.Join(t.TempDir(), "missing.target"), p2Lock{}); err == nil {
		t.Fatal("writeP2Lock must fail for a missing target")
	}

	t.Run("cache root is a file", func(t *testing.T) {
		cacheFile := filepath.Join(t.TempDir(), "cache")
		writeText(t, cacheFile, "file")
		if err := writeP2Lock(cacheFile, target, p2Lock{}); err == nil {
			t.Fatal("a file used as the cache root must fail")
		}
	})

	t.Run("lock destination is a directory", func(t *testing.T) {
		cache := t.TempDir()
		file, err := lockPath(cache, target)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(file, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := writeP2Lock(cache, target, p2Lock{}); err == nil {
			t.Fatal("writing a lock over a directory must fail")
		}
	})

	t.Run("missing target and lock are cache misses", func(t *testing.T) {
		covPDEUseCache(t, t.TempDir(), nil)
		if _, ok := readP2Lock(filepath.Join(t.TempDir(), "missing.target")); ok {
			t.Fatal("a missing target must be a cache miss")
		}
		if _, ok := readP2Lock(target); ok {
			t.Fatal("a missing lock must be a cache miss")
		}
	})

	t.Run("malformed lock is a cache miss", func(t *testing.T) {
		cache := t.TempDir()
		covPDEUseCache(t, cache, nil)
		file, err := lockPath(cache, target)
		if err != nil {
			t.Fatal(err)
		}
		writeText(t, file, "not json")
		if _, ok := readP2Lock(target); ok {
			t.Fatal("a malformed lock must be a cache miss")
		}
	})
}

func TestCovPDEDownloadP2LocationsPropagatesPlanningFetchAndLockFailures(t *testing.T) {
	target := filepath.Join(t.TempDir(), "p2.target")
	writeText(t, target, `<target/>`)
	transportErr := errors.New("repository unavailable")
	failing := covPDEFetcher{fetchFunc: func(context.Context, string, int64) ([]byte, error) { return nil, transportErr }}
	job := p2Job{fetcher: failing, cache: t.TempDir(), targetPath: target}
	if _, err := downloadP2Locations(t.Context(), job, []P2Location{{Repositories: []string{"https://repo.test/p2"}}}); !errors.Is(err, transportErr) {
		t.Fatalf("planning error = %v", err)
	}

	cacheFile := filepath.Join(t.TempDir(), "cache")
	writeText(t, cacheFile, "file")
	job = p2Job{fetcher: covPDEFetcher{}, cache: cacheFile, targetPath: target}
	if _, err := downloadP2Locations(t.Context(), job, []P2Location{{}}); err == nil {
		t.Fatal("a bundle cache creation failure must stop the download")
	}

	cache := t.TempDir()
	lockFile, err := lockPath(cache, target)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(lockFile, 0o755); err != nil {
		t.Fatal(err)
	}
	job = p2Job{fetcher: covPDEFetcher{}, cache: cache, targetPath: target}
	if _, err := downloadP2Locations(t.Context(), job, nil); err == nil {
		t.Fatal("a lock write failure must stop the download")
	}
}

func TestCovPDEP2HTTPFetcherUsesOnlyTheInjectedRoundTripper(t *testing.T) {
	transportErr := errors.New("injected transport failure")
	requests := 0
	client := &http.Client{Transport: covPDERoundTripFunc(func(request *http.Request) (*http.Response, error) {
		requests++
		if request.Method != http.MethodGet {
			t.Errorf("method = %s", request.Method)
		}
		switch request.URL.Path {
		case "/failure":
			return nil, transportErr
		case "/missing":
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header), Request: request}, nil
		case "/broken":
			return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header), Request: request}, nil
		case "/large":
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("too large")), Header: make(http.Header), Request: request}, nil
		default:
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("metadata")), Header: make(http.Header), Request: request}, nil
		}
	})}
	fetcher := p2HTTPFetcher{client: client}
	data, err := fetcher.fetch(t.Context(), "https://repo.test/ok", 100)
	if err != nil || string(data) != "metadata" {
		t.Fatalf("fetch = %q %v", data, err)
	}
	if _, err := fetcher.fetch(t.Context(), "https://repo.test/failure", 100); !errors.Is(err, transportErr) {
		t.Fatalf("transport error = %v", err)
	}
	if _, err := fetcher.fetch(t.Context(), "https://repo.test/missing", 100); !errors.Is(err, errP2NotFound) {
		t.Fatalf("404 error = %v", err)
	}
	if _, err := fetcher.fetch(t.Context(), "https://repo.test/broken", 100); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("500 error = %v", err)
	}
	if _, err := fetcher.fetch(t.Context(), "https://repo.test/large", 3); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("size error = %v", err)
	}
	if requests != 5 {
		t.Fatalf("round trips = %d, want 5", requests)
	}
}

func TestCovPDEWalkP2RepositoryPropagatesSimpleRepositoryFailures(t *testing.T) {
	transportErr := errors.New("simple repository failed")
	const repository = "https://repo.test/p2"
	fetcher := covPDEFetcher{fetchFunc: func(_ context.Context, location string, _ int64) ([]byte, error) {
		if location == repository+"/content.jar" {
			return nil, transportErr
		}
		return nil, errP2NotFound
	}}
	if _, err := walkP2Repository(t.Context(), fetcher, repository, "Content", func(string, []byte) error { return nil }); !errors.Is(err, transportErr) {
		t.Fatalf("walkP2Repository error = %v", err)
	}
	if err := copyLimited(string([]byte{0}), 10, io.Discard); err == nil || errors.Is(err, errP2NotFound) {
		t.Fatalf("invalid local path error = %v", err)
	}
}

func TestCovPDEP2CacheRootReportsMissingOSCacheDirectory(t *testing.T) {
	cacheRoot := p2CacheRoot
	if runtime.GOOS == "windows" {
		t.Setenv("LocalAppData", "")
	} else {
		t.Setenv("XDG_CACHE_HOME", "")
		t.Setenv("HOME", "")
	}
	if _, err := cacheRoot(); err == nil || !strings.Contains(err.Error(), "no cache folder for p2 bundles") {
		t.Fatalf("cache root error = %v", err)
	}
}
