package java

import (
	"archive/zip"
	"bytes"
	"encoding/json/v2"
	"path/filepath"
	"strings"
)

func quarkusManifest(paths []string) bool {
	for _, path := range paths {
		if data, err := readLimited(path); err == nil && bytes.Contains(data, []byte("io.quarkus")) {
			return true
		}
	}
	return false
}

// QuarkusMetadata reads only resolved project dependencies, without running a build.
func QuarkusMetadata(libs []Library, repository, gradle string) []SpringProperty {
	var properties []SpringProperty
	for _, lib := range libs {
		if !lib.Downloaded || !LibraryCoordinateValid(lib.GroupID, lib.ArtifactID, lib.Version) {
			continue
		}
		path := ArtifactPath(repository, lib.GroupID, lib.ArtifactID, lib.Version, "")
		if !isFile(path) {
			path = GradleArtifactPath(gradle, lib.GroupID, lib.ArtifactID, lib.Version, "")
		}
		if path != "" {
			properties = append(properties, quarkusJarProperties(path)...)
		}
	}
	return properties
}

type configDocItem struct {
	Path struct {
		Property string `json:"property"`
	} `json:"path"`
	Type    string          `json:"type"`
	Default string          `json:"defaultValue"`
	Source  string          `json:"sourceType"`
	Element string          `json:"sourceElementName"`
	Items   []configDocItem `json:"items"`
}

func quarkusJarProperties(path string) []SpringProperty {
	jar, err := zip.OpenReader(path)
	if err != nil {
		return nil
	}
	defer jar.Close()
	// totalRead bounds the aggregate metadata bytes read from one jar: duplicate-named
	// entries must not multiply the per-entry cap into an unbounded total.
	totalRead := 0
	var model struct {
		Roots []configDocItem `json:"configRoots"`
	}
	var docs struct {
		Elements map[string]struct {
			Description string `json:"description"`
		} `json:"elements"`
	}
	for _, entry := range jar.File {
		if totalRead > maxQuarkusMetadataBytes {
			break
		}
		switch entry.Name {
		case "META-INF/quarkus-config-doc/quarkus-config-model.json":
			data := readZipEntry(entry)
			totalRead += len(data)
			if json.Unmarshal(data, &model) != nil {
				return nil
			}
		case "META-INF/quarkus-config-doc/quarkus-config-javadoc.json":
			data := readZipEntry(entry)
			totalRead += len(data)
			_ = json.Unmarshal(data, &docs)
		}
	}
	var props []SpringProperty
	var visit func([]configDocItem)
	visit = func(items []configDocItem) {
		for _, item := range items {
			if strings.HasPrefix(item.Path.Property, "quarkus.") && len(item.Items) == 0 {
				props = append(props, SpringProperty{Name: item.Path.Property, Type: item.Type, Default: item.Default, Description: docs.Elements[item.Source+"."+item.Element].Description, Source: SourceMetadata, Origin: filepath.Base(path)})
			}
			if len(item.Items) > 0 {
				visit(item.Items)
			}
		}
	}
	visit(model.Roots)
	return props
}
