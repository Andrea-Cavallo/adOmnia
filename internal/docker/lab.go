// Package docker controls the adOmnia Lab, a Docker Compose set of local services (databases, brokers and more) that adOmnia starts, monitors and restarts. Only containers that belong to the lab are touched.
package docker

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

// ─── types ───────────────────────────────────────────────────────────────────

type DockerService struct {
	Image       string            `json:"image"`
	Ports       []string          `json:"ports"`
	Environment map[string]string `json:"environment,omitempty"`
	Volumes     []string          `json:"volumes,omitempty"`
	Command     string            `json:"command,omitempty"`
	DependsOn   []string          `json:"dependsOn,omitempty"`
	Restart     string            `json:"restart,omitempty"`
	HealthCheck *HealthCheck      `json:"healthCheck,omitempty"`
	Networks    []string          `json:"networks,omitempty"`
}

type HealthCheck struct {
	Test     []string `json:"test"`
	Interval string   `json:"interval"`
	Timeout  string   `json:"timeout"`
	Retries  int      `json:"retries"`
}

type PresetDef struct {
	ID          string                   `json:"id"`
	Name        string                   `json:"name"`
	Description string                   `json:"description"`
	Tag         string                   `json:"tag"`
	Services    map[string]DockerService `json:"services"`
	Volumes     []string                 `json:"volumes,omitempty"`
	Networks    []string                 `json:"networks,omitempty"`
	EnvVars     map[string]string        `json:"envVars"`
	ReadmeIntro string                   `json:"readmeIntro"`
	ReadmeSteps []string                 `json:"readmeSteps"`
}

type LabOutput struct {
	ComposeContent string `json:"composeContent"`
	EnvContent     string `json:"envContent"`
	ReadmeContent  string `json:"readmeContent"`
}

// ─── Runtime types ───────────────────────────────────────────────────────────

type ContainerStatus struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Image   string `json:"image"`
	State   string `json:"state"`
	Status  string `json:"status"`
	Ports   string `json:"ports"`
	Running bool   `json:"running"`
	// Health is the healthcheck state: healthy, unhealthy, starting, or empty without a healthcheck.
	Health string `json:"health,omitempty"`
}

type LabRunResult struct {
	ProjectName string   `json:"projectName"`
	Dir         string   `json:"dir"`
	Ids         []string `json:"ids"`
	Output      string   `json:"output"`
}

type LabInfo struct {
	ProjectName string `json:"projectName"`
	Status      string `json:"status"`
	ConfigFiles string `json:"configFiles"`
}

type DockerLabError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details string `json:"details,omitempty"`
}

func (e DockerLabError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return e.Code
}

// ─── DockerLab struct ────────────────────────────────────────────────────────

type DockerLab struct{}

func NewDockerLab() *DockerLab {
	return &DockerLab{}
}

