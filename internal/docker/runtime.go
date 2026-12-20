package docker

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func hasDevServiceLabel(labels string) bool {
	for label := range strings.SplitSeq(labels, ",") {
		key, value, _ := strings.Cut(strings.TrimSpace(label), "=")
		switch key {
		case "io.quarkus.devservice", "io.quarkus.devservice.process-uuid", "io.quarkus.devservices.compose", "quarkus-dev-service":
			return true
		case "com.docker.compose.project":
			if strings.HasPrefix(value, "quarkus-devservices-") {
				return true
			}
		default:
			if strings.HasPrefix(key, "quarkus-dev-service-") {
				return true
			}
		}
	}
	return false
}

func parseLabContainers(out []byte, devOnly bool) []ContainerStatus {
	result := []ContainerStatus{}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		var raw struct {
			Labels string `json:"Labels"`
			ID     string `json:"ID"`
			Names  string `json:"Names"`
			Image  string `json:"Image"`
			State  string `json:"State"`
			Status string `json:"Status"`
			Ports  string `json:"Ports"`
		}
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			continue
		}
		if devOnly && !hasDevServiceLabel(raw.Labels) {
			continue
		}
		id := raw.ID
		if len(id) > 12 {
			id = id[:12]
		}
		result = append(result, ContainerStatus{
			ID:      id,
			Name:    raw.Names,
			Image:   raw.Image,
			State:   raw.State,
			Status:  raw.Status,
			Ports:   raw.Ports,
			Running: raw.State == "running",
			Health:  containerHealth(raw.Status),
		})
	}
	return result
}

// ─── helpers ─────────────────────────────────────────────────────────────────

func labProjectName(ids []string) string {
	safe := strings.Join(ids, "-")
	safe = strings.ReplaceAll(safe, "+", "-")
	safe = strings.ReplaceAll(safe, " ", "-")
	return "adomnia-" + safe
}

func labDir(projectName string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".adomnia", "labs", projectName)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("mkdir %s: %w", dir, err)
	}
	return dir, nil
}

func writeLabSupportFiles(dir string, ids []string) error {
	presets := getPresets()
	needsMockDB := false
	needsOtelConfig := false
	needsPrometheusConfig := false

	for _, id := range ids {
		preset, ok := presets[id]
		if !ok {
			continue
		}
		for _, svc := range preset.Services {
			for _, vol := range svc.Volumes {
				switch {
				case strings.HasPrefix(vol, "./mock-db.json:"):
					needsMockDB = true
				case strings.HasPrefix(vol, "./otel-config.yaml:"):
					needsOtelConfig = true
				case strings.HasPrefix(vol, "./prometheus.yml:"):
					needsPrometheusConfig = true
				}
			}
		}
	}

	files := map[string]string{}
	if needsMockDB {
		files["mock-db.json"] = "{\n  \"users\": [\n    { \"id\": 1, \"name\": \"Ada Lovelace\", \"role\": \"admin\" }\n  ],\n  \"health\": { \"ok\": true }\n}\n"
	}
	if needsOtelConfig {
		files["otel-config.yaml"] = "receivers:\n  otlp:\n    protocols:\n      grpc:\n        endpoint: 0.0.0.0:4317\n      http:\n        endpoint: 0.0.0.0:4318\nexporters:\n  debug:\n    verbosity: basic\nservice:\n  pipelines:\n    traces:\n      receivers: [otlp]\n      exporters: [debug]\n    metrics:\n      receivers: [otlp]\n      exporters: [debug]\n    logs:\n      receivers: [otlp]\n      exporters: [debug]\n"
	}
	if needsPrometheusConfig {
		files["prometheus.yml"] = "global:\n  scrape_interval: 15s\nscrape_configs:\n  - job_name: prometheus\n    static_configs:\n      - targets: ['localhost:9090']\n"
	}

	for name, content := range files {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err == nil {
			continue
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			return err
		}
	}
	return nil
}
