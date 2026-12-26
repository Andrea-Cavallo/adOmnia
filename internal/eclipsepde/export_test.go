package eclipsepde

import (
	"archive/zip"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func zipEntries(t *testing.T, path string) (names []string, read func(string) string) {
	t.Helper()
	reader, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.Close() })
	for _, file := range reader.File {
		names = append(names, file.Name)
	}
	return names, func(name string) string {
		for _, file := range reader.File {
			if file.Name == name {
				content, _ := file.Open()
				defer func() { _ = content.Close() }()
				data, _ := io.ReadAll(content)
				return string(data)
			}
		}
		t.Fatalf("%s not in %s", name, path)
		return ""
	}
}

func TestExportWritesBundleJarsAndPinsFeatureVersions(t *testing.T) {
	root, _ := keplerWorkspace(t)
	writeText(t, filepath.Join(root, "core", "META-INF", "MANIFEST.MF"), strings.Replace(bundleManifest("core", "Export-Package: core"), "Bundle-Version: 1.0.0", "Bundle-Version: 1.2.0.qualifier", 1))
	writeText(t, filepath.Join(root, "core", "build.properties"), "bin.includes = META-INF/,\\\n               .,\\\n               plugin.xml,\\\n               icons/\nbin.excludes = icons/raw/\n")
	writeText(t, filepath.Join(root, "core", "plugin.xml"), "<plugin/>")
	writeText(t, filepath.Join(root, "core", "icons", "a.png"), "png")
	writeText(t, filepath.Join(root, "core", "icons", "raw", "a.psd"), "psd")
	writeText(t, filepath.Join(root, "core", "bin", "core", "Core.class"), "class")
	writeText(t, filepath.Join(root, "acme.feature", ".project"), `<projectDescription><name>acme.feature</name></projectDescription>`)
	writeText(t, filepath.Join(root, "acme.feature", "feature.xml"), `<feature id="acme.feature" version="2.0.0.qualifier"><plugin id="core" version="0.0.0" unpack="false"/><plugin id="org.eclipse.swt" version="0.0.0"/><plugin id="nowhere" version="0.0.0"/></feature>`)
	writeText(t, filepath.Join(root, "acme.feature", "build.properties"), "bin.includes = feature.xml\n")

	result, err := ExportBundles(root, filepath.Join(t.TempDir(), "out"), time.Date(2026, 11, 6, 9, 5, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if result.Qualifier != "v20261106-0905" || !slices.Contains(result.Bundles, "core_1.2.0.v20261106-0905.jar") {
		t.Fatalf("result = %+v", result)
	}
	if !hasProblem(result.Problems, "not compiled") {
		t.Fatalf("app has no classes and must be reported, not exported empty: %+v", result.Problems)
	}
	names, read := zipEntries(t, filepath.Join(result.Folder, "plugins", "core_1.2.0.v20261106-0905.jar"))
	if names[0] != "META-INF/MANIFEST.MF" || !slices.Contains(names, "core/Core.class") || !slices.Contains(names, "plugin.xml") || !slices.Contains(names, "icons/a.png") {
		t.Fatalf("entries = %v", names)
	}
	if slices.Contains(names, "icons/raw/a.psd") || slices.Contains(names, "build.properties") {
		t.Fatalf("bin.excludes and files outside bin.includes must stay out: %v", names)
	}
	if !strings.Contains(read("META-INF/MANIFEST.MF"), "Bundle-Version: 1.2.0.v20261106-0905") {
		t.Fatal("the qualifier must be applied in the manifest")
	}

	_, readFeature := zipEntries(t, filepath.Join(result.Folder, "features", "acme.feature_2.0.0.v20261106-0905.jar"))
	feature := readFeature("feature.xml")
	for _, want := range []string{`version="2.0.0.v20261106-0905"`, `id="core" version="1.2.0.v20261106-0905"`, `id="org.eclipse.swt" version="1.0.0"`} {
		if !strings.Contains(feature, want) {
			t.Fatalf("feature.xml misses %s:\n%s", want, feature)
		}
	}
	if !hasProblem(result.Problems, "nowhere") {
		t.Fatalf("a feature plug-in nobody has must be reported: %+v", result.Problems)
	}
}

// linkDir creates a directory link at link pointing at target: a symlink where the platform
// allows it, a junction on Windows (which needs no elevation).
func linkDir(link, target string) error {
	if err := os.Symlink(target, link); err == nil {
		return nil
	} else if junctionErr := exec.Command("cmd", "/c", "mklink", "/J", link, target).Run(); junctionErr == nil {
		return nil
	} else {
		return err
	}
}

func TestExportSkipsLinksInBinIncludes(t *testing.T) {
	root, _ := keplerWorkspace(t)
	writeText(t, filepath.Join(root, "core", "bin", "core", "Core.class"), "class")
	outside := t.TempDir()
	writeText(t, filepath.Join(outside, "secret.txt"), "secret")

	assertLinkNotExported := func(t *testing.T) {
		t.Helper()
		result, err := ExportBundles(root, filepath.Join(t.TempDir(), "out"), time.Date(2026, 11, 6, 9, 5, 0, 0, time.UTC))
		if err != nil {
			t.Fatalf("a link in bin.includes must not fail the export: %v", err)
		}
		for _, name := range result.Bundles {
			if !strings.HasPrefix(name, "core_") {
				continue
			}
			names, _ := zipEntries(t, filepath.Join(result.Folder, "plugins", name))
			for _, entry := range names {
				if strings.Contains(entry, "linked") {
					t.Fatalf("the link and its target must not be exported: %v", names)
				}
			}
		}
	}

	t.Run("file symlink", func(t *testing.T) {
		link := filepath.Join(root, "core", "bin", "linked.txt")
		if err := os.Symlink(filepath.Join(outside, "secret.txt"), link); err != nil {
			t.Skipf("file symlinks not available: %v", err)
		}
		assertLinkNotExported(t)
	})

	t.Run("directory junction", func(t *testing.T) {
		link := filepath.Join(root, "core", "bin", "linked")
		if err := linkDir(link, outside); err != nil {
			t.Skipf("directory links not available: %v", err)
		}
		assertLinkNotExported(t)
	})
}

func TestExportFeatureDoesNotInjectTargetVersionsIntoFeatureXML(t *testing.T) {
	root, target := keplerWorkspace(t)
	// A target bundle whose version qualifier is arbitrary manifest text.
	writeJar(t, filepath.Join(target, "plugins", "evil_1.0.0.jar"), "Manifest-Version: 1.0\nBundle-ManifestVersion: 2\nBundle-SymbolicName: evil\nBundle-Version: 1.0.0.x\"><injected\n")
	writeText(t, filepath.Join(root, "acme.feature", ".project"), `<projectDescription><name>acme.feature</name></projectDescription>`)
	writeText(t, filepath.Join(root, "acme.feature", "feature.xml"), `<feature id="acme.feature" version="2.0.0"><plugin id="evil" version="0.0.0"/></feature>`)
	writeText(t, filepath.Join(root, "acme.feature", "build.properties"), "bin.includes = feature.xml\n")

	result, err := ExportBundles(root, filepath.Join(t.TempDir(), "out"), time.Date(2026, 11, 6, 9, 5, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	var featureXML string
	for _, name := range result.Features {
		_, read := zipEntries(t, filepath.Join(result.Folder, "features", name))
		featureXML = read("feature.xml")
	}
	if strings.Contains(featureXML, "injected") {
		t.Fatalf("a target version must never be written into feature.xml verbatim:\n%s", featureXML)
	}
	if !strings.Contains(featureXML, `id="evil" version="0.0.0"`) {
		t.Fatalf("an unsafe version must be left at 0.0.0:\n%s", featureXML)
	}
	if !hasProblem(result.Problems, "evil") {
		t.Fatalf("the refused version must be reported: %+v", result.Problems)
	}
}