func (d *DockerLab) GetPresets() []PresetDef {
	presets := getPresets()
	result := make([]PresetDef, 0, len(presets))
	for _, p := range presets {
		result = append(result, p)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func (d *DockerLab) GenerateLab(ids []string) *LabOutput {
	presets := getPresets()
	selected := make([]PresetDef, 0, len(ids))
	for _, id := range ids {
		if p, ok := presets[id]; ok {
			selected = append(selected, p)
		}
	}
	merged := mergePresets(selected)
	randomizeLabPasswords(merged.env)
	return &LabOutput{
		ComposeContent: renderCompose(ids, merged),
		EnvContent:     renderEnvFile(ids, merged.env),
		ReadmeContent:  renderLabReadme(selected),
	}
}

// randomizeLabPasswords sostituisce i valori delle chiavi password del lab con password
// casuali generate per questa generazione: i default dei preset (postgres, root, admin,
// guest…) sono pubblici, quindi le credenziali reali vivono solo nel .env del lab,
// scritto con permessi 0600. Porte e nomi utente restano quelli del preset.
func randomizeLabPasswords(env map[string]string) {
	for key := range env {
		if strings.HasSuffix(strings.ToUpper(key), "PASSWORD") {
			env[key] = rand.Text()
		}
	}
}

// ─── Runtime methods ─────────────────────────────────────────────────────────

func (d *DockerLab) LabUp(ids []string) (*LabRunResult, error) {
	lab := d.GenerateLab(ids)
	projectName := labProjectName(ids)

	dir, err := labDir(projectName)
	if err != nil {
		return nil, fmt.Errorf("failed to create lab directory: %w", err)
	}

	composePath := filepath.Join(dir, "docker-compose.yml")
	if err := os.WriteFile(composePath, []byte(lab.ComposeContent), 0644); err != nil {
		return nil, fmt.Errorf("failed to write compose file: %w", err)
	}
	// Il .env contiene le password del lab: solo il proprietario può leggerlo.
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(lab.EnvContent), 0600); err != nil {
		return nil, fmt.Errorf("failed to write .env file: %w", err)
	}
	if err := writeLabSupportFiles(dir, ids); err != nil {
		return nil, fmt.Errorf("failed to prepare lab files: %w", err)
	}

	if err := ensureDockerReady(); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	out, err := runDockerCommand(ctx, dir, "compose", "-f", composePath, "-p", projectName, "config", "--quiet")
	if err != nil {
		return nil, DockerLabError{
			Code:    "invalid_compose_file",
			Message: "Generated compose file is invalid. Review the preset configuration and retry.",
			Details: strings.TrimSpace(string(out)),
		}
	}

	out, err = runDockerCommand(ctx, dir, "compose", "-f", composePath, "-p", projectName, "pull")
	if err != nil {
		if isDockerDaemonUnavailable(string(out), err) {
			return nil, dockerDaemonError(string(out))
		}
		return nil, DockerLabError{
			Code:    "image_pull_failure",
			Message: "Docker could not pull one or more images. Check your connection or registry access and retry.",
			Details: strings.TrimSpace(string(out)),
		}
	}

	out, err = runDockerCommand(ctx, dir, "compose", "-f", composePath, "-p", projectName, "up", "-d", "--remove-orphans")
	if err != nil {
		if isDockerDaemonUnavailable(string(out), err) {
			return nil, dockerDaemonError(string(out))
		}
		return nil, DockerLabError{
			Code:    "compose_up_failure",
			Message: "Docker Compose could not launch the selected lab.",
			Details: strings.TrimSpace(string(out)),
		}
	}

	return &LabRunResult{
		ProjectName: projectName,
		Dir:         dir,
		Ids:         ids,
		Output:      string(out),
	}, nil
}

func (d *DockerLab) LabDown(projectName string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	cmd := procutil.CommandContext(ctx, "docker", "compose", "-p", projectName, "down", "--remove-orphans")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("docker compose down failed: %w\n%s", err, string(out))
	}
	return string(out), nil
}

func (d *DockerLab) LabStatus(projectName string) ([]ContainerStatus, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cmd := procutil.CommandContext(ctx, "docker", "ps", "-a",
		"--filter", "label=com.docker.compose.project="+projectName,
		"--format", "{{json .}}",
	)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("docker ps failed: %w", err)
	}

	return parseLabContainers(out, false), nil
}

// QuarkusDevServices lists externally managed services without granting Lab control over them.
func (d *DockerLab) QuarkusDevServices() ([]ContainerStatus, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := procutil.CommandContext(ctx, "docker", "ps", "--format", "{{json .}}").Output()
	if err != nil {
		return nil, fmt.Errorf("docker ps failed: %w", err)
	}
	return parseLabContainers(out, true), nil
}

// Containers lists every container of the machine, running or not. Read-only.
func (d *DockerLab) Containers() ([]ContainerStatus, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := procutil.CommandContext(ctx, "docker", "ps", "-a", "--format", "{{json .}}").Output()
	if err != nil {
		return nil, fmt.Errorf("docker ps failed (is Docker running?): %w", err)
	}
	return parseLabContainers(out, false), nil
}

// IsLab reports whether projectName is a Compose project created by the Docker Lab.
func IsLab(projectName string) bool { return labProjectPattern.MatchString(projectName) }

func (d *DockerLab) LabLogs(projectName string, lines int) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cmd := procutil.CommandContext(ctx, "docker", "compose", "-p", projectName,
		"logs", "--no-color", "--tail", fmt.Sprintf("%d", lines),
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("docker compose logs failed: %w", err)
	}
	return string(out), nil
}

func (d *DockerLab) LabList() ([]LabInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cmd := procutil.CommandContext(ctx, "docker", "compose", "ls", "--all", "--format", "json")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("docker compose ls failed: %w", err)
	}

	var all []struct {
		Name        string `json:"Name"`
		Status      string `json:"Status"`
		ConfigFiles string `json:"ConfigFiles"`
	}
	if err := json.Unmarshal(out, &all); err != nil {
		return nil, fmt.Errorf("parse docker compose ls output: %w", err)
	}

	var result []LabInfo
	for _, l := range all {
		if strings.HasPrefix(l.Name, "adomnia-") {
			result = append(result, LabInfo{
				ProjectName: l.Name,
				Status:      l.Status,
				ConfigFiles: l.ConfigFiles,
			})
		}
	}
	return result, nil
}
